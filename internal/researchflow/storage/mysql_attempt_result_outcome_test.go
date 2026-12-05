package storage

import (
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

// blocked 只接受"执行过但失败"的 Attempt；成功或超时都不能冒充输入不可用。
func TestValidAttemptStageOutcomeForBlockedStage(t *testing.T) {
	if !validAttemptStageOutcome(domain.AttemptFailed, domain.StageBlocked) {
		t.Fatal("blocked Stage must accept a failed Attempt")
	}
	for _, attempt := range []domain.AttemptStatus{
		domain.AttemptSucceeded, domain.AttemptDegraded,
		domain.AttemptTimedOut, domain.AttemptCancelled,
	} {
		if validAttemptStageOutcome(attempt, domain.StageBlocked) {
			t.Fatalf("blocked Stage must not accept Attempt status %s", attempt)
		}
	}
}

// 回归保护：加入 blocked 后，原有 failed/retry_wait 的允许组合不能放宽或收紧。
func TestValidAttemptStageOutcomeKeepsFailedSemantics(t *testing.T) {
	for _, attempt := range []domain.AttemptStatus{domain.AttemptFailed, domain.AttemptTimedOut} {
		if !validAttemptStageOutcome(attempt, domain.StageFailed) {
			t.Fatalf("failed Stage must accept Attempt status %s", attempt)
		}
	}
	if validAttemptStageOutcome(domain.AttemptSucceeded, domain.StageFailed) {
		t.Fatal("failed Stage must not accept a succeeded Attempt")
	}
}
