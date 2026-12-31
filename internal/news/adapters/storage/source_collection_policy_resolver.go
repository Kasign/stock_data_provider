package storage

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

var _ app.CurrentSourceCollectionPolicyResolver = (*MySQLRepository)(nil)

// ResolveCurrentSourceCollectionPolicies 在单个只读事务快照中读取当前 Source/Endpoint 策略。
func (r *MySQLRepository) ResolveCurrentSourceCollectionPolicies(
	ctx context.Context,
	sourceRef, endpointRef string,
) (domain.SourcePolicy, string, *domain.EndpointPolicy, string, error) {
	if r == nil || r.db == nil || ctx == nil || sourceRef == "" || endpointRef == "" {
		return domain.SourcePolicy{}, "", nil, "", app.ErrSourceCollectionPolicyUnavailable
	}
	if err := ctx.Err(); err != nil {
		return domain.SourcePolicy{}, "", nil, "", err
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return domain.SourcePolicy{}, "", nil, "", errors.Join(app.ErrSourceCollectionPolicyUnavailable, err)
	}
	defer func() { _ = tx.Rollback() }()

	sourcePayload, sourceHash, err := readCurrentNewsPolicyPayload(ctx, tx, domain.NewsPolicyTypeSource, sourceRef)
	if err != nil {
		return domain.SourcePolicy{}, "", nil, "", err
	}
	var sourcePolicy domain.SourcePolicy
	if decodeCurrentPolicy(sourcePayload, &sourcePolicy) != nil {
		return domain.SourcePolicy{}, "", nil, "", app.ErrSourceCollectionPolicyUnavailable
	}

	endpointPayload, endpointHash, endpointErr := readCurrentNewsPolicyPayload(ctx, tx, domain.NewsPolicyTypeEndpoint, endpointRef)
	if errors.Is(endpointErr, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return domain.SourcePolicy{}, "", nil, "", errors.Join(app.ErrSourceCollectionPolicyUnavailable, err)
		}
		return sourcePolicy, sourceHash, nil, "", nil
	}
	if endpointErr != nil {
		return domain.SourcePolicy{}, "", nil, "", endpointErr
	}
	var policy domain.EndpointPolicy
	if decodeCurrentPolicy(endpointPayload, &policy) != nil {
		return domain.SourcePolicy{}, "", nil, "", app.ErrSourceCollectionPolicyUnavailable
	}
	if err := tx.Commit(); err != nil {
		return domain.SourcePolicy{}, "", nil, "", errors.Join(app.ErrSourceCollectionPolicyUnavailable, err)
	}
	return sourcePolicy, sourceHash, &policy, endpointHash, nil
}

func readCurrentNewsPolicyPayload(ctx context.Context, tx *sql.Tx, policyType, policyRef string) ([]byte, string, error) {
	var storedType, storedRef, storedHash string
	var payload []byte
	var updatedAt time.Time
	err := tx.QueryRowContext(ctx, `SELECT policy_type, policy_ref, payload_json, payload_hash, updated_at
		FROM news_policies WHERE policy_type = ? AND policy_ref = ?`,
		policyType, policyRef,
	).Scan(&storedType, &storedRef, &payload, &storedHash, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", err
		}
		return nil, "", errors.Join(app.ErrSourceCollectionPolicyUnavailable, err)
	}
	value := domain.NewsPolicyRecord{
		PolicyType: storedType, PolicyRef: storedRef,
		Payload: append([]byte(nil), payload...), PayloadHash: storedHash, UpdatedAt: updatedAt.UTC(),
	}
	if value.PolicyType != policyType || value.PolicyRef != policyRef ||
		domain.ValidateNewsPolicyRecord(value) != nil {
		return nil, "", app.ErrSourceCollectionPolicyUnavailable
	}
	sum := sha256.Sum256(value.Payload)
	actualHash := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(actualHash), []byte(value.PayloadHash)) != 1 {
		return nil, "", app.ErrSourceCollectionPolicyUnavailable
	}
	if !json.Valid(value.Payload) {
		return nil, "", app.ErrSourceCollectionPolicyUnavailable
	}
	return value.Payload, value.PayloadHash, nil
}
