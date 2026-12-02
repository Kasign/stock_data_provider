package apperrors

import (
	stderrors "errors"
	"fmt"
	"testing"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
)

func TestClassifyPolicyErrorRecognizesAuthoritativeSentinels(t *testing.T) {
	tests := []struct {
		err  error
		want PolicyErrorKind
	}{
		{fmt.Errorf("change: %w", quantapplication.ErrInvalidPolicyChange), PolicyErrorInvalid},
		{fmt.Errorf("version: %w", quantapplication.ErrPolicyVersionConflict), PolicyErrorConflict},
		{fmt.Errorf("owner: %w", quantapplication.ErrPolicyOwnerUnavailable), PolicyErrorOwnerUnavail},
		{stderrors.New("boom"), PolicyErrorNone},
		{nil, PolicyErrorNone},
	}
	for _, tt := range tests {
		if got := ClassifyPolicyError(tt.err); got != tt.want {
			t.Fatalf("ClassifyPolicyError(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}
