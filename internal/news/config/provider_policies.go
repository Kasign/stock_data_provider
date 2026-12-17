package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

// ProviderOutputPolicyRegistration 是代码内置的 Provider 输出策略版本绑定。
// 部署配置只决定 Provider 是否启用，不再要求用户维护策略 JSON。
type ProviderOutputPolicyRegistration struct {
	ProviderCode                 string
	PolicyRef                    string
	PolicyVersion                string
	ExpectedCurrentPolicyVersion string
	Policy                       domain.ProviderOutputPolicy
}

func (c Config) ProviderOutputPolicies() []ProviderOutputPolicyRegistration {
	out := make([]ProviderOutputPolicyRegistration, len(c.providerOutputPolicies))
	for i, value := range c.providerOutputPolicies {
		out[i] = cloneProviderOutputPolicyRegistration(value)
	}
	return out
}

func defaultProviderOutputPolicies(providerCodes []string) ([]ProviderOutputPolicyRegistration, error) {
	unique := make(map[string]struct{}, len(providerCodes))
	codes := make([]string, 0, len(providerCodes))
	for _, code := range providerCodes {
		if code == "" {
			continue
		}
		if _, exists := unique[code]; exists {
			continue
		}
		unique[code] = struct{}{}
		codes = append(codes, code)
	}
	sort.Strings(codes)

	result := make([]ProviderOutputPolicyRegistration, 0, len(codes))
	effectiveAt := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
	for _, code := range codes {
		policyRef := code + "-provider-output-policy"
		policyVersion := code + "-provider-output-policy-v1"
		allowedKinds := []domain.ContentKind{domain.ContentAbstract}
		storageModes := []domain.StorageMode{domain.StoragePersistentExcerpt}
		metadataFields := []string(nil)
		if code == "cninfo" {
			policyRef = "cninfo-provider-output-policy"
			policyVersion = "cninfo-provider-output-policy-v2"
			allowedKinds = append(allowedKinds, domain.ContentMetadata)
			storageModes = append(storageModes, domain.StoragePersistentMetadata)
			metadataFields = []string{"announcements.announcementTime"}
		}
		persistenceRetention := 24 * time.Hour
		if code == "cninfo" {
			// 官方公告元数据与摘录需要跨日历史回放；原始 Feed 观察和内容保留按该来源策略统一控制。
			persistenceRetention = 10 * 365 * 24 * time.Hour
		}
		policy := domain.ProviderOutputPolicy{
			Status:                  domain.AuthorizationApproved,
			AllowedPurposes:         []domain.Purpose{domain.PurposeInternalPersonalResearch},
			AllowedContentKinds:     allowedKinds,
			AllowRequestProcessing:  true,
			AllowCrossRequestCache:  false,
			MaxRequestRetention:     24 * time.Hour,
			MaxCacheRetention:       0,
			AllowedStorageModes:     storageModes,
			AllowedMetadataFields:   metadataFields,
			MaxPersistenceRetention: persistenceRetention,
			EffectiveAt:             effectiveAt,
			EvidenceRef:             "personal-use:provider-output:" + code,
		}
		payload, err := json.Marshal(policy)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(payload)
		version := domain.NewsPolicyVersion{
			PolicyType:    domain.NewsPolicyTypeProviderOutput,
			PolicyRef:     policyRef,
			PolicyVersion: policyVersion,
			Payload:       payload,
			PayloadHash:   hex.EncodeToString(sum[:]),
			CreatedAt:     effectiveAt,
		}
		if err := domain.ValidateNewsPolicyVersion(version); err != nil {
			return nil, fmt.Errorf("invalid built-in News Provider policy for %q: %w", code, err)
		}
		requests := []domain.CollectionPolicyRequest{
			{Purpose: domain.PurposeInternalPersonalResearch, ContentKind: domain.ContentAbstract, StorageMode: domain.StorageTransient, Retention: time.Hour},
			{Purpose: domain.PurposeInternalPersonalResearch, ContentKind: domain.ContentAbstract, StorageMode: domain.StoragePersistentExcerpt, Retention: time.Hour},
		}
		for _, field := range metadataFields {
			requests = append(requests, domain.CollectionPolicyRequest{
				Purpose: domain.PurposeInternalPersonalResearch, ContentKind: domain.ContentMetadata,
				StorageMode: domain.StoragePersistentMetadata, Retention: time.Hour, FieldPath: field,
			})
		}
		for _, request := range requests {
			if decision := domain.EvaluateProviderOutputPolicy(policy, request, effectiveAt); !decision.Allowed {
				return nil, fmt.Errorf("built-in News Provider policy for %q does not authorize required output", code)
			}
		}
		result = append(result, ProviderOutputPolicyRegistration{
			ProviderCode: code, PolicyRef: policyRef, PolicyVersion: policyVersion, Policy: policy,
		})
	}
	return result, nil
}

func validateProviderPolicyBindings(
	sources []FeedSource,
	policies []ProviderOutputPolicyRegistration,
) error {
	byCode := make(map[string]ProviderOutputPolicyRegistration, len(policies))
	for _, policy := range policies {
		byCode[policy.ProviderCode] = policy
	}
	for _, source := range sources {
		if source.ProviderCode == "" {
			continue
		}
		policy, exists := byCode[source.ProviderCode]
		if !exists || policy.PolicyRef != source.ProviderOutputPolicyRef ||
			policy.PolicyVersion != source.ProviderOutputPolicyVersionID {
			return fmt.Errorf("news config binding for source %q has no matching built-in provider policy", source.SourceID)
		}
	}
	return nil
}

func cloneProviderOutputPolicyRegistration(value ProviderOutputPolicyRegistration) ProviderOutputPolicyRegistration {
	value.Policy.AllowedPurposes = append([]domain.Purpose(nil), value.Policy.AllowedPurposes...)
	value.Policy.AllowedContentKinds = append([]domain.ContentKind(nil), value.Policy.AllowedContentKinds...)
	value.Policy.AllowedStorageModes = append([]domain.StorageMode(nil), value.Policy.AllowedStorageModes...)
	value.Policy.AllowedMetadataFields = append([]string(nil), value.Policy.AllowedMetadataFields...)
	value.Policy.ExpiresAt = cloneTime(value.Policy.ExpiresAt)
	return value
}
