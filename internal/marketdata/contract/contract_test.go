package contract

import (
	"errors"
	"fmt"
	"testing"

	marketdataapplication "example.com/stock-analysis-flow/internal/marketdata/application"
	marketdataauthorization "example.com/stock-analysis-flow/internal/marketdata/authorization"
)

func TestAliasesMatchAuthority(t *testing.T) {
	if DailyBarsPolicyRef != marketdataauthorization.DailyBarsPolicyRef ||
		SecurityStatusFactsPolicyRef != marketdataauthorization.SecurityStatusFactsPolicyRef ||
		OrderBookFactsPolicyRef != marketdataauthorization.OrderBookFactsPolicyRef {
		t.Fatal("policy refs drifted from authority")
	}
}

func TestClassifyDataPolicyErrorMatchesOriginalSentinelMapping(t *testing.T) {
	tests := []struct {
		err  error
		want DataPolicyErrorKind
	}{
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyNotPublished), DataPolicyErrorNotPublished},
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyInvalidChange), DataPolicyErrorInvalid},
		{fmt.Errorf("x: %w", marketdataauthorization.ErrPolicyInvalid), DataPolicyErrorInvalid},
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyOwnerDenied), DataPolicyErrorOwnerDenied},
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyOwnerUnavailable), DataPolicyErrorUnavailable},
		{errors.New("boom"), DataPolicyErrorNone},
		{nil, DataPolicyErrorNone},
		{errors.Join(marketdataapplication.ErrDataPolicyNotPublished,
			marketdataapplication.ErrDataPolicyInvalidChange), DataPolicyErrorNotPublished},
	}
	for _, tt := range tests {
		if got := ClassifyDataPolicyError(tt.err); got != tt.want {
			t.Fatalf("ClassifyDataPolicyError(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}
