package bootstrap

import (
	stderrors "errors"
	"fmt"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

func TestPublicAPIExposesApplicationReadModel(t *testing.T) {
	// Bootstrap must expose the Application-owned read contract, not Domain entities.
	var readModel RunReadModel = application.RunReadModel{}
	var run RunSnapshot = application.RunSnapshot{}
	var stage StageSnapshot = application.StageSnapshot{}
	_ = readModel
	_ = run
	_ = stage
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
