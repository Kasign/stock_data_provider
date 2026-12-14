package domain

import "time"

// CurrentAuthorizationPolicy 是可信策略 Owner 对当前策略版本的实时解析结果。
// Allows 必须针对本次请求的用途与内容级别计算，不可仅由策略版本存在推导。
type CurrentAuthorizationPolicy struct {
	PolicyType    string
	PolicyRef     string
	PolicyVersion string
	Status        AuthorizationStatus
	EffectiveAt   time.Time
	ExpiresAt     *time.Time
	Allows        bool
}

// CurrentAuthorizationPolicySet 是一次读取时取得的完整当前策略集合。
type CurrentAuthorizationPolicySet struct {
	EvaluatedAt time.Time
	Policies    []CurrentAuthorizationPolicy
}

// EvaluateNewsObservationCurrentPolicies checks the policy versions captured by
// an Observation against the policy set read for the current request. It does
// not require or reconstruct an authorization snapshot.
func EvaluateNewsObservationCurrentPolicies(
	observation Observation,
	current CurrentAuthorizationPolicySet,
	now time.Time,
) AuthorizationUseDecision {
	if now.IsZero() || current.EvaluatedAt.IsZero() ||
		current.EvaluatedAt.After(now) || current.Policies == nil ||
		!canonicalOpaqueRef(observation.SourceID) ||
		(observation.SourcePolicyVersionID == "" && observation.ProviderOutputPolicyRef == "") ||
		(observation.SourcePolicyVersionID != "" && !canonicalOpaqueRef(observation.SourcePolicyVersionID)) {
		return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_unavailable"}
	}

	expected := make([]AuthorizationPolicyVersion, 0, 3)
	if observation.SourcePolicyVersionID != "" {
		expected = append(expected, AuthorizationPolicyVersion{
			PolicyType: NewsPolicyTypeSource, PolicyRef: observation.SourceID,
			PolicyVersion: observation.SourcePolicyVersionID,
		})
	}
	if observation.EndpointID != "" || observation.EndpointPolicyVersionID != "" {
		if !canonicalOpaqueRef(observation.EndpointID) ||
			!canonicalOpaqueRef(observation.EndpointPolicyVersionID) {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.observation_policy_invalid"}
		}
		expected = append(expected, AuthorizationPolicyVersion{
			PolicyType:    NewsPolicyTypeEndpoint,
			PolicyRef:     observation.EndpointID,
			PolicyVersion: observation.EndpointPolicyVersionID,
		})
	}
	if observation.ProviderOutputPolicyRef != "" || observation.ProviderOutputPolicyVersionID != "" {
		if !canonicalOpaqueRef(observation.ProviderOutputPolicyRef) ||
			!canonicalOpaqueRef(observation.ProviderOutputPolicyVersionID) {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.observation_policy_invalid"}
		}
		expected = append(expected, AuthorizationPolicyVersion{
			PolicyType:    NewsPolicyTypeProviderOutput,
			PolicyRef:     observation.ProviderOutputPolicyRef,
			PolicyVersion: observation.ProviderOutputPolicyVersionID,
		})
	}
	if len(current.Policies) != len(expected) {
		return AuthorizationUseDecision{ReasonCode: "news.authorization.current_policy_unavailable"}
	}

	byIdentity := make(map[string]CurrentAuthorizationPolicy, len(current.Policies))
	for _, policy := range current.Policies {
		if !canonicalOpaqueRef(policy.PolicyType) ||
			!canonicalOpaqueRef(policy.PolicyRef) ||
			!canonicalOpaqueRef(policy.PolicyVersion) {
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
		if policy.PolicyVersion != want.PolicyVersion {
			return AuthorizationUseDecision{ReasonCode: "news.authorization.policy_version_changed"}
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
