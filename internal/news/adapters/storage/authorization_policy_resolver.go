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

var _ app.CurrentNewsAuthorizationPolicyResolver = (*MySQLRepository)(nil)

// ResolveCurrentNewsAuthorizationPolicies 按 Observation 记录的策略版本读取当前策略。
// 最终正文读取仍须在同一事务中锁定策略指针并再次检查。
func (r *MySQLRepository) ResolveCurrentNewsAuthorizationPolicies(
	ctx context.Context,
	observation domain.Observation,
	purposeCode string,
	contentLevel domain.AuthorizationContentLevel,
) (domain.CurrentAuthorizationPolicySet, error) {
	if r == nil || r.db == nil || ctx == nil || observation.ID == "" ||
		observation.SourceID == "" || observation.SourcePolicyVersionID == "" ||
		purposeCode == "" || contentLevel == "" {
		return domain.CurrentAuthorizationPolicySet{}, app.ErrNewsCurrentPolicyUnavailable
	}
	if err := ctx.Err(); err != nil {
		return domain.CurrentAuthorizationPolicySet{}, err
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.CurrentAuthorizationPolicySet{}, errors.Join(app.ErrNewsCurrentPolicyUnavailable, err)
	}
	defer func() { _ = tx.Rollback() }()

	loaded, err := loadCurrentNewsPolicyVersions(ctx, tx, observation, false)
	if err != nil {
		return domain.CurrentAuthorizationPolicySet{}, err
	}
	result, err := buildCurrentNewsAuthorizationPolicySet(observation, purposeCode, contentLevel, loaded, time.Now().UTC())
	if err != nil {
		return domain.CurrentAuthorizationPolicySet{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.CurrentAuthorizationPolicySet{}, errors.Join(app.ErrNewsCurrentPolicyUnavailable, err)
	}
	return result, nil
}

func observationPolicyVersions(observation domain.Observation) []domain.AuthorizationPolicyVersion {
	expected := []domain.AuthorizationPolicyVersion{{
		PolicyType: domain.NewsPolicyTypeSource, PolicyRef: observation.SourceID,
		PolicyVersion: observation.SourcePolicyVersionID,
	}}
	if observation.EndpointID != "" || observation.EndpointPolicyVersionID != "" {
		expected = append(expected, domain.AuthorizationPolicyVersion{
			PolicyType: domain.NewsPolicyTypeEndpoint, PolicyRef: observation.EndpointID,
			PolicyVersion: observation.EndpointPolicyVersionID,
		})
	}
	if observation.ProviderOutputPolicyRef != "" || observation.ProviderOutputPolicyVersionID != "" {
		expected = append(expected, domain.AuthorizationPolicyVersion{
			PolicyType: domain.NewsPolicyTypeProviderOutput, PolicyRef: observation.ProviderOutputPolicyRef,
			PolicyVersion: observation.ProviderOutputPolicyVersionID,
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

// loadCurrentNewsPolicyVersions 按稳定顺序读取 Observation 记录的策略版本。
// lockPointers=true 时锁当前指针行，策略发布/撤销必须等待正文读取事务提交。
func loadCurrentNewsPolicyVersions(
	ctx context.Context,
	tx *sql.Tx,
	observation domain.Observation,
	lockPointers bool,
) (map[string]domain.NewsPolicyVersion, error) {
	expected := observationPolicyVersions(observation)
	loaded := make(map[string]domain.NewsPolicyVersion, len(expected))
	for _, item := range expected {
		if item.PolicyRef == "" || item.PolicyVersion == "" {
			return nil, app.ErrNewsCurrentPolicyUnavailable
		}
		query := `SELECT policy_version FROM news_current_policy_versions
			WHERE policy_type = ? AND policy_ref = ?`
		if lockPointers {
			query += " FOR UPDATE"
		}
		var currentVersion string
		if err := tx.QueryRowContext(ctx, query, item.PolicyType, item.PolicyRef).Scan(&currentVersion); err != nil {
			return nil, errors.Join(app.ErrNewsCurrentPolicyUnavailable, err)
		}
		if currentVersion != item.PolicyVersion {
			return nil, app.ErrNewsCurrentPolicyUnavailable
		}

		var value domain.NewsPolicyVersion
		var payload []byte
		var createdAt time.Time
		if err := tx.QueryRowContext(ctx, `SELECT policy_type, policy_ref, policy_version,
			payload_json, payload_hash, created_at
			FROM news_policy_versions
			WHERE policy_type = ? AND policy_ref = ? AND policy_version = ?`,
			item.PolicyType, item.PolicyRef, currentVersion,
		).Scan(&value.PolicyType, &value.PolicyRef, &value.PolicyVersion, &payload, &value.PayloadHash, &createdAt); err != nil {
			return nil, errors.Join(app.ErrNewsCurrentPolicyUnavailable, err)
		}
		value.Payload = append([]byte(nil), payload...)
		value.CreatedAt = createdAt.UTC()
		if value.PolicyType != item.PolicyType || value.PolicyRef != item.PolicyRef ||
			value.PolicyVersion != item.PolicyVersion || domain.ValidateNewsPolicyVersion(value) != nil {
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
	loaded map[string]domain.NewsPolicyVersion,
	evaluatedAt time.Time,
) (domain.CurrentAuthorizationPolicySet, error) {
	expected := observationPolicyVersions(observation)
	result := domain.CurrentAuthorizationPolicySet{
		EvaluatedAt: evaluatedAt.UTC(),
		Policies:    make([]domain.CurrentAuthorizationPolicy, 0, len(expected)),
	}
	sourceValue, ok := loaded[domain.NewsPolicyTypeSource+"\x00"+observation.SourceID]
	var source domain.SourcePolicy
	if !ok || decodeCurrentPolicy(sourceValue.Payload, &source) != nil {
		return domain.CurrentAuthorizationPolicySet{}, app.ErrNewsCurrentPolicyUnavailable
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
			PolicyType: value.PolicyType, PolicyRef: value.PolicyRef, PolicyVersion: value.PolicyVersion,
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
