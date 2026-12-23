package stockqa

import (
	"context"
	"errors"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

type quoteReaderStub struct {
	snapshot marketdataapp.QuoteSnapshot
	err      error
}

func (s quoteReaderStub) GetQuote(context.Context, string) (marketdataapp.QuoteSnapshot, error) {
	return s.snapshot, s.err
}

func validQuotePlan() QuestionPlan {
	now := time.Date(2026, 12, 23, 2, 0, 0, 0, time.UTC)
	return QuestionPlan{
		Domains: []DataDomain{DomainQuote},
		Security: &SecurityRef{
			Symbol: "sh600000", Code: "600000", Name: "浦发银行",
			Exchange: "SSE", Source: "eastmoney",
		},
		AnalysisTime: AnalysisTime{
			SystemAsOf: now, AsOf: now, Mode: AnalysisTimeCurrent,
		},
	}
}

func TestReadQuotePreservesDataSnapshot(t *testing.T) {
	price := 10.25
	quoteTime := time.Date(2026, 12, 23, 1, 59, 0, 0, time.UTC)
	want := marketdataapp.QuoteSnapshot{
		Symbol: "sh600000", Name: "浦发银行", CurrentPrice: &price,
		QuoteTime: &quoteTime, QuoteTimeSemantics: "provider_quote_time",
		Source: "eastmoney", SourceVersion: "v1",
		QualityStatus:  marketdataapp.QualityDegraded,
		QualityReasons: []string{"fallback_used"},
	}
	got, err := ReadQuote(context.Background(), quoteReaderStub{snapshot: want}, validQuotePlan())
	if err != nil {
		t.Fatalf("ReadQuote() error = %v", err)
	}
	if got.Symbol != want.Symbol || got.Snapshot.CurrentPrice != want.CurrentPrice ||
		got.Snapshot.QuoteTime != want.QuoteTime || got.Snapshot.SourceVersion != want.SourceVersion ||
		got.Snapshot.QualityStatus != marketdataapp.QualityDegraded ||
		len(got.Snapshot.QualityReasons) != 1 || got.Snapshot.QualityReasons[0] != "fallback_used" {
		t.Fatalf("ReadQuote() did not preserve Data snapshot: %+v", got)
	}
}

func TestReadQuoteRejectsWrongSymbolAndReaderError(t *testing.T) {
	wrong := marketdataapp.QuoteSnapshot{Symbol: "sz000001"}
	if _, err := ReadQuote(context.Background(), quoteReaderStub{snapshot: wrong}, validQuotePlan()); err == nil {
		t.Fatal("wrong-symbol Quote must be rejected")
	}
	providerErr := errors.New("provider unavailable")
	if _, err := ReadQuote(context.Background(), quoteReaderStub{err: providerErr}, validQuotePlan()); !errors.Is(err, providerErr) {
		t.Fatalf("ReadQuote() error = %v, want wrapped provider error", err)
	}
}

func TestReadQuoteRejectsHistoricalPlan(t *testing.T) {
	plan := validQuotePlan()
	plan.AnalysisTime.Mode = AnalysisTimeDate
	plan.AnalysisTime.AsOf = plan.AnalysisTime.SystemAsOf.Add(-24 * time.Hour)
	if _, err := ReadQuote(context.Background(), quoteReaderStub{}, plan); err == nil {
		t.Fatal("historical Quote plan must be rejected")
	}
}

func TestNewQuoteApplicationRequiresReader(t *testing.T) {
	if _, err := NewQuoteApplication(nil); err == nil {
		t.Fatal("NewQuoteApplication(nil) must fail")
	}
}
