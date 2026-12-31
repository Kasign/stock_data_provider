package storage

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

var _ app.NewsPolicyWriter = (*MySQLRepository)(nil)

// SaveNewsPolicy 覆盖写入指定策略引用的当前定义。
func (r *MySQLRepository) SaveNewsPolicy(ctx context.Context, value domain.NewsPolicyRecord) error {
	if r == nil || r.db == nil || ctx == nil || domain.ValidateNewsPolicyRecord(value) != nil {
		return app.ErrNewsPolicyStore
	}
	sum := sha256.Sum256(value.Payload)
	actualHash := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(actualHash), []byte(value.PayloadHash)) != 1 {
		return app.ErrNewsPolicyStore
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO news_policies
		(policy_type, policy_ref, payload_json, payload_hash, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			payload_json = VALUES(payload_json),
			payload_hash = VALUES(payload_hash),
			updated_at = VALUES(updated_at)`,
		value.PolicyType, value.PolicyRef, value.Payload, value.PayloadHash, value.UpdatedAt.UTC())
	if err != nil {
		return errors.Join(app.ErrNewsPolicyStore, err)
	}
	return nil
}
