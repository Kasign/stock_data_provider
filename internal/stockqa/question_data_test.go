package stockqa

import (
	"context"
	"errors"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

type questionDailyBarsReaderStub struct {
	snapshot marketdataapp.DailyBarsV2Snapshot
	err      error
	calls    int
}

func (stub *questionDailyBarsReaderStub) GetDailyBarsV2(_ context.Context, query marketdataapp.DailyBarsQuery) (marketdataapp.DailyBarsV2Snapshot, error) {
	stub.calls++
	if stub.err != nil {
		return marketdataapp.DailyBarsV2Snapshot{}, stub.err
	}
	snapshot := stub.snapshot
	if snapshot.Symbol == "" {
		snapshot.Symbol = query.Symbol
	}
	if snapshot.Interval == "" {
		snapshot.Interval = "1d"
	}
	if snapshot.AdjustmentBasis == "" {
		snapshot.AdjustmentBasis = query.AdjustmentBasis
	}
	if snapshot.SystemObservedAtCutoff == nil {
		snapshot.SystemObservedAtCutoff = query.SystemObservedAtCutoff
	}
	return snapshot, nil
}

func preparedQuoteQuestion() PreparedQuestion {
	plan := validQuotePlan()
	return PreparedQuestion{Status: PreparationReady, Plan: &plan}
}

func TestReadPreparedQuestionReadsQuoteAndPreservesDataSnapshot(t *testing.T) {
	price := 10.25
	want := marketdataapp.QuoteSnapshot{
		Symbol: "sh600000", Name: "浦发银行", CurrentPrice: &price,
		Source: "eastmoney", SourceVersion: "v1",
		QualityStatus: marketdataapp.QualityDegraded, QualityReasons: []string{"fallback_used"},
	}
	quote, err := NewQuoteApplication(quoteReaderStub{snapshot: want})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadPreparedQuestion(context.Background(), preparedQuoteQuestion(), quote, nil)
	if err != nil {
		t.Fatalf("ReadPreparedQuestion() error = %v", err)
	}
	if got.Quote == nil || got.Quote.Snapshot.QualityStatus != marketdataapp.QualityDegraded ||
		got.Quote.Snapshot.CurrentPrice == nil || *got.Quote.Snapshot.CurrentPrice != price {
		t.Fatalf("Quote result did not preserve Data snapshot: %+v", got.Quote)
	}
}

func TestReadPreparedQuestionReadsDailyBars(t *testing.T) {
	now := time.Date(2026, 12, 23, 2, 0, 0, 0, time.UTC)
	cutoff := now
	reader := &questionDailyBarsReaderStub{snapshot: marketdataapp.DailyBarsV2Snapshot{
		QualityStatus: marketdataapp.QualityDegraded,
		Warnings: []string{"source_warning"},
	}}
	dailyBars, err := NewDailyBarsApplication(reader, marketdataapp.AdjustmentBackward)
	if err != nil {
		t.Fatal(err)
	}
	plan := dailyBarsPlan(now, now, nil, AnalysisTimeCurrent)
	got, err := ReadPreparedQuestion(context.Background(),
		PreparedQuestion{Status: PreparationReady, Plan: &plan}, nil, dailyBars)
	if err != nil {
		t.Fatalf("ReadPreparedQuestion() error = %v", err)
	}
	if reader.calls != 1 || got.DailyBars == nil {
		t.Fatalf("daily bars calls/result = %d/%+v, want one read", reader.calls, got.DailyBars)
	}
	if got.DailyBars.Snapshot.QualityStatus != marketdataapp.QualityDegraded ||
		len(got.DailyBars.Snapshot.Warnings) != 1 {
		t.Fatalf("Data quality evidence was not preserved: %+v", got.DailyBars.Snapshot)
	}
}

func TestReadPreparedQuestionDoesNotReadWhenPreparationIsNotReady(t *testing.T) {
	reader := &quoteReaderCountingStub{}
	quote, err := NewQuoteApplication(reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []PreparationStatus{
		PreparationNeedsClarification, PreparationUnsupported, PreparationFailed,
	} {
		got, err := ReadPreparedQuestion(context.Background(), PreparedQuestion{
			Status: status, Message: "不继续读取",
		}, quote, nil)
		if err != nil || got.Quote != nil {
			t.Fatalf("status %q result = %+v, %v; want no data read", status, got, err)
		}
	}
	if reader.calls != 0 {
		t.Fatalf("Quote reader called %d times, want 0", reader.calls)
	}
}

type quoteReaderCountingStub struct{ calls int }

func (stub *quoteReaderCountingStub) GetQuote(context.Context, string) (marketdataapp.QuoteSnapshot, error) {
	stub.calls++
	return marketdataapp.QuoteSnapshot{}, errors.New("should not be called")
}

func TestReadPreparedQuestionGeneralDoesNotRequireDataApplications(t *testing.T) {
	plan := QuestionPlan{Domains: []DataDomain{DomainGeneral}}
	got, err := ReadPreparedQuestion(context.Background(),
		PreparedQuestion{Status: PreparationReady, Plan: &plan}, nil, nil)
	if err != nil || got.Quote != nil || got.DailyBars != nil {
		t.Fatalf("general result = %+v, %v; want no Data reads", got, err)
	}
}

func TestReadPreparedQuestionRejectsReadyWithoutPlan(t *testing.T) {
	got, err := ReadPreparedQuestion(context.Background(),
		PreparedQuestion{Status: PreparationReady}, nil, nil)
	if err == nil || got.Prepared.Status != PreparationReady {
		t.Fatalf("result = %+v, %v; want invalid missing plan", got, err)
	}
}
