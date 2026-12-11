package app

import (
	"context"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

var (
	ErrNewsCurrentPolicyUnavailable = errors.New("news.authorization.current_policy_unavailable")
	ErrNewsCurrentPolicyDenied      = errors.New("news.authorization.current_policy_denied")
)

// CurrentNewsAuthorizationPolicyResolver 从 News 策略表读取当前策略，
// 并针对本次请求的用途和内容级别计算每项 Allows。
type CurrentNewsAuthorizationPolicyResolver interface {
	ResolveCurrentNewsAuthorizationPolicies(context.Context, domain.Observation, string, domain.AuthorizationContentLevel) (domain.CurrentAuthorizationPolicySet, error)
}

// EvaluateNewsEvidenceReadAuthorization 在披露内容前复核当前策略。
// 最终正文读取必须在同一事务内再次执行当前策略检查。
type EvaluateNewsEvidenceReadAuthorization struct {
	policies CurrentNewsAuthorizationPolicyResolver
	now      func() time.Time
}

func NewEvaluateNewsEvidenceReadAuthorization(
	policies CurrentNewsAuthorizationPolicyResolver,
) (*EvaluateNewsEvidenceReadAuthorization, error) {
	if policies == nil {
		return nil, ErrNewsCurrentPolicyUnavailable
	}
	return &EvaluateNewsEvidenceReadAuthorization{policies: policies, now: time.Now}, nil
}

// ExecuteWithCurrentPolicies 使用原子读取事务锁定的当前策略集合判定。
// 授权快照指纹不再作为第二套校验；实际读取权限由当前 Source、Endpoint、Provider 策略决定。
func (u *EvaluateNewsEvidenceReadAuthorization) ExecuteWithCurrentPolicies(
	ctx context.Context,
	binding domain.NewsAuthorizationBinding,
	observation domain.Observation,
	version domain.NewsItemVersion,
	callerRef string,
	purposeCode string,
	contentLevel domain.AuthorizationContentLevel,
	current domain.CurrentAuthorizationPolicySet,
) error {
	if u == nil || u.now == nil || ctx == nil ||
		domain.ValidateNewsAuthorizationBindingForEvidence(binding, observation, version) != nil ||
		binding.CallerRef != callerRef || binding.PurposeCode != purposeCode ||
		binding.RequestedContentLevel != contentLevel {
		return ErrInvalidAuthorizationSnapshot
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	now := u.now().UTC()
	// 在授权快照完全退出读取链路前，仍保留其决策/有效期检查；
	// 指纹校验已移除，当前策略版本仍由 Observation 独立核对。
	snapshotDecision := domain.EvaluateNewsAuthorizationUse(binding, now)
	if !snapshotDecision.Allowed {
		return errors.Join(ErrNewsCurrentPolicyDenied, errors.New(snapshotDecision.ReasonCode))
	}
	decision := domain.EvaluateNewsObservationCurrentPolicies(observation, current, now)
	if !decision.Allowed {
		return errors.Join(ErrNewsCurrentPolicyDenied, errors.New(decision.ReasonCode))
	}
	return nil
}

func (u *EvaluateNewsEvidenceReadAuthorization) Execute(
	ctx context.Context,
	binding domain.NewsAuthorizationBinding,
	observation domain.Observation,
	version domain.NewsItemVersion,
	callerRef string,
	purposeCode string,
	contentLevel domain.AuthorizationContentLevel,
) error {
	if u == nil || u.policies == nil || u.now == nil || ctx == nil ||
		domain.ValidateNewsAuthorizationBindingForEvidence(binding, observation, version) != nil ||
		binding.CallerRef != callerRef || binding.PurposeCode != purposeCode ||
		binding.RequestedContentLevel != contentLevel {
		return ErrInvalidAuthorizationSnapshot
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !domain.EvaluateNewsAuthorizationUse(binding, u.now().UTC()).Allowed {
		return ErrNewsCurrentPolicyDenied
	}
	current, err := u.policies.ResolveCurrentNewsAuthorizationPolicies(ctx, observation, purposeCode, contentLevel)
	if err != nil {
		return ErrNewsCurrentPolicyUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	decision := domain.EvaluateNewsObservationCurrentPolicies(observation, current, u.now().UTC())
	if !decision.Allowed {
		return errors.Join(ErrNewsCurrentPolicyDenied, errors.New(decision.ReasonCode))
	}
	return nil
}
