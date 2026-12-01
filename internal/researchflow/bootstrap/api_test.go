package bootstrap

import (
	stderrors "errors"
	"fmt"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

func TestPublicAliasesShareAuthority(t *testing.T) {
	if StageSucceeded != domain.StageSucceeded || StageDegraded != domain.StageDegraded {
		t.Fatal("stage status aliases drifted from domain authority")
	}
	// 类型别名等价性由编译期赋值保证：改回独立类型定义会导致本测试文件无法编译。
	var identity RequestIdentity = application.RequestIdentity(nil)
	_ = identity
}

func TestErrorAliasesPreserveErrorsIs(t *testing.T) {
	tests := []struct {
		alias         error
		authoritative error
	}{
		{ErrUnauthenticated, application.ErrUnauthenticated},
		{ErrRunAccessDenied, application.ErrRunAccessDenied},
		{ErrIdempotencyConflict, application.ErrIdempotencyConflict},
		{ErrRunVersionConflict, application.ErrRunVersionConflict},
		{ErrRunCancellationDenied, application.ErrRunCancellationDenied},
		{ErrRunAlreadyTerminal, application.ErrRunAlreadyTerminal},
		{ErrRunCancellationUnavailable, application.ErrRunCancellationUnavailable},
		{ErrStageOutputIntegrity, application.ErrStageOutputIntegrity},
		{ErrInvalidCommand, domain.ErrInvalidCommand},
	}
	for _, tt := range tests {
		wrapped := fmt.Errorf("wrapped: %w", tt.alias)
		if !stderrors.Is(wrapped, tt.authoritative) {
			t.Fatalf("alias %v does not match authoritative %v", tt.alias, tt.authoritative)
		}
		if !stderrors.Is(tt.authoritative, tt.alias) {
			t.Fatalf("authoritative %v does not match alias %v", tt.authoritative, tt.alias)
		}
	}
}
