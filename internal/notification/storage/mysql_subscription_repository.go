package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
)

// MySQLSubscriptionRepository 保存当前 Subscription 定义；编辑直接覆盖当前行。
type MySQLSubscriptionRepository struct {
	db              *sql.DB
	eventTypes      domain.EventTypeLookup
	filterValidator domain.FilterSchemaValidator
}

var _ application.SubscriptionRepository = (*MySQLSubscriptionRepository)(nil)
var _ application.SubscriptionPageReader = (*MySQLSubscriptionRepository)(nil)

// NewMySQLSubscriptionRepository 接收 Server 管理的共享连接池及领域校验依赖。
func NewMySQLSubscriptionRepository(
	db *sql.DB,
	eventTypes domain.EventTypeLookup,
	filterValidator domain.FilterSchemaValidator,
) (*MySQLSubscriptionRepository, error) {
	if db == nil || eventTypes == nil {
		return nil, errors.New("notification storage: database and event type lookup are required")
	}
	return &MySQLSubscriptionRepository{db: db, eventTypes: eventTypes, filterValidator: filterValidator}, nil
}

func normalizeSubscriptionDatabaseTimes(value domain.Subscription) domain.Subscription {
	value.CreatedAt = value.CreatedAt.UTC().Truncate(time.Microsecond)
	value.UpdatedAt = value.UpdatedAt.UTC().Truncate(time.Microsecond)
	value.EffectiveAt = value.EffectiveAt.UTC().Truncate(time.Microsecond)
	return value
}

const subscriptionSelect = `SELECT
	subscription_id, owner_ref, status, event_type,
	filters,
	channel_ref, template_id,
	DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s.%f'),
	DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s.%f'),
	DATE_FORMAT(effective_at, '%Y-%m-%d %H:%i:%s.%f')
	FROM notification_subscriptions`

type subscriptionScanner interface {
	Scan(dest ...any) error
}

func scanSubscription(row subscriptionScanner) (domain.Subscription, error) {
	var result domain.Subscription
	var status string
	var filters []byte
	var createdAt, updatedAt, effectiveAt []byte
	if err := row.Scan(
		&result.SubscriptionID, &result.OwnerRef, &status, &result.EventType,
		&filters,
		&result.ChannelRef, &result.TemplateID, &createdAt, &updatedAt, &effectiveAt,
	); err != nil {
		return domain.Subscription{}, err
	}
	result.Status = domain.SubscriptionStatus(status)
	if len(filters) > 0 && string(filters) != "null" {
		if !json.Valid(filters) {
			return domain.Subscription{}, errors.New("notification storage: persisted subscription filters are invalid JSON")
		}
		result.Filters = append(json.RawMessage(nil), filters...)
	}
	var err error
	if result.CreatedAt, err = parseDatabaseTime(createdAt); err != nil {
		return domain.Subscription{}, err
	}
	if result.UpdatedAt, err = parseDatabaseTime(updatedAt); err != nil {
		return domain.Subscription{}, err
	}
	if result.EffectiveAt, err = parseDatabaseTime(effectiveAt); err != nil {
		return domain.Subscription{}, err
	}
	return result, nil
}

func (r *MySQLSubscriptionRepository) validate(subscription domain.Subscription) error {
	if err := subscription.Validate(r.eventTypes, r.filterValidator); err != nil {
		return err
	}
	return nil
}

func (r *MySQLSubscriptionRepository) Create(ctx context.Context, subscription domain.Subscription) error {
	if r == nil || r.db == nil || ctx == nil {
		return errors.New("notification storage: repository is not configured")
	}
	// Validate the caller's original offsets before database precision/UTC normalization.
	if err := r.validate(subscription); err != nil {
		return err
	}
	subscription = normalizeSubscriptionDatabaseTimes(subscription)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("notification storage: begin subscription create: %w", err)
	}
	defer tx.Rollback()
	revision, err := allocateSubscriptionRevision(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO notification_subscriptions (
		subscription_id, revision_id, owner_ref, status, event_type,
		filters, channel_ref, template_id,
		created_at, updated_at, effective_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		subscription.SubscriptionID, revision, subscription.OwnerRef,
		string(subscription.Status), subscription.EventType,
		nullableJSON(subscription.Filters), subscription.ChannelRef, subscription.TemplateID, subscription.CreatedAt.UTC(),
		subscription.UpdatedAt.UTC(), subscription.EffectiveAt.UTC(),
	)
	if isMySQLDuplicateKey(err) {
		return domain.ErrSubscriptionAlreadyExists
	}
	if err != nil {
		return fmt.Errorf("notification storage: create subscription: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: notification storage: commit subscription create: %w", application.ErrPersistenceOutcomeUnknown, err)
	}
	return nil
}

func (r *MySQLSubscriptionRepository) Get(
	ctx context.Context, subscriptionID string,
) (domain.Subscription, bool, error) {
	if r == nil || r.db == nil || ctx == nil || subscriptionID == "" {
		return domain.Subscription{}, false, errors.New("notification storage: repository or subscription id is invalid")
	}
	result, err := scanSubscription(r.db.QueryRowContext(ctx, subscriptionSelect+`
		WHERE subscription_id = ?`, subscriptionID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Subscription{}, false, nil
	}
	if err != nil {
		return domain.Subscription{}, false, fmt.Errorf("notification storage: get subscription: %w", err)
	}
	if err := r.validate(result); err != nil {
		return domain.Subscription{}, false, fmt.Errorf("notification storage: persisted subscription is invalid: %w", err)
	}
	return cloneStoredSubscription(result), true, nil
}

func (r *MySQLSubscriptionRepository) Update(
	ctx context.Context, next domain.Subscription,
) error {
	if r == nil || r.db == nil || ctx == nil {
		return errors.New("notification storage: repository is not configured")
	}
	// Reject non-UTC caller input before normalization can erase its original offset.
	if err := r.validate(next); err != nil {
		return err
	}
	next = normalizeSubscriptionDatabaseTimes(next)
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("notification storage: begin subscription update: %w", err)
	}
	defer tx.Rollback()

	previous, err := scanSubscription(tx.QueryRowContext(ctx, subscriptionSelect+`
		WHERE subscription_id = ? FOR UPDATE`, next.SubscriptionID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrSubscriptionNotFound
	}
	if err != nil {
		return fmt.Errorf("notification storage: lock subscription: %w", err)
	}
	if err := r.validate(previous); err != nil {
		return fmt.Errorf("notification storage: previous subscription is invalid: %w", err)
	}
	if err := domain.ValidateSubscriptionUpdate(previous, next); err != nil {
		return err
	}
	revision, err := allocateSubscriptionRevision(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE notification_subscriptions SET
		revision_id = ?, status = ?, event_type = ?, filters = ?,
		channel_ref = ?, template_id = ?, updated_at = ?, effective_at = ?
		WHERE subscription_id = ?`,
		revision, string(next.Status), next.EventType, nullableJSON(next.Filters),
		next.ChannelRef, next.TemplateID, next.UpdatedAt.UTC(), next.EffectiveAt.UTC(),
		next.SubscriptionID,
	)
	if err != nil {
		return fmt.Errorf("notification storage: update subscription: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: notification storage: commit subscription update: %w", application.ErrPersistenceOutcomeUnknown, err)
	}
	return nil
}

func allocateSubscriptionRevision(ctx context.Context, tx *sql.Tx) (int64, error) {
	result, err := tx.ExecContext(ctx, `UPDATE notification_subscription_revision
		SET current_revision = current_revision + 1 WHERE singleton_id = 1`)
	if err != nil {
		return 0, fmt.Errorf("notification storage: increment subscription revision: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("notification storage: read subscription revision update: %w", err)
	}
	if affected != 1 {
		return 0, errors.New("notification storage: subscription revision row is missing")
	}
	var revision int64
	if err := tx.QueryRowContext(ctx, `SELECT current_revision
		FROM notification_subscription_revision WHERE singleton_id = 1`).Scan(&revision); err != nil {
		return 0, fmt.Errorf("notification storage: read allocated subscription revision: %w", err)
	}
	return revision, nil
}

// ListActiveAtRevision 使用修订高水位和 keyset 游标返回稳定页面。
// 每个订阅只保存当前定义；Fan-out 快照只包含 revision_id 不超过高水位的当前行。
func (r *MySQLSubscriptionRepository) ListActiveAtRevision(
	ctx context.Context,
	eventType string,
	snapshotRevision int64,
	afterSubscriptionID string,
	limit int,
) ([]domain.Subscription, error) {
	if r == nil || r.db == nil || ctx == nil || eventType == "" ||
		snapshotRevision < 0 || limit < 1 || limit > 201 {
		return nil, errors.New("notification storage: invalid subscription page query")
	}
	rows, err := r.db.QueryContext(ctx, `SELECT
		s.subscription_id, s.owner_ref, s.status, s.event_type,
		s.filters,
		s.channel_ref, s.template_id,
		DATE_FORMAT(s.created_at, '%Y-%m-%d %H:%i:%s.%f'),
		DATE_FORMAT(s.updated_at, '%Y-%m-%d %H:%i:%s.%f'),
		DATE_FORMAT(s.effective_at, '%Y-%m-%d %H:%i:%s.%f')
		FROM notification_subscriptions s
		WHERE s.subscription_id > ? AND s.revision_id <= ?
			AND s.event_type = ? AND s.status = 'active'
		ORDER BY s.subscription_id
		LIMIT ?`,
		afterSubscriptionID, snapshotRevision, eventType, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("notification storage: list active subscriptions at revision: %w", err)
	}
	defer rows.Close()
	result := make([]domain.Subscription, 0, limit)
	for rows.Next() {
		subscription, scanErr := scanSubscription(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if err := r.validate(subscription); err != nil {
			return nil, fmt.Errorf("notification storage: persisted subscription page contains invalid row: %w", err)
		}
		result = append(result, cloneStoredSubscription(subscription))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("notification storage: iterate active subscription page: %w", err)
	}
	return result, nil
}

func nullableJSON(value json.RawMessage) any {
	if len(value) == 0 || string(value) == "null" {
		return nil
	}
	return []byte(value)
}

func cloneStoredSubscription(value domain.Subscription) domain.Subscription {
	value.Filters = append(json.RawMessage(nil), value.Filters...)
	return value
}
