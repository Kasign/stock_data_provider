package domain

import "time"

// CurrentAuthorizationPolicy 是可信策略 Owner 对当前策略的实时解析结果。
// Allows 必须针对本次请求的用途与内容级别计算，不可仅由策略存在推导。
type CurrentAuthorizationPolicy struct {
	PolicyType  string
	PolicyRef   string
	PayloadHash string
	Status      AuthorizationStatus
	EffectiveAt time.Time
	ExpiresAt   *time.Time
	Allows      bool
}

// CurrentAuthorizationPolicySet 是一次读取时取得的完整当前策略集合。
type CurrentAuthorizationPolicySet struct {
	EvaluatedAt time.Time
	Policies    []CurrentAuthorizationPolicy
}

// EvaluateNewsObservationCurrentPolicies 按 Observation 记录的策略身份，
// 用当前策略集合重新判定本次读取是否允许。
func EvaluateNewsObservationCurrentPolicies(
	observation Observation,
	current CurrentAuthorizationPolicySet,
	now time.Time,
) AuthorizationUseDecision {
	if now.IsZero() || current.EvaluatedAt.IsZero() ||
		current.EvaluatedAt.After(now) || current.Policies == nil ||
		!canonicalOpaqueRef(observation.SourceID) ||
		(observation.SourcePolicyHash == "" && observation.ProviderOutputPolicyRef == "") ||
		(observation.SourcePolicyHash != "" && len(observation.SourcePolicyHash) != 64) {
		return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_unavailable"}
	}

	expected := make([]AuthorizationPolicy, 0, 3)
	if observation.SourcePolicyHash != "" {
		expected = append(expected, AuthorizationPolicy{
			PolicyType: NewsPolicyTypeSource, PolicyRef: observation.SourceID,
			PayloadHash: observation.SourcePolicyHash,
		})
	}
	if observation.EndpointID != "" || observation.EndpointPolicyHash != "" {
		if !canonicalOpaqueRef(observation.EndpointID) ||
			len(observation.EndpointPolicyHash) != 64 {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.observation_policy_invalid"}
		}
		expected = append(expected, AuthorizationPolicy{
			PolicyType:  NewsPolicyTypeEndpoint,
			PolicyRef:   observation.EndpointID,
			PayloadHash: observation.EndpointPolicyHash,
		})
	}
	if observation.ProviderOutputPolicyRef != "" || observation.ProviderOutputPolicyHash != "" {
		if !canonicalOpaqueRef(observation.ProviderOutputPolicyRef) ||
			len(observation.ProviderOutputPolicyHash) != 64 {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.observation_policy_invalid"}
		}
		expected = append(expected, AuthorizationPolicy{
			PolicyType:  NewsPolicyTypeProviderOutput,
			PolicyRef:   observation.ProviderOutputPolicyRef,
			PayloadHash: observation.ProviderOutputPolicyHash,
		})
	}
	if len(current.Policies) != len(expected) {
		return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_unavailable"}
	}

	byIdentity := make(map[string]CurrentAuthorizationPolicy, len(current.Policies))
	for _, policy := range current.Policies {
		if !canonicalOpaqueRef(policy.PolicyType) ||
			!canonicalOpaqueRef(policy.PolicyRef) ||
			len(policy.PayloadHash) != 64 {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_invalid"}
		}
		key := policy.PolicyType + "\x00" + policy.PolicyRef
		if _, exists := byIdentity[key]; exists {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_invalid"}
		}
		byIdentity[key] = policy
	}
	for _, want := range expected {
		policy, exists := byIdentity[want.PolicyType+"\x00"+want.PolicyRef]
		if !exists {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_missing"}
		}
		switch policy.Status {
		case AuthorizationApproved, AuthorizationRestricted:
		case AuthorizationRevoked:
			return AuthorizationUseDecision{ReasonCode: "news.authorization.policy_revoked"}
		case AuthorizationPending:
			return AuthorizationUseDecision{ReasonCode: "news.authorization.policy_pending"}
		default:
			return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_status_unknown"}
		}
		if !policy.EffectiveAt.IsZero() && now.Before(policy.EffectiveAt) {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.policy_not_yet_effective"}
		}
		if policy.ExpiresAt != nil && !now.Before(*policy.ExpiresAt) {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.policy_expired"}
		}
		if !policy.Allows {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_denied"}
		}
	}
	return AuthorizationUseDecision{Allowed: true}
}
