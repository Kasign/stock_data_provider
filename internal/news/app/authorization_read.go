package app

import (
	"context"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
	evidencecontract "example.com/stock-analysis-flow/internal/news/contract/evidence"
)

var (
	ErrNewsCurrentPolicyUnavailable = errors.New("news.authorization.current_policy_unavailable")
	ErrNewsCurrentPolicyDenied      = errors.New("news.authorization.current_policy_denied")
)

// EvaluateNewsEvidenceReadAuthorization 在披露内容前复核当前策略。
// 最终正文读取必须在同一事务内再次执行当前策略检查。
type EvaluateNewsEvidenceReadAuthorization struct { now func() time.Time }

func NewEvaluateNewsEvidenceReadAuthorization() (*EvaluateNewsEvidenceReadAuthorization, error) {
	return &EvaluateNewsEvidenceReadAuthorization{now: time.Now}, nil
}

// ExecuteWithCurrentPolicies 使用原子读取事务锁定的当前策略集合判定。
// 读取权限由当前 Source、Endpoint、Provider 策略决定。
func (u *EvaluateNewsEvidenceReadAuthorization) ExecuteWithCurrentPolicies(
	ctx context.Context,
	observation domain.Observation,
	purposeCode string,
	contentLevel domain.AuthorizationContentLevel,
	current domain.CurrentAuthorizationPolicySet,
) error {
	if u == nil || u.now == nil || ctx == nil ||
		observation.ID == "" || purposeCode == "" || contentLevel == "" {
		return ErrInvalidEvidenceQuery
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	now := u.now().UTC()
	decision := domain.EvaluateNewsObservationCurrentPolicies(observation, current, now)
	if !decision.Allowed {
		return errors.Join(ErrNewsCurrentPolicyDenied, evidencecontract.ErrEvidenceAuthorizationDenied, errors.New(decision.ReasonCode))
	}
	return nil
}

