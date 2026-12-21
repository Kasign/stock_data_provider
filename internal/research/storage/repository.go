package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	researcherrors "example.com/stock-analysis-flow/internal/research"
	"fmt"
	"math"
	"time"

	platformtime "example.com/stock-analysis-flow/internal/platform/time"
	"unicode/utf8"
)

var (
	ErrNotFound          = researcherrors.ErrNotFound
	ErrConflict          = researcherrors.ErrConflict
	ErrInvalidRepository = researcherrors.ErrInvalidRepository
	ErrCorruptRecord     = researcherrors.ErrCorruptRecord
)

const pitTimeLayout = "2006-01-02T15:04:05.000000000Z"

type Clock func() time.Time

type repositoryBase struct {
	db  *sql.DB
	now Clock
}

func newRepositoryBase(db *sql.DB, clock Clock) (repositoryBase, error) {
	if db == nil {
		return repositoryBase{}, ErrInvalidRepository
	}
	if clock == nil {
		systemClock := platformtime.SystemClock{}
		clock = systemClock.Now
	}
	return repositoryBase{db: db, now: clock}, nil
}

func payloadDigest(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// formatPIT always emits nine fractional digits so ascii_bin ordering is chronological.
func formatPIT(value time.Time) string {
	return value.UTC().Format(pitTimeLayout)
}

// appendVersion serializes writers on one aggregate-head row. SQL identifiers
// are fixed by typed adapters and are never derived from caller input.
func (r repositoryBase) appendVersion(ctx context.Context, aggregateType, aggregateID string,
	version int64, table, idColumn, versionColumn string, payload []byte, createdAt time.Time,
	insertSQL string, insertArgs []any, validateNext func(previous []byte) error) error {
	return r.appendVersionWithHook(ctx, aggregateType, aggregateID, version, table, idColumn, versionColumn,
		payload, createdAt, insertSQL, insertArgs, validateNext, nil)
}

// appendVersionWithHook runs an optional side effect before the aggregate
// transaction commits. It is reserved for records that must be atomic with
// the immutable aggregate version, such as the Research notification Outbox.
func (r repositoryBase) appendVersionWithHook(ctx context.Context, aggregateType, aggregateID string,
	version int64, table, idColumn, versionColumn string, payload []byte, createdAt time.Time,
	insertSQL string, insertArgs []any, validateNext func(previous []byte) error,
	afterAppend func(tx *sql.Tx, previous []byte) error) error {
	return r.appendVersionWithHooks(ctx, aggregateType, aggregateID, version, table, idColumn, versionColumn,
		payload, createdAt, insertSQL, insertArgs, validateNext, nil, afterAppend)
}

// appendVersionWithHooks 在同一个数据库事务中完成版本追加和可选副作用。
// 例如 Event 状态变化时，Event 新版本与 Notification Outbox 消息必须一起提交：
// 两者都成功才提交，任一失败都回滚，避免出现“状态已变化但通知永远丢失”的情况。
func (r repositoryBase) appendVersionWithHooks(ctx context.Context, aggregateType, aggregateID string,
	version int64, table, idColumn, versionColumn string, payload []byte, createdAt time.Time,
	insertSQL string, insertArgs []any, validateNext func(previous []byte) error,
	beforeAppend func(tx *sql.Tx, previous []byte) error,
	afterAppend func(tx *sql.Tx, previous []byte) error) error {
	if r.db == nil {
		return ErrInvalidRepository
	}
	if ctx == nil {
		return errors.New("context is nil")
	}
	if aggregateID == "" || utf8.RuneCountInString(aggregateID) > 255 || version < 1 || len(payload) == 0 {
		return fmt.Errorf("aggregate identity (1..255 characters), positive version and payload are required")
	}
	now := createdAt.UTC()
	if now.IsZero() {
		return errors.New("repository clock returned zero time")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin research append transaction: %w", err)
	}
	defer tx.Rollback()

	// 先通过 Upsert 获取聚合头记录的写锁，再读取最新版本号。
	// 不使用 INSERT IGNORE，是为了避免并发事务先拿共享重复键锁、随后升级写锁时互相死锁。
	// INSERT IGNORE can acquire a shared duplicate-key lock that is later
	// upgraded by SELECT FOR UPDATE; concurrent appenders may deadlock while
	// upgrading those locks.
	_, err = tx.ExecContext(ctx, "INSERT INTO research_aggregate_heads "+
		"(aggregate_type, aggregate_id, latest_version, created_at, updated_at) VALUES (?, ?, 0, ?, ?) "+
		"ON DUPLICATE KEY UPDATE aggregate_id=VALUES(aggregate_id)",
		aggregateType, aggregateID, now, now)
	if err != nil {
		return fmt.Errorf("initialize research aggregate head: %w", err)
	}

	var latest int64
	if err := tx.QueryRowContext(ctx, "SELECT latest_version FROM research_aggregate_heads "+
		"WHERE aggregate_type=? AND aggregate_id=? FOR UPDATE", aggregateType, aggregateID).Scan(&latest); err != nil {
		return fmt.Errorf("lock research aggregate head: %w", err)
	}

	// 如果请求版本已经存在，只允许完全相同的摘要和原始载荷通过，作为幂等重试成功。
	// 只比较摘要还不够：这里再比较字节，避免把摘要碰撞当成相同内容。
	digest := payloadDigest(payload)
	if version <= latest {
		var existingDigest string
		var existingPayload []byte
		query := fmt.Sprintf("SELECT payload_sha256, payload FROM %s WHERE %s=? AND %s=?", table, idColumn, versionColumn)
		err := tx.QueryRowContext(ctx, query, aggregateID, version).Scan(&existingDigest, &existingPayload)
		if err == nil {
			if err := verifyStoredPayload(existingPayload, existingDigest); err != nil {
				return err
			}
			if existingDigest == digest && bytes.Equal(existingPayload, payload) {
				return tx.Commit()
			}
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read existing research version: %w", err)
		}
		return fmt.Errorf("%w: %s %s version %d already has different content", ErrConflict, aggregateType, aggregateID, version)
	}
	if latest == math.MaxInt64 {
		return fmt.Errorf("%w: aggregate version reached the supported integer limit", ErrConflict)
	}
	if version != latest+1 {
		return fmt.Errorf("%w: %s %s expected version %d, got %d", ErrConflict, aggregateType, aggregateID, latest+1, version)
	}
	var previousPayload []byte
	if latest > 0 {
		var previousDigest string
		var previous []byte
		query := fmt.Sprintf("SELECT payload_sha256, payload FROM %s WHERE %s=? AND %s=?", table, idColumn, versionColumn)
		if err := tx.QueryRowContext(ctx, query, aggregateID, latest).Scan(&previousDigest, &previous); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return corruptStoredRecord(aggregateType, "aggregate head references a missing latest version", nil)
			}
			return fmt.Errorf("read previous research version: %w", err)
		}
		if err := verifyStoredPayload(previous, previousDigest); err != nil {
			return err
		}
		if validateNext == nil {
			return errors.New("next-version validator is required")
		}
		if err := validateNext(previous); err != nil {
			return fmt.Errorf("validate next research version: %w", err)
		}
		previousPayload = append([]byte(nil), previous...)
	}
	// beforeAppend 在写入当前版本前检查引用；afterAppend 在写入后追加同事务副作用。
	// 两个钩子都运行在当前事务内，不能在事务提交后再补做。
	if beforeAppend != nil {
		if err := beforeAppend(tx, previousPayload); err != nil {
			return fmt.Errorf("validate research append references: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, insertSQL, insertArgs...); err != nil {
		return fmt.Errorf("insert immutable research version: %w", err)
	}
	result, err := tx.ExecContext(ctx, "UPDATE research_aggregate_heads SET latest_version=?, updated_at=? "+
		"WHERE aggregate_type=? AND aggregate_id=? AND latest_version=?", version, now, aggregateType, aggregateID, latest)
	if err != nil {
		return fmt.Errorf("advance research aggregate head: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify research aggregate head update: %w", err)
	}
	if affected != 1 {
		return fmt.Errorf("%w: aggregate head changed during append", ErrConflict)
	}
	if afterAppend != nil {
		if err := afterAppend(tx, previousPayload); err != nil {
			return fmt.Errorf("append transaction side effect: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit research append transaction: %w", err)
	}
	return nil
}

func (r repositoryBase) getVersion(ctx context.Context, table, idColumn, versionColumn, aggregateID string, version int64) ([]byte, error) {
	if r.db == nil {
		return nil, ErrInvalidRepository
	}
	if ctx == nil {
		return nil, errors.New("context is nil")
	}
	if aggregateID == "" || version < 1 {
		return nil, fmt.Errorf("aggregate identity and positive version are required")
	}
	query := fmt.Sprintf("SELECT payload_sha256, payload FROM %s WHERE %s=? AND %s=?", table, idColumn, versionColumn)
	var storedDigest string
	var payload []byte
	if err := r.db.QueryRowContext(ctx, query, aggregateID, version).Scan(&storedDigest, &payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read research version: %w", err)
	}
	if err := verifyStoredPayload(payload, storedDigest); err != nil {
		return nil, err
	}
	return payload, nil
}

func verifyStoredPayload(payload []byte, storedDigest string) error {
	if storedDigest != payloadDigest(payload) {
		return fmt.Errorf("%w: payload SHA-256 does not match stored content", ErrCorruptRecord)
	}
	return nil
}

func encodePayload(value any) ([]byte, string, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, "", fmt.Errorf("encode research payload: %w", err)
	}
	return payload, payloadDigest(payload), nil
}

func corruptStoredRecord(entity, detail string, cause error) error {
	if cause == nil {
		return fmt.Errorf("%w: stored %s: %s", ErrCorruptRecord, entity, detail)
	}
	return fmt.Errorf("%w: stored %s: %s: %v", ErrCorruptRecord, entity, detail, cause)
}

func corruptStoredIdentity(entity string) error {
	return corruptStoredRecord(entity, "identity mismatch", nil)
}
