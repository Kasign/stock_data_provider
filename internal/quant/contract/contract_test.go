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
