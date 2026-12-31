package repository

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
)

var _ app.DataAuthorizationPolicyRepository = (*Store)(nil)

var (
	ErrDataAuthorizationPolicyUnavailable = errors.New("market-data authorization policy unavailable")
)

// SaveDataAuthorizationPolicy 覆盖写入指定数据类的当前策略。
func (s *Store) SaveDataAuthorizationPolicy(ctx context.Context, value authorization.PolicyRecord) error {
	if s == nil || s.db == nil || ctx == nil {
		return ErrDataAuthorizationPolicyUnavailable
	}
	if _, err := authorization.DecodePolicyRecordFor(value, value.PolicyRef); err != nil {
		return err
	}
	sum := sha256.Sum256(value.Payload)
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(value.PayloadHash)) != 1 {
		return authorization.ErrPolicyInvalid
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO market_data_authorization_policies
(policy_type, policy_ref, payload_json, payload_hash, updated_at)
VALUES (?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE payload_json=VALUES(payload_json), payload_hash=VALUES(payload_hash), updated_at=VALUES(updated_at)`,
		value.PolicyType, value.PolicyRef, string(value.Payload), value.PayloadHash, value.UpdatedAt.UTC())
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDataAuthorizationPolicyUnavailable, err)
	}
	return nil
}

// ResolveCurrentDataAuthorizationPolicy 保持日线数据类的读取语义。
func (s *Store) ResolveCurrentDataAuthorizationPolicy(ctx context.Context) (authorization.CurrentPolicy, error) {
	return s.ResolveCurrentDataAuthorizationPolicyByRef(ctx, authorization.DailyBarsPolicyRef)
}

// ResolveCurrentDataAuthorizationPolicyByRef 按数据类读取当前策略。
// 未登记的数据类与尚未保存的策略都返回错误，不合成默认策略。
func (s *Store) ResolveCurrentDataAuthorizationPolicyByRef(ctx context.Context, policyRef string) (authorization.CurrentPolicy, error) {
	if s == nil || s.db == nil || ctx == nil || !authorization.ValidDataPolicyRef(policyRef) {
		return authorization.CurrentPolicy{}, ErrDataAuthorizationPolicyUnavailable
	}
	var value authorization.PolicyRecord
	var updatedAt sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT policy_type, policy_ref, payload_json, payload_hash, updated_at
FROM market_data_authorization_policies
WHERE policy_type=? AND policy_ref=?`,
		authorization.DataAccessPolicyType, policyRef).
		Scan(&value.PolicyType, &value.PolicyRef, &value.Payload, &value.PayloadHash, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return authorization.CurrentPolicy{}, app.ErrDataAuthorizationPolicyNotPublished
	}
	if err != nil {
		return authorization.CurrentPolicy{}, fmt.Errorf("%w: %v", ErrDataAuthorizationPolicyUnavailable, err)
	}
	if !updatedAt.Valid {
		return authorization.CurrentPolicy{}, ErrDataAuthorizationPolicyUnavailable
	}
	value.UpdatedAt = updatedAt.Time.UTC()
	policy, err := authorization.DecodePolicyRecordFor(value, policyRef)
	if err != nil {
		return authorization.CurrentPolicy{}, fmt.Errorf("%w: %v", ErrDataAuthorizationPolicyUnavailable, err)
	}
	sum := sha256.Sum256(value.Payload)
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(value.PayloadHash)) != 1 {
		return authorization.CurrentPolicy{}, ErrDataAuthorizationPolicyUnavailable
	}
	return authorization.CurrentPolicy{Record: value, Policy: policy}, nil
}

// validateDataAuthorizationPolicySchema 校验当前策略表和授权决策表。
func (s *Store) validateDataAuthorizationPolicySchema(ctx context.Context) error {
	for table, columns := range map[string][]string{
		"market_data_authorization_policies":    {"policy_type", "policy_ref", "payload_json", "payload_hash", "updated_at"},
		"market_data_authorization_decisions":   {"authorization_ref", "subject_ref", "resource_ref", "purpose_code", "policy_hash", "decided_at", "expires_at", "decision_fingerprint", "authorization_json", "policy_snapshot_json", "record_hash"},
		"market_data_authorization_revocations": {"authorization_ref", "revoked_at", "revoked_by", "reason_code"},
	} {
		for _, column := range columns {
			var count int
			if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
WHERE table_schema=DATABASE() AND table_name=? AND column_name=?`, table, column).Scan(&count); err != nil {
				return fmt.Errorf("inspect %s.%s: %w", table, column, err)
			}
			if count != 1 {
				return fmt.Errorf("%s.%s is missing", table, column)
			}
		}
	}
	return nil
}
