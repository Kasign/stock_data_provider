package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	mysql "github.com/go-sql-driver/mysql"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
)

type MySQLDeliveryPlanRepository struct{ db *sql.DB }

var _ application.DeliveryPlanRepository = (*MySQLDeliveryPlanRepository)(nil)
var errDeliveryPlanSnapshotColumnsMismatch = errors.New("notification storage: delivery plan snapshot columns mismatch")

func NewMySQLDeliveryPlanRepository(db *sql.DB) (*MySQLDeliveryPlanRepository, error) {
	if db == nil {
		return nil, errors.New("notification storage: database is required")
	}
	return &MySQLDeliveryPlanRepository{db: db}, nil
}

func (r *MySQLDeliveryPlanRepository) CreateOrGet(ctx context.Context, plan domain.DeliveryPlan, initialization application.DeliveryInitialization) (domain.DeliveryPlan, bool, error) {
	if r == nil || r.db == nil || ctx == nil {
		return domain.DeliveryPlan{}, false, errors.New("notification storage: repository is not configured")
	}
	if err := plan.Validate(); err != nil {
		return domain.DeliveryPlan{}, false, err
	}
	if err := plan.VerifyFingerprint(); err != nil {
		return domain.DeliveryPlan{}, false, err
	}
	if err := initialization.Validate(); err != nil {
		return domain.DeliveryPlan{}, false, err
	}
	snapshot, err := json.Marshal(plan)
	if err != nil {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: encode delivery plan: %w", err)
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil { return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: begin plan and delivery creation: %w", err) }
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, "INSERT INTO notification_delivery_plans (delivery_id, source_module, event_id, subscription_id, subscription_version, channel_ref, channel_config_version, template_id, template_version, payload_fingerprint, plan_fingerprint, delivery_idempotency_key, plan_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		plan.DeliveryID, plan.SourceModule, plan.EventID, plan.SubscriptionID, plan.SubscriptionVersion,
		plan.ChannelRef, plan.ChannelConfigVersion, plan.TemplateID, plan.TemplateVersion,
		plan.PayloadFingerprint, plan.PlanFingerprint, plan.DeliveryIdempotencyKey, snapshot)
	if err != nil {
		if !isMySQLDuplicateKey(err) { return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: insert delivery plan: %w", err) }
		_ = tx.Rollback()
		existing, found, loadErr := r.getByIdentity(ctx, plan)
		if loadErr != nil { return domain.DeliveryPlan{}, false, loadErr }
		if !found { return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: delivery plan unique constraint conflict: %w", err) }
		if replayErr := domain.ValidateDeliveryPlanReplay(existing, plan); replayErr != nil { return domain.DeliveryPlan{}, false, replayErr }
		if verifyErr := r.verifyMaterializedDelivery(ctx, existing, initialization.MaxAttempts); verifyErr != nil { return domain.DeliveryPlan{}, false, verifyErr }
		return existing, true, nil
	}

	var createdAtRaw []byte
	if err := tx.QueryRowContext(ctx, "SELECT DATE_FORMAT(UTC_TIMESTAMP(6), '%Y-%m-%d %H:%i:%s.%f')").Scan(&createdAtRaw); err != nil {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: read database UTC time for delivery creation: %w", err)
	}
	createdAt, err := parseDatabaseTime(createdAtRaw)
	if err != nil { return domain.DeliveryPlan{}, false, err }
	delivery := domain.DeliveryRecord{
		DeliveryID: plan.DeliveryID, SourceModule: plan.SourceModule, EventID: plan.EventID,
		SubscriptionID: plan.SubscriptionID, SubscriptionVersion: plan.SubscriptionVersion,
		ChannelRef: plan.ChannelRef, ChannelConfigVersion: plan.ChannelConfigVersion,
		TemplateID: plan.TemplateID, TemplateVersion: plan.TemplateVersion,
		PayloadFingerprint: plan.PayloadFingerprint, PlanFingerprint: plan.PlanFingerprint,
		DeliveryIdempotencyKey: plan.DeliveryIdempotencyKey, Status: domain.DeliveryQueued,
		Version: 1, AttemptCount: 0, MaxAttempts: initialization.MaxAttempts,
		DeadlineAt: createdAt.Add(initialization.DeadlineAfter).Truncate(time.Microsecond),
		CreatedAt: createdAt, UpdatedAt: createdAt,
	}
	if err := delivery.Validate(); err != nil { return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: invalid initial delivery snapshot: %w", err) }
	_, err = tx.ExecContext(ctx, "INSERT INTO notification_deliveries (delivery_id, source_module, event_id, subscription_id, subscription_version, channel_ref, channel_config_version, template_id, template_version, payload_fingerprint, plan_fingerprint, delivery_idempotency_key, status, version, attempt_count, max_attempts, lease_worker_id, lease_expires_at, fencing_token, next_attempt_at, deadline_at, reason_code, last_error_code, provider_message_ref, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, 0, NULL, ?, NULL, NULL, NULL, ?, ?)",
		delivery.DeliveryID, delivery.SourceModule, delivery.EventID, delivery.SubscriptionID,
		delivery.SubscriptionVersion, delivery.ChannelRef, delivery.ChannelConfigVersion,
		delivery.TemplateID, delivery.TemplateVersion, delivery.PayloadFingerprint,
		delivery.PlanFingerprint, delivery.DeliveryIdempotencyKey, string(delivery.Status),
		delivery.Version, delivery.AttemptCount, delivery.MaxAttempts, delivery.DeadlineAt,
		delivery.CreatedAt, delivery.UpdatedAt)
	if err != nil { return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: materialize delivery from plan: %w", err) }
	if err := tx.Commit(); err != nil {
		return domain.DeliveryPlan{}, false, fmt.Errorf("%w: notification storage: commit plan and delivery creation: %w", application.ErrPersistenceOutcomeUnknown, err)
	}
	return plan, false, nil
}

func (r *MySQLDeliveryPlanRepository) verifyMaterializedDelivery(ctx context.Context, plan domain.DeliveryPlan, maxAttempts int) error {
	delivery, err := scanDelivery(r.db.QueryRowContext(ctx, deliverySelect+" WHERE delivery_id = ?", plan.DeliveryID))
	if errors.Is(err, sql.ErrNoRows) { return errors.New("notification storage: persisted plan has no materialized delivery") }
	if err != nil { return fmt.Errorf("notification storage: load materialized delivery: %w", err) }
	if delivery.DeliveryID != plan.DeliveryID || delivery.SourceModule != plan.SourceModule ||
		delivery.EventID != plan.EventID || delivery.SubscriptionID != plan.SubscriptionID ||
		delivery.SubscriptionVersion != plan.SubscriptionVersion || delivery.ChannelRef != plan.ChannelRef ||
		delivery.ChannelConfigVersion != plan.ChannelConfigVersion || delivery.TemplateID != plan.TemplateID ||
		delivery.TemplateVersion != plan.TemplateVersion || delivery.PayloadFingerprint != plan.PayloadFingerprint ||
		delivery.PlanFingerprint != plan.PlanFingerprint || delivery.DeliveryIdempotencyKey != plan.DeliveryIdempotencyKey ||
		delivery.MaxAttempts != maxAttempts {
		return errors.New("notification storage: materialized delivery does not match immutable plan or initialization policy")
	}
	return nil
}
func (r *MySQLDeliveryPlanRepository) getByIdentity(ctx context.Context, plan domain.DeliveryPlan) (domain.DeliveryPlan, bool, error) {
	var snapshot []byte
	var columns deliveryPlanColumns
	err := r.db.QueryRowContext(ctx, `SELECT
		delivery_id, source_module, event_id, subscription_id, subscription_version,
		channel_ref, channel_config_version, template_id, template_version,
		payload_fingerprint, plan_fingerprint, delivery_idempotency_key, plan_json
		FROM notification_delivery_plans
		WHERE source_module = ? AND event_id = ? AND subscription_id = ? AND subscription_version = ?
		AND channel_ref = ? AND channel_config_version = ? AND template_id = ? AND template_version = ?`,
		plan.SourceModule, plan.EventID, plan.SubscriptionID, plan.SubscriptionVersion,
		plan.ChannelRef, plan.ChannelConfigVersion, plan.TemplateID, plan.TemplateVersion).Scan(
		&columns.deliveryID, &columns.sourceModule, &columns.eventID, &columns.subscriptionID,
		&columns.subscriptionVersion, &columns.channelRef, &columns.channelConfigVersion,
		&columns.templateID, &columns.templateVersion, &columns.payloadFingerprint,
		&columns.planFingerprint, &columns.deliveryIdempotencyKey, &snapshot)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DeliveryPlan{}, false, nil
	}
	if err != nil {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: load existing delivery plan: %w", err)
	}
	var existing domain.DeliveryPlan
	if err := json.Unmarshal(snapshot, &existing); err != nil {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: decode stored delivery plan: %w", err)
	}
	if err := existing.Validate(); err != nil {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: stored delivery plan is invalid: %w", err)
	}
	if err := existing.VerifyFingerprint(); err != nil {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: stored delivery plan fingerprint is invalid: %w", err)
	}
	if err := validateDeliveryPlanColumns(existing, columns); err != nil {
		return domain.DeliveryPlan{}, false, err
	}
	return existing, true, nil
}

type deliveryPlanColumns struct {
	deliveryID, sourceModule, eventID, subscriptionID           string
	subscriptionVersion                                         int64
	channelRef                                                  string
	channelConfigVersion                                        int64
	templateID                                                  string
	templateVersion                                             int64
	payloadFingerprint, planFingerprint, deliveryIdempotencyKey string
}

func validateDeliveryPlanColumns(plan domain.DeliveryPlan, columns deliveryPlanColumns) error {
	if columns.deliveryID != plan.DeliveryID || columns.sourceModule != plan.SourceModule ||
		columns.eventID != plan.EventID || columns.subscriptionID != plan.SubscriptionID ||
		columns.subscriptionVersion != plan.SubscriptionVersion || columns.channelRef != plan.ChannelRef ||
		columns.channelConfigVersion != plan.ChannelConfigVersion || columns.templateID != plan.TemplateID ||
		columns.templateVersion != plan.TemplateVersion || columns.payloadFingerprint != plan.PayloadFingerprint ||
		columns.planFingerprint != plan.PlanFingerprint || columns.deliveryIdempotencyKey != plan.DeliveryIdempotencyKey {
		return errDeliveryPlanSnapshotColumnsMismatch
	}
	return nil
}

func isMySQLDuplicateKey(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}
