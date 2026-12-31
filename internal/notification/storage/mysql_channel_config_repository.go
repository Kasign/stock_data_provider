package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
	"github.com/gowebpki/jcs"
)

// MySQLChannelConfigRepository 持久化当前渠道配置；Secret 仅保存 SecretRef。
type MySQLChannelConfigRepository struct {
	db *sql.DB
}

var _ application.ChannelConfigRepository = (*MySQLChannelConfigRepository)(nil)

func NewMySQLChannelConfigRepository(db *sql.DB) (*MySQLChannelConfigRepository, error) {
	if db == nil {
		return nil, errors.New("notification storage: database is required")
	}
	return &MySQLChannelConfigRepository{db: db}, nil
}

func normalizeChannelConfig(snapshot domain.ChannelConfigSnapshot) domain.ChannelConfigSnapshot {
	result := snapshot
	result.RetryableErrorCodes = append([]string(nil), snapshot.RetryableErrorCodes...)
	sort.Strings(result.RetryableErrorCodes)
	return result
}

func channelConfigDigest(snapshot domain.ChannelConfigSnapshot) (string, []byte, error) {
	normalized := normalizeChannelConfig(snapshot)
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", nil, fmt.Errorf("notification storage: encode channel config: %w", err)
	}
	canonical, err := jcs.Transform(encoded)
	if err != nil {
		return "", nil, fmt.Errorf("notification storage: canonicalize channel config: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), encoded, nil
}

func (r *MySQLChannelConfigRepository) Save(ctx context.Context, snapshot domain.ChannelConfigSnapshot) (string, bool, error) {
	if r == nil || r.db == nil || ctx == nil {
		return "", false, errors.New("notification storage: repository is not configured")
	}
	if err := snapshot.Validate(); err != nil {
		return "", false, err
	}
	digest, encoded, err := channelConfigDigest(snapshot)
	if err != nil {
		return "", false, err
	}
	_, existingDigest, found, loadErr := r.Get(ctx, snapshot.ChannelRef)
	if loadErr != nil {
		return "", false, loadErr
	}
	if found {
		if existingDigest == digest {
			return digest, true, nil
		}
		_, err = r.db.ExecContext(ctx, `UPDATE notification_channel_configs
			SET snapshot_json = ?, digest = ? WHERE channel_ref = ?`,
			encoded, digest, snapshot.ChannelRef)
		if err != nil {
			return "", false, fmt.Errorf("notification storage: update channel config: %w", err)
		}
		return digest, false, nil
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO notification_channel_configs (
		channel_ref, snapshot_json, digest
	) VALUES (?, ?, ?)`, snapshot.ChannelRef, encoded, digest)
	if err == nil {
		return digest, false, nil
	}
	if !isMySQLDuplicateKey(err) {
		return "", false, fmt.Errorf("notification storage: create channel config: %w", err)
	}
	_, existingDigest, found, loadErr = r.Get(ctx, snapshot.ChannelRef)
	if loadErr != nil {
		return "", false, loadErr
	}
	if !found {
		return "", false, fmt.Errorf("notification storage: channel config unique constraint conflict: %w", err)
	}
	if existingDigest == digest {
		return digest, true, nil
	}
	_, err = r.db.ExecContext(ctx, `UPDATE notification_channel_configs
		SET snapshot_json = ?, digest = ? WHERE channel_ref = ?`,
		encoded, digest, snapshot.ChannelRef)
	if err != nil {
		return "", false, fmt.Errorf("notification storage: overwrite channel config after insert race: %w", err)
	}
	return digest, false, nil
}

// ListPage 按 channel_ref ASCII 二进制序有界枚举当前配置快照。
// 返回的快照均重新校验 Digest；complete=false 时必须使用 nextCursor 继续读取。
func (r *MySQLChannelConfigRepository) ListPage(
	ctx context.Context,
	afterChannelRef string,
	limit int,
) ([]domain.ChannelConfigSnapshot, string, bool, error) {
	if r == nil || r.db == nil || ctx == nil || limit < 1 || limit > 1000 ||
		(afterChannelRef != "" && (afterChannelRef != strings.TrimSpace(afterChannelRef) ||
			len(afterChannelRef) > 128)) {
		return nil, afterChannelRef, false, errors.New("notification storage: invalid channel config page request")
	}
	query := `SELECT channel_ref, snapshot_json, digest
		FROM notification_channel_configs
		ORDER BY channel_ref ASC
		LIMIT ?`
	args := []any{limit + 1}
	if afterChannelRef != "" {
		query = `SELECT channel_ref, snapshot_json, digest
			FROM notification_channel_configs
			WHERE channel_ref > ?
			ORDER BY channel_ref ASC
			LIMIT ?`
		args = []any{afterChannelRef, limit + 1}
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, afterChannelRef, false, fmt.Errorf("notification storage: list channel configs: %w", err)
	}
	defer rows.Close()

	items := make([]domain.ChannelConfigSnapshot, 0, limit+1)
	for rows.Next() {
		var channelRef, storedDigest string
		var encoded []byte
		if err := rows.Scan(&channelRef, &encoded, &storedDigest); err != nil {
			return nil, afterChannelRef, false, fmt.Errorf("notification storage: scan channel config: %w", err)
		}
		var snapshot domain.ChannelConfigSnapshot
		if err := json.Unmarshal(encoded, &snapshot); err != nil {
			return nil, afterChannelRef, false, fmt.Errorf("notification storage: decode channel config page: %w", err)
		}
		if err := snapshot.Validate(); err != nil || snapshot.ChannelRef != channelRef {
			return nil, afterChannelRef, false, errors.New("notification storage: channel config page identity is invalid")
		}
		actualDigest, _, err := channelConfigDigest(snapshot)
		if err != nil {
			return nil, afterChannelRef, false, err
		}
		if actualDigest != storedDigest {
			return nil, afterChannelRef, false, errors.New("notification storage: channel config page digest mismatch")
		}
		items = append(items, normalizeChannelConfig(snapshot))
	}
	if err := rows.Err(); err != nil {
		return nil, afterChannelRef, false, fmt.Errorf("notification storage: iterate channel config page: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, afterChannelRef, false, fmt.Errorf("notification storage: close channel config page: %w", err)
	}
	complete := len(items) <= limit
	if !complete {
		items = items[:limit]
	}
	next := afterChannelRef
	if len(items) > 0 {
		next = items[len(items)-1].ChannelRef
	}
	return items, next, complete, nil
}

func (r *MySQLChannelConfigRepository) Get(ctx context.Context, channelRef string) (domain.ChannelConfigSnapshot, string, bool, error) {
	if r == nil || r.db == nil || ctx == nil || channelRef == "" {
		return domain.ChannelConfigSnapshot{}, "", false, errors.New("notification storage: repository or channel identity is invalid")
	}
	var encoded []byte
	var storedDigest string
	err := r.db.QueryRowContext(ctx, `SELECT snapshot_json, digest FROM notification_channel_configs
		WHERE channel_ref = ?`, channelRef).Scan(&encoded, &storedDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ChannelConfigSnapshot{}, "", false, nil
	}
	if err != nil {
		return domain.ChannelConfigSnapshot{}, "", false, fmt.Errorf("notification storage: get channel config: %w", err)
	}
	var snapshot domain.ChannelConfigSnapshot
	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		return domain.ChannelConfigSnapshot{}, "", false, fmt.Errorf("notification storage: decode channel config: %w", err)
	}
	if err := snapshot.Validate(); err != nil {
		return domain.ChannelConfigSnapshot{}, "", false, fmt.Errorf("notification storage: persisted channel config is invalid: %w", err)
	}
	if snapshot.ChannelRef != channelRef {
		return domain.ChannelConfigSnapshot{}, "", false, errors.New("notification storage: persisted channel config identity mismatch")
	}
	actualDigest, _, err := channelConfigDigest(snapshot)
	if err != nil {
		return domain.ChannelConfigSnapshot{}, "", false, err
	}
	if actualDigest != storedDigest {
		return domain.ChannelConfigSnapshot{}, "", false, errors.New("notification storage: persisted channel config digest mismatch")
	}
	return normalizeChannelConfig(snapshot), storedDigest, true, nil
}
