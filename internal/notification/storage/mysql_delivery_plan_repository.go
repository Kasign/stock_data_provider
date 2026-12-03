package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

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

func (r *MySQLDeliveryPlanRepository) CreateOrGet(ctx context.Context, plan domain.DeliveryPlan) (domain.DeliveryPlan, bool, error) {
	if r == nil || r.db == nil || ctx == nil {
		return domain.DeliveryPlan{}, false, errors.New("notification storage: repository is not configured")
	}
	if err := plan.Validate(); err != nil {
		return domain.DeliveryPlan{}, false, err
	}
	if err := plan.VerifyFingerprint(); err != nil {
		return domain.DeliveryPlan{}, false, err
	}
	snapshot, err := json.Marshal(plan)
	if err != nil {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: encode delivery plan: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO notification_delivery_plans (
		delivery_id, source_module, event_id, subscription_id, subscription_version,
		channel_ref, channel_config_version, template_id, template_version,
		payload_fingerprint, plan_fingerprint, delivery_idempotency_key, plan_json
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		plan.DeliveryID, plan.SourceModule, plan.EventID, plan.SubscriptionID, plan.SubscriptionVersion,
		plan.ChannelRef, plan.ChannelConfigVersion, plan.TemplateID, plan.TemplateVersion,
		plan.PayloadFingerprint, plan.PlanFingerprint, plan.DeliveryIdempotencyKey, snapshot)
	if err == nil {
		return plan, false, nil
	}
	if !isMySQLDuplicateKey(err) {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: insert delivery plan: %w", err)
	}
	existing, found, loadErr := r.getByIdentity(ctx, plan)
	if loadErr != nil {
		return domain.DeliveryPlan{}, false, loadErr
	}
	if !found {
		return domain.DeliveryPlan{}, false, fmt.Errorf("notification storage: delivery plan unique constraint conflict: %w", err)
	}
	if replayErr := domain.ValidateDeliveryPlanReplay(existing, plan); replayErr != nil {
		return domain.DeliveryPlan{}, false, replayErr
	}
	return existing, true, nil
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
