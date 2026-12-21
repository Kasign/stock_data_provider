package contract

import (
	"errors"
	"fmt"
	"testing"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
)

func TestContractAliasesMatchAuthority(t *testing.T) {
	constants := []struct {
		alias         string
		authoritative string
	}{
		{TradingFactsPayloadKind, quantapplication.TradingFactsPayloadKind},
		{OrderBookFactsPayloadKind, quantapplication.OrderBookFactsPayloadKind},
		{LimitPoolFactsPayloadKind, quantapplication.LimitPoolFactsPayloadKind},
	}
	for _, c := range constants {
		if c.alias != c.authoritative {
			t.Fatalf("constant %q drifted from %q", c.alias, c.authoritative)
		}
	}
	wrapped := fmt.Errorf("x: %w", ErrResultAssociationNotFound)
	if !errors.Is(wrapped, quantapplication.ErrResultAssociationNotFound) {
		t.Fatal("error alias drifted from authority")
	}
}

func TestInputInapplicableReasonCodeUsesPublishedReasons(t *testing.T) {
	err := fmt.Errorf("wrapped: %w", &quantapplication.InputNotApplicableError{ReasonCode: quantapplication.ReasonInputCoverageInsufficient})
	code, ok := InputInapplicableReasonCode("quant_trend_", err)
	if !ok || code != "quant_trend_input_coverage_insufficient" {
		t.Fatalf("mapping = (%q, %v), want quant_trend_input_coverage_insufficient", code, ok)
	}
	unknown := fmt.Errorf("wrapped: %w", &quantapplication.InputNotApplicableError{ReasonCode: "future_reason"})
	code, ok = InputInapplicableReasonCode("quant_trend_", unknown)
	if !ok || code != "quant_trend_input_not_applicable" {
		t.Fatalf("unknown mapping = (%q, %v), want generic fallback", code, ok)
	}
	if code, ok = InputInapplicableReasonCode("quant_trend_", errors.New("unrelated")); ok || code != "" {
		t.Fatalf("unrelated mapping = (%q, %v), want no mapping", code, ok)
	}
}
