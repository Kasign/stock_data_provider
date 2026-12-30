package registry

import (
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/domain"
)

// TestCalculationContextAndRegistryGate 验证计算上下文门禁通过后按 Code 读取当前定义。
func TestCalculationContextAndRegistryGate(t *testing.T) {
	r := New()
	entry := validEntry("momentum_20d")
	if err := r.Register(entry); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	now := time.Date(2026, 11, 6, 8, 1, 0, 0, time.UTC)
	validContext := domain.CalculationContext{
		SystemAsOf: now.Add(-time.Minute), TradeDate: "2026-11-06",
		InputSnapshotRefs: []string{"data_snapshot:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		AdjustmentBasis:   domain.AdjustmentBasisForward, QualityPolicy: domain.QualityPolicyStrict,
	}
	resolve := func(ctx domain.CalculationContext, code string) (Entry, error) {
		if err := ctx.Validate(true); err != nil {
			return Entry{}, err
		}
		return r.Lookup(code)
	}

	resolved, err := resolve(validContext, "momentum_20d")
	if err != nil {
		t.Fatalf("resolve() error = %v", err)
	}
	if resolved.Code != entry.Code {
		t.Fatalf("resolved entry = %+v, want Code %s", resolved, entry.Code)
	}

	invalidContext := validContext
	invalidContext.AdjustmentBasis = domain.AdjustmentBasisUnknown
	if _, err := resolve(invalidContext, "momentum_20d"); !errors.Is(err, domain.ErrUnknownAdjustmentBasis) {
		t.Fatalf("expected invalid price context to fail before registry lookup, got %v", err)
	}
	if _, err := resolve(validContext, "unknown_metric"); !errors.Is(err, ErrUnknownEntry) {
		t.Fatalf("expected unknown metric Code to fail lookup, got %v", err)
	}
}
