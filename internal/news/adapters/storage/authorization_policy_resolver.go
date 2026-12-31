package storage

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

func observationPolicies(observation domain.Observation) []domain.AuthorizationPolicy {
	expected := make([]domain.AuthorizationPolicy, 0, 3)
	if observation.SourcePolicyHash != "" {
		expected = append(expected, domain.AuthorizationPolicy{
			PolicyType: domain.NewsPolicyTypeSource, PolicyRef: observation.SourceID,
			PayloadHash: observation.SourcePolicyHash,
		})
	}
	if observation.EndpointID != "" || observation.EndpointPolicyHash != "" {
		expected = append(expected, domain.AuthorizationPolicy{
			PolicyType: domain.NewsPolicyTypeEndpoint, PolicyRef: observation.EndpointID,
			PayloadHash: observation.EndpointPolicyHash,
		})
	}
	if observation.ProviderOutputPolicyRef != "" || observation.ProviderOutputPolicyHash != "" {
		expected = append(expected, domain.AuthorizationPolicy{
			PolicyType: domain.NewsPolicyTypeProviderOutput, PolicyRef: observation.ProviderOutputPolicyRef,
			PayloadHash: observation.ProviderOutputPolicyHash,
		})
	}
	sort.Slice(expected, func(i, j int) bool {
		if expected[i].PolicyType != expected[j].PolicyType {
			return expected[i].PolicyType < expected[j].PolicyType
		}
		return expected[i].PolicyRef < expected[j].PolicyRef
	})
	return expected
}

// loadCurrentNewsPolicies 按 Observation 记录的策略身份读取当前策略。
// lockRows=true 时锁当前策略行，策略保存必须等待正文读取事务提交。
func loadCurrentNewsPolicies(
	ctx context.Context,
	tx *sql.Tx,
	observation domain.Observation,
	lockRows bool,
) (map[string]domain.NewsPolicyRecord, error) {
	return loadNewsPolicies(ctx, tx, observationPolicies(observation), lockRows)
}

// loadNewsPolicies 按稳定顺序读取当前策略。
func loadNewsPolicies(
	ctx context.Context,
	tx *sql.Tx,
	expected []domain.AuthorizationPolicy,
	lockRows bool,
) (map[string]domain.NewsPolicyRecord, error) {
	loaded := make(map[string]domain.NewsPolicyRecord, len(expected))
	for _, item := range expected {
		if item.PolicyRef == "" {
			return nil, app.ErrNewsCurrentPolicyUnavailable
		}
		query := `SELECT policy_type, policy_ref, payload_json, payload_hash, updated_at
			FROM news_policies
			WHERE policy_type = ? AND policy_ref = ?`
		if lockRows {
			query += " FOR UPDATE"
		}
		var value domain.NewsPolicyRecord
		var payload []byte
		var updatedAt time.Time
		if err := tx.QueryRowContext(ctx, query, item.PolicyType, item.PolicyRef).
			Scan(&value.PolicyType, &value.PolicyRef, &payload, &value.PayloadHash, &updatedAt); err != nil {
			return nil, errors.Join(app.ErrNewsCurrentPolicyUnavailable, err)
		}
		value.Payload = append([]byte(nil), payload...)
		value.UpdatedAt = updatedAt.UTC()
		if value.PolicyType != item.PolicyType || value.PolicyRef != item.PolicyRef ||
			domain.ValidateNewsPolicyRecord(value) != nil {
			return nil, app.ErrNewsCurrentPolicyUnavailable
		}
		sum := sha256.Sum256(value.Payload)
		actualHash := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(actualHash), []byte(value.PayloadHash)) != 1 {
			return nil, app.ErrNewsCurrentPolicyUnavailable
		}
		loaded[value.PolicyType+"\x00"+value.PolicyRef] = value
	}
	return loaded, nil
}

func buildCurrentNewsAuthorizationPolicySet(
	observation domain.Observation,
	purposeCode string,
	contentLevel domain.AuthorizationContentLevel,
	loaded map[string]domain.NewsPolicyRecord,
	evaluatedAt time.Time,
) (domain.CurrentAuthorizationPolicySet, error) {
	expected := observationPolicies(observation)
	result := domain.CurrentAuthorizationPolicySet{
		EvaluatedAt: evaluatedAt.UTC(),
		Policies:    make([]domain.CurrentAuthorizationPolicy, 0, len(expected)),
	}
	var source domain.SourcePolicy
	if observation.SourcePolicyHash != "" {
		sourceValue, ok := loaded[domain.NewsPolicyTypeSource+"\x00"+observation.SourceID]
		if !ok || decodeCurrentPolicy(sourceValue.Payload, &source) != nil {
			return domain.CurrentAuthorizationPolicySet{}, app.ErrNewsCurrentPolicyUnavailable
		}
	}
	var endpoint *domain.EndpointPolicy
	if observation.EndpointID != "" {
		value, ok := loaded[domain.NewsPolicyTypeEndpoint+"\x00"+observation.EndpointID]
		if !ok {
			return domain.CurrentAuthorizationPolicySet{}, app.ErrNewsCurrentPolicyUnavailable
		}
		endpoint = new(domain.EndpointPolicy)
		if decodeCurrentPolicy(value.Payload, endpoint) != nil {
			return domain.CurrentAuthorizationPolicySet{}, app.ErrNewsCurrentPolicyUnavailable
		}
	}

	for _, item := range expected {
		value, ok := loaded[item.PolicyType+"\x00"+item.PolicyRef]
		if !ok {
			return domain.CurrentAuthorizationPolicySet{}, app.ErrNewsCurrentPolicyUnavailable
		}
		current := domain.CurrentAuthorizationPolicy{
			PolicyType: value.PolicyType, PolicyRef: value.PolicyRef, PayloadHash: value.PayloadHash,
		}
		switch value.PolicyType {
		case domain.NewsPolicyTypeSource:
			current.Status = source.Status
			current.EffectiveAt = source.EffectiveAt
			current.ExpiresAt = clonePolicyTime(source.ExpiresAt)
			current.Allows = policyAllowsPurposeAndContent(source.AllowedPurposes, source.AllowedContentKinds, purposeCode, contentLevel)
		case domain.NewsPolicyTypeEndpoint:
			current.Status = endpoint.Status
			if current.Status == "" {
				current.Status = source.Status
			}
			current.EffectiveAt = endpoint.EffectiveAt
			current.ExpiresAt = clonePolicyTime(endpoint.ExpiresAt)
			current.Allows = endpointAllowsPurposeAndContent(*endpoint, purposeCode, contentLevel)
		case domain.NewsPolicyTypeProviderOutput:
			var policy domain.ProviderOutputPolicy
			if decodeCurrentPolicy(value.Payload, &policy) != nil {
				return domain.CurrentAuthorizationPolicySet{}, app.ErrNewsCurrentPolicyUnavailable
			}
			current.Status = policy.Status
			current.EffectiveAt = policy.EffectiveAt
			current.ExpiresAt = clonePolicyTime(policy.ExpiresAt)
			current.Allows = policy.AllowRequestProcessing &&
				policyAllowsPurposeAndContent(policy.AllowedPurposes, policy.AllowedContentKinds, purposeCode, contentLevel)
		default:
			return domain.CurrentAuthorizationPolicySet{}, app.ErrNewsCurrentPolicyUnavailable
		}
		result.Policies = append(result.Policies, current)
	}
	return result, nil
}

func decodeCurrentPolicy(payload []byte, target any) error {
	return json.Unmarshal(payload, target)
}

func clonePolicyTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	cloned := value.UTC()
	return &cloned
}

func policyAllowsPurposeAndContent(
	purposes []domain.Purpose,
	contentKinds []domain.ContentKind,
	purposeCode string,
	contentLevel domain.AuthorizationContentLevel,
) bool {
	purpose, ok := authorizationPurposeForCode(purposeCode)
	if !ok || !containsNewsPurpose(purposes, purpose) {
		return false
	}
	for _, required := range authorizationContentKinds(contentLevel) {
		if containsNewsContentKind(contentKinds, required) {
			return true
		}
	}
	return false
}

func endpointAllowsPurposeAndContent(
	policy domain.EndpointPolicy,
	purposeCode string,
	contentLevel domain.AuthorizationContentLevel,
) bool {
	if policy.AllowedPurposes != nil || policy.AllowedContentKinds != nil {
		purpose, ok := authorizationPurposeForCode(purposeCode)
		if !ok {
			return false
		}
		if policy.AllowedPurposes != nil && !containsNewsPurpose(policy.AllowedPurposes, purpose) {
			return false
		}
		if policy.AllowedContentKinds != nil {
			matched := false
			for _, required := range authorizationContentKinds(contentLevel) {
				if containsNewsContentKind(policy.AllowedContentKinds, required) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
	}
	return true
}

func authorizationPurposeForCode(value string) (domain.Purpose, bool) {
	switch value {
	case "research_analysis":
		return domain.PurposeInternalPersonalResearch, true
	case "risk_review":
		return domain.PurposeInternalBusiness, true
	case "user_display":
		return domain.PurposePublicDisplay, true
	default:
		return "", false
	}
}

func authorizationContentKinds(level domain.AuthorizationContentLevel) []domain.ContentKind {
	switch level {
	case domain.AuthorizationContentMetadata:
		return []domain.ContentKind{domain.ContentMetadata, domain.ContentTitle}
	case domain.AuthorizationContentSummary:
		return []domain.ContentKind{domain.ContentAbstract}
	case domain.AuthorizationContentSnippet:
		return []domain.ContentKind{domain.ContentSnippet}
	case domain.AuthorizationContentFull:
		return []domain.ContentKind{domain.ContentFullText}
	default:
		return nil
	}
}

func containsNewsPurpose(values []domain.Purpose, target domain.Purpose) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func containsNewsContentKind(values []domain.ContentKind, target domain.ContentKind) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
