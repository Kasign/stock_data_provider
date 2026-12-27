package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/service"
)

type fakeDataService struct {
	securityTradingStatus    *model.SecurityTradingStatusSnapshot
	securityTradingStatusErr error
	securityStatusCalls      int
	lastSecuritySymbol       string
	lastSecurityTradeDate    string
	lastSecurityAsOf         time.Time
	tradingCalendar          *model.TradingCalendarSnapshot
	tradingCalendarErr       error
	tradingCalendarCalls     int
	lastCalendarStart        string
	lastCalendarEnd          string
	lastCalendarAsOf         time.Time
	quote                    *model.Quote
	quoteErr                 error
	currentBars              []model.DailyBar
	currentWarnings          []string
	currentCoverage          service.DailyBarCoverageEvidence
	currentErr               error
	pitBars                  []model.DailyBar
	pitWarnings              []string
	pitCoverage              service.DailyBarCoverageEvidence
	pitErr                   error
	fundamentals             *model.FundamentalsSnapshot
	fundamentalsErr          error
	valuations               *model.ValuationSnapshot
	valuationsErr            error
	stockSearch              *model.StockSearchSnapshot
	stockSearchErr           error
	currentCalls             int
	pitCalls                 int
	currentFundamentalsCalls int
	pitFundamentalsCalls     int
	currentValuationsCalls   int
	pitValuationsCalls       int
	lastAsOf                 time.Time
	lastFundamentalsAsOf     time.Time
	lastValuationsAsOf       time.Time
}

func (f *fakeDataService) SecurityTradingStatusAsOf(_ context.Context, symbol, tradeDate string, asOf time.Time) (*model.SecurityTradingStatusSnapshot, error) {
	f.securityStatusCalls++
	f.lastSecuritySymbol, f.lastSecurityTradeDate, f.lastSecurityAsOf = symbol, tradeDate, asOf
	return f.securityTradingStatus, f.securityTradingStatusErr
}

func (f *fakeDataService) TradingCalendarAsOf(_ context.Context, startDate, endDate string, asOf time.Time) (*model.TradingCalendarSnapshot, error) {
	f.tradingCalendarCalls++
	f.lastCalendarStart, f.lastCalendarEnd, f.lastCalendarAsOf = startDate, endDate, asOf
	return f.tradingCalendar, f.tradingCalendarErr
}

func (f *fakeDataService) Quote(context.Context, string) (*model.Quote, bool, error) {
	return f.quote, false, f.quoteErr
}

func (f *fakeDataService) SearchStocks(context.Context, string, int) (*model.StockSearchSnapshot, error) {
	return f.stockSearch, f.stockSearchErr
}

func (f *fakeDataService) DailyBars(context.Context, string, string, string, int, model.AdjustmentBasis) ([]model.DailyBar, bool, []string, error) {
	f.currentCalls++
	return f.currentBars, false, f.currentWarnings, f.currentErr
}

func (f *fakeDataService) DailyBarsAsOf(_ context.Context, _, _, _ string, _ int, _ model.AdjustmentBasis, asOf time.Time) ([]model.DailyBar, []string, error) {
	f.pitCalls++
	f.lastAsOf = asOf
	return f.pitBars, f.pitWarnings, f.pitErr
}

func (f *fakeDataService) DailyBarsWithCoverageEvidence(ctx context.Context, symbol, start, end string, limit int, basis model.AdjustmentBasis) ([]model.DailyBar, bool, []string, service.DailyBarCoverageEvidence, error) {
	bars, cacheHit, warnings, err := f.DailyBars(ctx, symbol, start, end, limit, basis)
	return bars, cacheHit, warnings, f.currentCoverage, err
}

func (f *fakeDataService) DailyBarsAsOfWithCoverageEvidence(ctx context.Context, symbol, start, end string, limit int, basis model.AdjustmentBasis, asOf time.Time) ([]model.DailyBar, []string, service.DailyBarCoverageEvidence, error) {
	bars, warnings, err := f.DailyBarsAsOf(ctx, symbol, start, end, limit, basis, asOf)
	return bars, warnings, f.pitCoverage, err
}

func (f *fakeDataService) Fundamentals(context.Context, string, int, int) (*model.FundamentalsSnapshot, bool, error) {
	f.currentFundamentalsCalls++
	return f.fundamentals, false, f.fundamentalsErr
}

func (f *fakeDataService) FundamentalsAsOf(_ context.Context, _ string, _, _ int, asOf time.Time) (*model.FundamentalsSnapshot, error) {
	f.pitFundamentalsCalls++
	f.lastFundamentalsAsOf = asOf
	return f.fundamentals, f.fundamentalsErr
}

func (f *fakeDataService) Valuations(context.Context, []string) (*model.ValuationSnapshot, bool, error) {
	f.currentValuationsCalls++
	return f.valuations, false, f.valuationsErr
}

func (f *fakeDataService) ValuationsAsOf(_ context.Context, _ []string, asOf time.Time) (*model.ValuationSnapshot, error) {
	f.pitValuationsCalls++
	f.lastValuationsAsOf = asOf
	return f.valuations, f.valuationsErr
}

func TestReaderGetTradingCalendarAsOfReturnsOnlyExchangeTradingDates(t *testing.T) {
	asOf := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	observed := asOf.Add(time.Hour)
	backend := &fakeDataService{tradingCalendar: &model.TradingCalendarSnapshot{
		CalendarRef: "calendar:sha256:test", StartDate: "2026-12-14", EndDate: "2026-12-18",
		TradingDays: 4, QualityStatus: model.QualityValid, QualityReasons: []string{"provider_calendar_confirmed"},
		SystemObservedAt: &observed,
		Items: []model.TradingCalendarDay{
			{Date: "2026-12-14", IsTradingDay: true},
			{Date: "2026-12-15", IsTradingDay: true},
			{Date: "2026-12-16", IsTradingDay: false},
			{Date: "2026-12-17", IsTradingDay: true},
			{Date: "2026-12-18", IsTradingDay: true},
		},
	}}
	// 直接注入测试后端，避免为单个 Reader 测试构造完整 DataService。
	reader := &Reader{backend: backend}
	got, err := reader.GetTradingCalendarAsOf(context.Background(), "2026-12-14", "2026-12-18", asOf)
	if err != nil {
		t.Fatal(err)
	}
	if backend.tradingCalendarCalls != 1 || backend.lastCalendarStart != "2026-12-14" ||
		backend.lastCalendarEnd != "2026-12-18" || !backend.lastCalendarAsOf.Equal(asOf) {
		t.Fatalf("historical calendar query was not forwarded exactly: %+v", backend)
	}
	if got.CalendarRef != "calendar:sha256:test" || got.QualityStatus != app.QualityValid ||
		len(got.TradingDates) != 4 || got.TradingDates[0] != "2026-12-14" ||
		got.TradingDates[2] != "2026-12-17" || got.SystemObservedAt == nil ||
		!got.SystemObservedAt.Equal(observed) {
		t.Fatalf("historical trading calendar was mapped incorrectly: %+v", got)
	}
}

func TestReaderGetDailyBarsV2PreservesSameEvaluationCalendarRef(t *testing.T) {
	now := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	observedAt := now.Add(time.Minute)
	recordedAt := now.Add(2 * time.Minute)
	closeValue := 10.5
	bar := model.DailyBar{
		Symbol: "600000.SH", TradeDate: "2026-11-06", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: closeValue,
		Source: "fixture", SourceVersion: "fixture-v1", FetchedAt: now,
		NormalizedAt: now, RecordedAt: &recordedAt, SystemObservedAt: &observedAt,
		QualityStatus: model.QualityValid, NormalizationVer: "norm-v1",
	}
	currentCoverage := service.DailyBarCoverageEvidence{
		CalendarRef: "sha256:calendar-current", CalendarQualityStatus: model.QualityValid,
		ExpectedTradingDays: 20, MinimumRequiredBars: 13, CoverageBasis: "exchange_calendar",
		CoverageSufficient: true,
	}
	pitCoverage := service.DailyBarCoverageEvidence{
		CalendarRef: "sha256:calendar-asof", CalendarQualityStatus: model.QualityValid,
		ExpectedTradingDays: 18, MinimumRequiredBars: 12, CoverageBasis: "exchange_calendar",
		CoverageSufficient: true, Warnings: []string{"calendar_fixture_note"},
	}
	backend := &fakeDataService{
		currentBars: []model.DailyBar{bar}, pitBars: []model.DailyBar{bar},
		currentCoverage: currentCoverage, pitCoverage: pitCoverage,
	}
	reader := &Reader{backend: backend}
	current, err := reader.GetDailyBarsV2(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-11-06", Limit: 20,
		AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2(current) error = %v", err)
	}
	if current.Interval != "1d" || current.TradingCalendarRef == nil || *current.TradingCalendarRef != currentCoverage.CalendarRef ||
		current.CoverageEvidence.ExpectedTradingDays != 20 || current.CoverageEvidence.MinimumRequiredBars != 13 ||
		current.CoverageEvidence.CoverageBasis != "exchange_calendar" || !current.CoverageEvidence.CoverageSufficient {
		t.Fatalf("current v2 snapshot did not preserve coverage calendar evidence: %+v", current)
	}
	cutoff := now.Add(2 * time.Hour)
	pit, err := reader.GetDailyBarsV2(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-11-06", Limit: 20,
		AdjustmentBasis: app.AdjustmentNone, SystemObservedAtCutoff: &cutoff,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2(PIT) error = %v", err)
	}
	if pit.TradingCalendarRef == nil || *pit.TradingCalendarRef != pitCoverage.CalendarRef ||
		pit.Bars[0].RecordedAt == nil || !pit.Bars[0].RecordedAt.Equal(recordedAt) ||
		pit.CoverageEvidence.CalendarQualityStatus != app.QualityValid ||
		len(pit.CoverageEvidence.Warnings) != 1 ||
		pit.Warnings[0] != "calendar_fixture_note" {
		t.Fatalf("PIT v2 snapshot did not preserve as-of calendar evidence: %+v", pit)
	}
	if backend.currentCalls != 1 || backend.pitCalls != 1 || !backend.lastAsOf.Equal(cutoff) {
		t.Fatalf("v2 current/PIT backend calls or cutoff mismatch: current=%d PIT=%d asOf=%s", backend.currentCalls, backend.pitCalls, backend.lastAsOf)
	}

	degradedBackend := &fakeDataService{
		currentBars: []model.DailyBar{bar},
		currentCoverage: service.DailyBarCoverageEvidence{
			CalendarRef: "sha256:calendar-conflicted", CalendarQualityStatus: model.QualityDegraded,
			ExpectedTradingDays: 20, MinimumRequiredBars: 13, CoverageBasis: "exchange_calendar",
			CoverageSufficient: true, Warnings: []string{"daily_bar_coverage_uses_degraded_trading_calendar"},
		},
	}
	degradedReader := &Reader{backend: degradedBackend}
	degraded, err := degradedReader.GetDailyBarsV2(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-11-06", Limit: 20,
		AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2(degraded calendar) error = %v", err)
	}
	if degraded.TradingCalendarRef != nil || degraded.CoverageEvidence.CoverageBasis != "degraded_exchange_calendar" ||
		degraded.QualityStatus != app.QualityDegraded ||
		!containsReaderString(degraded.Warnings, "daily_bar_coverage_calendar_quality_unreliable") ||
		degraded.Bars[0].QualityStatus != app.QualityDegraded {
		t.Fatalf("v2 must not claim a reliable CalendarRef for a conflicted calendar: %+v", degraded)
	}
	*pit.TradingCalendarRef = "mutated"
	pit.CoverageEvidence.Warnings[0] = "mutated"
	if backend.pitCoverage.CalendarRef == "mutated" || backend.pitCoverage.Warnings[0] == "mutated" {
		t.Fatal("v2 snapshot must not alias backend calendar evidence")
	}

	unreferencedBackend := &fakeDataService{
		currentBars: []model.DailyBar{bar},
		currentCoverage: service.DailyBarCoverageEvidence{
			CalendarQualityStatus: model.QualityValid, ExpectedTradingDays: 20,
			MinimumRequiredBars: 13, CoverageBasis: "exchange_calendar_unreferenced",
			CoverageSufficient: true,
		},
	}
	unreferencedReader := &Reader{backend: unreferencedBackend}
	unreferenced, err := unreferencedReader.GetDailyBarsV2(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-11-06", Limit: 20,
		AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2(unreferenced calendar) error = %v", err)
	}
	if unreferenced.TradingCalendarRef != nil || unreferenced.QualityStatus != app.QualityDegraded ||
		len(unreferenced.Warnings) != 1 ||
		unreferenced.Warnings[0] != "daily_bar_coverage_calendar_reference_unavailable" ||
		unreferenced.Bars[0].QualityStatus != app.QualityDegraded {
		t.Fatalf("v2 must explicitly degrade a calendar without a durable ref: %+v", unreferenced)
	}

	unboundedBackend := &fakeDataService{
		currentBars: []model.DailyBar{bar},
		currentCoverage: service.DailyBarCoverageEvidence{
			CalendarRef: "sha256:calendar-not-accepted", CalendarQualityStatus: model.QualityValid,
			ExpectedTradingDays: 20, MinimumRequiredBars: 13,
			CoverageBasis: "exchange_calendar", CoverageSufficient: true,
		},
	}
	unboundedReader := &Reader{backend: unboundedBackend}
	unbounded, err := unboundedReader.GetDailyBarsV2(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", Limit: 20, AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2(unbounded range) error = %v", err)
	}
	if unbounded.TradingCalendarRef != nil || unbounded.CoverageEvidence.CoverageBasis != "unbounded_range_estimate" ||
		unbounded.QualityStatus != app.QualityDegraded ||
		len(unbounded.Warnings) != 1 ||
		unbounded.Warnings[0] != "daily_bar_coverage_explicit_range_required_for_calendar_ref" {
		t.Fatalf("v2 must not expose a calendar ref for an unbounded query: %+v", unbounded)
	}
}

func TestReaderGetDailyBarsV2RejectsDegradedCalendarStatusWithoutWarning(t *testing.T) {
	now := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	bar := model.DailyBar{
		Symbol: "600000.SH", TradeDate: "2026-11-06", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Source: "fixture", SourceVersion: "fixture-v1", FetchedAt: now,
		NormalizedAt: now, QualityStatus: model.QualityValid,
	}
	backend := &fakeDataService{
		currentBars: []model.DailyBar{bar},
		currentCoverage: service.DailyBarCoverageEvidence{
			CalendarRef:           "sha256:calendar-degraded",
			CalendarQualityStatus: model.QualityDegraded,
			CoverageBasis:         "exchange_calendar",
			CoverageSufficient:    true,
		},
	}
	reader := &Reader{backend: backend}
	got, err := reader.GetDailyBarsV2(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-11-06",
		Limit: 20, AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2(degraded calendar status) error = %v", err)
	}
	if got.TradingCalendarRef != nil || got.QualityStatus != app.QualityDegraded ||
		got.CoverageEvidence.CalendarQualityStatus != app.QualityDegraded ||
		got.CoverageEvidence.CoverageBasis != "degraded_exchange_calendar" ||
		!containsReaderString(got.Warnings, "daily_bar_coverage_calendar_quality_unreliable") {
		t.Fatalf("V2 must distrust a degraded calendar even when its warning list is empty: %+v", got)
	}
}

func TestReaderGetDailyBarsV2DegradesBarsWhenCalendarIsOnlyWeekdayEstimate(t *testing.T) {
	now := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	bar := model.DailyBar{
		Symbol: "600000.SH", TradeDate: "2026-11-06", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Source: "fixture", SourceVersion: "fixture-v1", FetchedAt: now,
		NormalizedAt: now, QualityStatus: model.QualityValid,
	}
	backend := &fakeDataService{
		currentBars: []model.DailyBar{bar},
		currentCoverage: service.DailyBarCoverageEvidence{
			CalendarQualityStatus: model.QualityDegraded,
			CoverageBasis:         "weekday_estimate", CoverageSufficient: true,
			Warnings: []string{"daily_bar_coverage_historical_calendar_snapshot_unavailable"},
		},
	}
	reader := &Reader{backend: backend}
	got, err := reader.GetDailyBarsV2(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-11-06",
		Limit: 20, AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2(weekday estimate) error = %v", err)
	}
	if got.TradingCalendarRef != nil || got.CoverageEvidence.CoverageBasis != "degraded_exchange_calendar" ||
		got.QualityStatus != app.QualityDegraded || len(got.Bars) != 1 ||
		got.Bars[0].QualityStatus != app.QualityDegraded ||
		!containsReaderString(got.Warnings, "daily_bar_coverage_calendar_quality_unreliable") {
		t.Fatalf("V2 must degrade each bar when no observed exchange-calendar reference exists: %+v", got)
	}
}

func TestReaderGetDailyBarsV2DegradesBarsWhenExchangeCalendarReferenceIsMissing(t *testing.T) {
	now := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	bar := model.DailyBar{
		Symbol: "600000.SH", TradeDate: "2026-11-06", Period: "1d",
		Open: 10, High: 11, Low: 9, Close: 10.5,
		Source: "fixture", SourceVersion: "fixture-v1", FetchedAt: now,
		NormalizedAt: now, QualityStatus: model.QualityValid,
	}
	backend := &fakeDataService{
		currentBars: []model.DailyBar{bar},
		currentCoverage: service.DailyBarCoverageEvidence{
			CalendarQualityStatus: model.QualityValid,
			CoverageBasis:         "exchange_calendar",
			CoverageSufficient:    true,
		},
	}
	reader := &Reader{backend: backend}
	got, err := reader.GetDailyBarsV2(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", StartDate: "2026-10-01", EndDate: "2026-11-06",
		Limit: 20, AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBarsV2(missing calendar ref) error = %v", err)
	}
	if got.TradingCalendarRef != nil || got.QualityStatus != app.QualityDegraded ||
		got.CoverageEvidence.CalendarQualityStatus != app.QualityDegraded ||
		len(got.Bars) != 1 || got.Bars[0].QualityStatus != app.QualityDegraded ||
		!containsReaderString(got.Warnings, "daily_bar_coverage_calendar_reference_unavailable") {
		t.Fatalf("V2 must not trust an exchange-calendar label without its persisted reference: %+v", got)
	}
}

func TestReaderGetQuotePreservesNullablePrecisionAndMetadata(t *testing.T) {
	price := 12.34
	volume := int64(9007199254740993)
	quoteTime := time.Date(2026, 11, 9, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	rawVolume := 123.5
	source := &model.Quote{
		Symbol: "600000.SH", Name: "浦发银行", CurrentPrice: &price, Volume: &volume,
		QuoteTime: &quoteTime, QuoteTimeSemantics: "provider_snapshot_time",
		Source: "eastmoney", SourceVersion: "fixture-v1", FetchedAt: quoteTime.Add(time.Second),
		NormalizedAt: quoteTime.Add(2 * time.Second), RawVolume: &rawVolume, RawVolumeUnit: "手",
		VolumeUnit: "shares", AmountUnit: "CNY", AdjustmentBasis: model.AdjustmentNone,
		QualityStatus: model.QualityDegraded, QualityReasons: []string{"amount_missing_from_provider"},
		FallbackFrom: "tushare", FallbackReason: "primary provider timeout",
		RequestID: "req-123", NormalizationVer: "norm-v1",
	}
	reader := &Reader{backend: &fakeDataService{quote: source}}

	got, err := reader.GetQuote(context.Background(), "600000.SH")
	if err != nil {
		t.Fatalf("GetQuote() error = %v", err)
	}
	if got.CurrentPrice == nil || *got.CurrentPrice != price {
		t.Fatalf("CurrentPrice = %v, want %v", got.CurrentPrice, price)
	}
	if got.Volume == nil || *got.Volume != volume {
		t.Fatalf("Volume = %v, want exact int64 %d", got.Volume, volume)
	}
	if got.Change != nil || got.Amount != nil {
		t.Fatalf("nullable values were changed: Change=%v Amount=%v", got.Change, got.Amount)
	}
	if got.QuoteTime == nil || !got.QuoteTime.Equal(quoteTime) || got.QuoteTimeSemantics != "provider_snapshot_time" {
		t.Fatalf("provider quote time metadata was not preserved: %+v", got)
	}
	if got.Source != "eastmoney" || got.SourceVersion != "fixture-v1" || got.NormalizationVersion != "norm-v1" {
		t.Fatalf("source/version metadata was not preserved: %+v", got)
	}
	if got.QualityStatus != app.QualityDegraded || len(got.QualityReasons) != 1 || got.FallbackFrom != "tushare" || got.RequestID != "req-123" {
		t.Fatalf("quality/fallback/request metadata was not preserved: %+v", got)
	}

	*got.Volume = 1
	got.QualityReasons[0] = "mutated"
	if *source.Volume != volume || source.QualityReasons[0] != "amount_missing_from_provider" {
		t.Fatal("Application DTO must not alias mutable pointers or slices owned by DataService")
	}
}

func TestReaderGetDailyBarsSelectsCurrentAndPITUseCases(t *testing.T) {
	providerTime := time.Date(2026, 11, 6, 7, 0, 0, 0, time.UTC)
	systemObservedAt := providerTime.Add(time.Minute)
	factorObservedAt := providerTime.Add(2 * time.Minute)
	volume := int64(1234567890123)
	amount := 987654.32
	changePercent := 1.25
	ma5, ma20, ma120, ma250 := 10.5, 10.2, 9.8, 8.7
	rawVolume, rawAmount := 1234567.89, 987654.32
	exactRawAmount, exactAmountCNY, exactChangePercent := "987654.321000", "987654.321000", "1.2300"
	exactScale := 6
	exactOpenEvidence := &model.DailyBarDecimalEvidence{
		EvidenceKind: model.DailyBarPrecisionEvidenceObservedToken,
		SourceToken:  "10.500400", SourceFractionDigits: &exactScale,
	}
	exactRawAmountEvidence := &model.DailyBarDecimalEvidence{
		EvidenceKind: model.DailyBarPrecisionEvidenceObservedToken,
		SourceToken:  exactRawAmount, SourceFractionDigits: &exactScale,
	}
	exactChangePercentScale := 4
	exactChangePercentEvidence := &model.DailyBarDecimalEvidence{
		EvidenceKind: model.DailyBarPrecisionEvidenceObservedToken,
		SourceToken:  exactChangePercent, SourceFractionDigits: &exactChangePercentScale,
	}
	current := model.DailyBar{
		Symbol:                                "600000.SH",
		TradeDate:                             "2026-11-06",
		IsPartial:                             true,
		Period:                                "1d",
		Open:                                  10,
		High:                                  11,
		Low:                                   9,
		Close:                                 10.5,
		MA5:                                   &ma5,
		MA20:                                  &ma20,
		MA120:                                 &ma120,
		MA250:                                 &ma250,
		Volume:                                &volume,
		Amount:                                &amount,
		ChangePercent:                         &changePercent,
		AdjustmentBasis:                       model.AdjustmentForward,
		AdjustmentMethod:                      "provider_forward",
		AdjustmentRefDate:                     "2026-11-06",
		AdjustmentFactorSource:                "eastmoney",
		AdjustmentFactorSourceVersion:         "factor-v2",
		AdjustmentFactorRevisionHash:          "factor-revision-v2",
		AdjustmentFactorSetHash:               "factor-set-v2",
		AdjustmentFactorReferenceRevisionHash: "reference-revision-v2",
		AdjustmentAlgorithmVersion:            "cumulative_adj_factor_v1",
		AdjustmentFactorSystemObservedAt:      &factorObservedAt,
		Source:                                "eastmoney",
		SourceVersion:                         "bars-v3",
		FetchedAt:                             providerTime.Add(3 * time.Minute),
		NormalizedAt:                          providerTime.Add(4 * time.Minute),
		SystemObservedAt:                      &systemObservedAt,
		RawVolume:                             &rawVolume,
		RawVolumeUnit:                         "手",
		RawAmount:                             &rawAmount,
		RawAmountUnit:                         "CNY",
		RawAmountField:                        "amount",
		VolumeUnit:                            "shares",
		AmountUnit:                            "CNY",
		QualityStatus:                         model.QualityValid,
		QualityReasons:                        []string{"source_contract_verified"},
		FallbackFrom:                          "tushare",
		FallbackReason:                        "primary_timeout",
		RequestID:                             "req-bars",
		NormalizationVer:                      "norm-v1",
		ExactValues: &model.DailyBarExactValues{
			Open: "10.0001", High: "11.0002", Low: "9.0003", Close: "10.5004",
			RawVolume: "12345", RawAmount: &exactRawAmount, AmountCNY: &exactAmountCNY,
			OpenEvidence: exactOpenEvidence, RawAmountEvidence: exactRawAmountEvidence,
			AmountCNYEvidence: exactRawAmountEvidence, ChangePercent: &exactChangePercent,
			ChangePercentSourceField: "pct_chg",
			ChangePercentEvidence:    exactChangePercentEvidence,
		},
	}
	backend := &fakeDataService{
		currentBars:     []model.DailyBar{current},
		currentWarnings: []string{"bars_truncated_to_limit"},
		pitBars:         []model.DailyBar{current},
		pitWarnings:     []string{"daily_bars_reconstructed_from_recorded_revisions"},
	}
	reader := &Reader{backend: backend}

	live, err := reader.GetDailyBars(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", Limit: 120, AdjustmentBasis: app.AdjustmentForward,
	})
	if err != nil {
		t.Fatalf("GetDailyBars(current) error = %v", err)
	}
	if backend.currentCalls != 1 || backend.pitCalls != 0 {
		t.Fatalf("current/PIT calls = %d/%d, want 1/0", backend.currentCalls, backend.pitCalls)
	}
	if live.QualityStatus != app.QualityValid || live.Bars[0].VolumeUnit != "shares" || live.Bars[0].AmountUnit != "CNY" {
		t.Fatalf("current snapshot metadata mismatch: %+v", live)
	}
	if len(live.Bars) != 1 || live.Bars[0].AdjustmentReferenceDate != "2026-11-06" ||
		live.Bars[0].AdjustmentBasis != app.AdjustmentForward ||
		live.Bars[0].AdjustmentMethod != "provider_forward" ||
		live.Bars[0].AdjustmentFactorSource != "eastmoney" ||
		live.Bars[0].AdjustmentFactorSourceVersion != "factor-v2" ||
		live.Bars[0].AdjustmentFactorRevisionHash != "factor-revision-v2" ||
		live.Bars[0].AdjustmentFactorSetHash != "factor-set-v2" ||
		live.Bars[0].AdjustmentFactorReferenceRevisionHash != "reference-revision-v2" ||
		live.Bars[0].AdjustmentAlgorithmVersion != "cumulative_adj_factor_v1" ||
		live.Bars[0].NormalizationVersion != "norm-v1" ||
		!live.Bars[0].IsPartial || live.Bars[0].ChangePercent == nil || *live.Bars[0].ChangePercent != changePercent ||
		live.Bars[0].MA20 == nil || *live.Bars[0].MA20 != ma20 ||
		live.Bars[0].MA120 == nil || *live.Bars[0].MA120 != ma120 ||
		live.Bars[0].MA250 == nil || *live.Bars[0].MA250 != ma250 ||
		live.Bars[0].RawVolume == nil || *live.Bars[0].RawVolume != rawVolume ||
		live.Bars[0].RawVolumeUnit != "手" ||
		live.Bars[0].RawAmount == nil || *live.Bars[0].RawAmount != rawAmount ||
		live.Bars[0].RawAmountUnit != "CNY" || live.Bars[0].RawAmountField != "amount" ||
		live.Bars[0].FallbackFrom != "tushare" || live.Bars[0].FallbackReason != "primary_timeout" ||
		live.Bars[0].RequestID != "req-bars" || len(live.Bars[0].QualityReasons) != 1 {
		t.Fatalf("daily-bar provenance/nullable metadata was not preserved: %+v", live.Bars)
	}
	if live.Bars[0].ExactValues == nil || live.Bars[0].ExactValues.Close != "10.5004" ||
		live.Bars[0].ExactValues.RawVolume != "12345" || live.Bars[0].ExactValues.RawAmount == nil ||
		*live.Bars[0].ExactValues.RawAmount != exactRawAmount || live.Bars[0].ExactValues.AmountCNY == nil ||
		*live.Bars[0].ExactValues.AmountCNY != exactAmountCNY ||
		live.Bars[0].ExactValues.OpenEvidence == nil ||
		live.Bars[0].ExactValues.OpenEvidence.SourceToken != "10.500400" ||
		live.Bars[0].ExactValues.OpenEvidence.SourceFractionDigits == nil ||
		*live.Bars[0].ExactValues.OpenEvidence.SourceFractionDigits != exactScale ||
		live.Bars[0].ExactValues.AmountCNYEvidence == nil ||
		live.Bars[0].ExactValues.AmountCNYEvidence.SourceToken != exactRawAmount ||
		live.Bars[0].ExactValues.ChangePercent == nil ||
		*live.Bars[0].ExactValues.ChangePercent != exactChangePercent ||
		live.Bars[0].ExactValues.ChangePercentSourceField != "pct_chg" ||
		live.Bars[0].ExactValues.ChangePercentEvidence == nil ||
		live.Bars[0].ExactValues.ChangePercentEvidence.SourceToken != exactChangePercent {
		t.Fatalf("exact decimal sidecar was not preserved through Application Port: %+v", live.Bars[0].ExactValues)
	}
	if live.Bars[0].SystemObservedAt == nil || !live.Bars[0].SystemObservedAt.Equal(systemObservedAt) {
		t.Fatalf("system observation timestamp was not preserved: %+v", live.Bars[0])
	}
	*live.Bars[0].Volume = 1
	*live.Bars[0].ExactValues.RawAmount = "mutated"
	*live.Bars[0].ExactValues.ChangePercent = "mutated"
	live.Bars[0].ExactValues.OpenEvidence.SourceToken = "mutated"
	*live.Bars[0].ExactValues.OpenEvidence.SourceFractionDigits = 1
	live.Bars[0].QualityReasons[0] = "mutated"
	live.Warnings[0] = "mutated"
	if *current.Volume != volume || current.ExactValues == nil || *current.ExactValues.RawAmount != exactRawAmount ||
		current.QualityReasons[0] != "source_contract_verified" ||
		current.ExactValues.OpenEvidence.SourceToken != "10.500400" ||
		*current.ExactValues.ChangePercent != exactChangePercent ||
		current.ExactValues.ChangePercentSourceField != "pct_chg" ||
		*current.ExactValues.OpenEvidence.SourceFractionDigits != exactScale ||
		backend.currentWarnings[0] != "bars_truncated_to_limit" {
		t.Fatal("Application DTO must not alias DataService daily-bar pointers or slices")
	}

	cutoff := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	pit, err := reader.GetDailyBars(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", Limit: 120, AdjustmentBasis: app.AdjustmentForward,
		SystemObservedAtCutoff: &cutoff,
	})
	if err != nil {
		t.Fatalf("GetDailyBars(PIT) error = %v", err)
	}
	if backend.currentCalls != 1 || backend.pitCalls != 1 || !backend.lastAsOf.Equal(cutoff) {
		t.Fatalf("PIT cutoff was not forwarded exactly: current=%d PIT=%d as_of=%s", backend.currentCalls, backend.pitCalls, backend.lastAsOf)
	}
	if pit.SystemObservedAtCutoff == nil || !pit.SystemObservedAtCutoff.Equal(cutoff) {
		t.Fatalf("PIT cutoff was not echoed in the Application DTO: %+v", pit)
	}
	if len(pit.Bars) != 1 || pit.Bars[0].ExactValues == nil || pit.Bars[0].ExactValues.Close != "10.5004" ||
		pit.Bars[0].ExactValues.RawAmount == nil || *pit.Bars[0].ExactValues.RawAmount != exactRawAmount {
		t.Fatalf("PIT Application DTO lost exact decimal sidecar: %+v", pit.Bars)
	}
	if pit.QualityStatus != app.QualityValid {
		t.Fatalf("PIT quality = %q, want valid because revision reconstruction is informational", pit.QualityStatus)
	}
}

func TestReaderRejectsMissingContextAndPreservesBackendErrors(t *testing.T) {
	if _, err := (*Reader)(nil).GetQuote(context.Background(), "600000.SH"); err == nil {
		t.Fatal("nil Reader must be rejected")
	}
	if _, err := (&Reader{backend: &fakeDataService{}}).GetQuote(nil, "600000.SH"); err == nil {
		t.Fatal("nil context must be rejected")
	}
	wantErr := errors.New("provider unavailable")
	reader := &Reader{backend: &fakeDataService{quoteErr: wantErr}}
	if _, err := reader.GetQuote(context.Background(), "600000.SH"); !errors.Is(err, wantErr) {
		t.Fatalf("GetQuote() error = %v, want wrapped/preserved %v", err, wantErr)
	}
}

func TestReaderGetDailyBarsRejectsInvalidContextAndPreservesBackendErrors(t *testing.T) {
	query := app.DailyBarsQuery{Symbol: "600000.SH", Limit: 10, AdjustmentBasis: app.AdjustmentNone}
	if _, err := (*Reader)(nil).GetDailyBars(context.Background(), query); err == nil {
		t.Fatal("nil Reader must be rejected")
	}
	reader := &Reader{backend: &fakeDataService{}}
	if _, err := reader.GetDailyBars(nil, query); err == nil {
		t.Fatal("nil context must be rejected")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := reader.GetDailyBars(ctx, query); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context error = %v, want context.Canceled", err)
	}
	wantErr := errors.New("daily bars unavailable")
	reader = &Reader{backend: &fakeDataService{currentErr: wantErr}}
	if _, err := reader.GetDailyBars(context.Background(), query); !errors.Is(err, wantErr) {
		t.Fatalf("GetDailyBars() error = %v, want preserved %v", err, wantErr)
	}
}

func TestReaderGetDailyBarsEmptyResultRemainsUnknown(t *testing.T) {
	reader := &Reader{backend: &fakeDataService{}}
	got, err := reader.GetDailyBars(context.Background(), app.DailyBarsQuery{
		Symbol: "600000.SH", Limit: 10, AdjustmentBasis: app.AdjustmentNone,
	})
	if err != nil {
		t.Fatalf("GetDailyBars() error = %v", err)
	}
	if got.QualityStatus != app.QualityUnknown || len(got.Bars) != 0 {
		t.Fatalf("empty data must remain unknown, got %+v", got)
	}
}

func TestReaderGetFundamentalsSelectsCurrentAndPITUseCases(t *testing.T) {
	availableAt := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	observedAt := availableAt.Add(time.Minute)
	snapshot := &model.FundamentalsSnapshot{
		Symbol:  "600519.SH",
		Year:    2025,
		Quarter: 4,
		HasData: true,
		Sections: []model.FundamentalSection{{
			Category:        "profitability",
			ReportDate:      "2025-12-31",
			PublicationDate: "2026-03-20",
			AvailableAt:     &availableAt,
			HasData:         true,
			Metrics:         []model.FundamentalMetric{{Key: "roe", Name: "净资产收益率", Value: 0.12, Unit: "ratio", SourceField: "roe"}},
			QualityStatus:   model.QualityDegraded,
			QualityReasons:  []string{"source_time_precision_date_only"},
		}},
		Source:           "tushare",
		SourceVersion:    "fund-v2",
		FetchedAt:        availableAt.Add(2 * time.Minute),
		SystemObservedAt: &observedAt,
		QualityStatus:    model.QualityDegraded,
		QualityReasons:   []string{"some_sections_unavailable"},
	}
	backend := &fakeDataService{fundamentals: snapshot}
	reader := &Reader{backend: backend}
	query := app.FundamentalsQuery{Symbol: "600519.SH", Year: 2025, Quarter: 4}
	current, err := reader.GetFundamentals(context.Background(), query)
	if err != nil {
		t.Fatalf("GetFundamentals(current) error = %v", err)
	}
	if backend.currentFundamentalsCalls != 1 || backend.pitFundamentalsCalls != 0 ||
		current.Symbol != snapshot.Symbol || current.Year != snapshot.Year || current.Quarter != snapshot.Quarter ||
		current.Source != snapshot.Source || current.SourceVersion != snapshot.SourceVersion ||
		current.QualityStatus != app.QualityDegraded || len(current.Sections) != 1 ||
		current.Sections[0].AvailableAt == nil || !current.Sections[0].AvailableAt.Equal(availableAt) ||
		current.Sections[0].Metrics[0].SourceField != "roe" || current.Sections[0].Metrics[0].Unit != "ratio" {
		t.Fatalf("fundamentals current mapping mismatch: calls=%d/%d result=%+v", backend.currentFundamentalsCalls, backend.pitFundamentalsCalls, current)
	}
	*current.Sections[0].AvailableAt = availableAt.Add(time.Hour)
	current.Sections[0].Metrics[0].Key = "mutated"
	current.Sections[0].QualityReasons[0] = "mutated"
	if !snapshot.Sections[0].AvailableAt.Equal(availableAt) ||
		snapshot.Sections[0].Metrics[0].Key != "roe" ||
		snapshot.Sections[0].QualityReasons[0] != "source_time_precision_date_only" {
		t.Fatal("fundamentals Application DTO aliases backend data")
	}
	cutoff := availableAt.Add(30 * time.Minute)
	query.SystemObservedAtCutoff = &cutoff
	historical, err := reader.GetFundamentals(context.Background(), query)
	if err != nil {
		t.Fatalf("GetFundamentals(PIT) error = %v", err)
	}
	if backend.currentFundamentalsCalls != 1 || backend.pitFundamentalsCalls != 1 ||
		!backend.lastFundamentalsAsOf.Equal(cutoff) ||
		historical.SystemObservedAt == nil || !historical.SystemObservedAt.Equal(observedAt) {
		t.Fatalf("fundamentals PIT mapping mismatch: %+v", historical)
	}
}

func TestReaderGetValuationsSelectsCurrentAndPITUseCases(t *testing.T) {
	providerTime := time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)
	observedAt := providerTime.Add(time.Minute)
	pe, pb := 25.5, 3.2
	snapshot := &model.ValuationSnapshot{
		RequestedSymbols: []string{"600519.SH"},
		Total:            1,
		Items: []model.ValuationItem{{
			Symbol:         "600519.SH",
			Code:           "600519",
			Name:           "贵州茅台",
			PETTM:          &pe,
			PBMRQ:          &pb,
			Source:         "eastmoney",
			SourceVersion:  "valuation-v3",
			FetchedAt:      providerTime,
			QualityStatus:  model.QualityDegraded,
			QualityReasons: []string{"some_metric_missing"},
		}},
		ProviderReportDate: "2026-11-05",
		ProviderTimestamp:  &providerTime,
		Source:             "eastmoney",
		SourceVersion:      "valuation-v3",
		FetchedAt:          providerTime,
		SystemObservedAt:   &observedAt,
		QualityStatus:      model.QualityDegraded,
		QualityReasons:     []string{"provider_timestamp_is_aggregate"},
	}
	backend := &fakeDataService{valuations: snapshot}
	reader := &Reader{backend: backend}
	query := app.ValuationsQuery{Symbols: []string{"600519.SH"}}
	current, err := reader.GetValuations(context.Background(), query)
	if err != nil {
		t.Fatalf("GetValuations(current) error = %v", err)
	}
	if backend.currentValuationsCalls != 1 || backend.pitValuationsCalls != 0 ||
		current.Total != 1 || len(current.Items) != 1 || current.Items[0].PETTM == nil ||
		*current.Items[0].PETTM != pe || current.Items[0].PBMRQ == nil || *current.Items[0].PBMRQ != pb ||
		current.ProviderReportDate != "2026-11-05" || current.ProviderTimestamp == nil ||
		current.SourceVersion != "valuation-v3" || current.QualityStatus != app.QualityDegraded {
		t.Fatalf("valuation current mapping mismatch: calls=%d/%d result=%+v", backend.currentValuationsCalls, backend.pitValuationsCalls, current)
	}
	*current.Items[0].PETTM = 1
	current.Items[0].QualityReasons[0] = "mutated"
	current.RequestedSymbols[0] = "mutated"
	if *snapshot.Items[0].PETTM != pe || snapshot.Items[0].QualityReasons[0] != "some_metric_missing" ||
		snapshot.RequestedSymbols[0] != "600519.SH" {
		t.Fatal("valuations Application DTO aliases backend data")
	}
	cutoff := observedAt.Add(time.Minute)
	query.SystemObservedAtCutoff = &cutoff
	historical, err := reader.GetValuations(context.Background(), query)
	if err != nil {
		t.Fatalf("GetValuations(PIT) error = %v", err)
	}
	if backend.currentValuationsCalls != 1 || backend.pitValuationsCalls != 1 ||
		!backend.lastValuationsAsOf.Equal(cutoff) ||
		historical.SystemObservedAt == nil || !historical.SystemObservedAt.Equal(observedAt) {
		t.Fatalf("valuation PIT mapping mismatch: %+v", historical)
	}
}

func TestReaderFundamentalsAndValuationsPreserveBackendErrors(t *testing.T) {
	fundamentalsErr := errors.New("fundamentals storage unavailable")
	valuationsErr := errors.New("valuations revision not found")
	reader := &Reader{backend: &fakeDataService{
		fundamentalsErr: fundamentalsErr,
		valuationsErr:   valuationsErr,
	}}
	if _, err := reader.GetFundamentals(context.Background(), app.FundamentalsQuery{
		Symbol: "600519.SH", Year: 2025, Quarter: 4,
	}); !errors.Is(err, fundamentalsErr) {
		t.Fatalf("GetFundamentals() error = %v, want %v", err, fundamentalsErr)
	}
	if _, err := reader.GetValuations(context.Background(), app.ValuationsQuery{
		Symbols: []string{"600519.SH"},
	}); !errors.Is(err, valuationsErr) {
		t.Fatalf("GetValuations() error = %v, want %v", err, valuationsErr)
	}
	if _, err := reader.GetFundamentals(nil, app.FundamentalsQuery{}); err == nil {
		t.Fatal("GetFundamentals must reject nil context")
	}
	if _, err := reader.GetValuations(nil, app.ValuationsQuery{}); err == nil {
		t.Fatal("GetValuations must reject nil context")
	}
}

// 历史日历仅缺上游发布时间戳时，PIT 序列不能因此整体降级，否则 DATA-CTR-007
// Close Series 会因为 aggregate quality 非 valid 而永久无法创建。
func TestAggregateQualityTreatsHistoricalCalendarTimestampGapAsInformational(t *testing.T) {
	bars := []model.DailyBar{{QualityStatus: model.QualityValid}}
	if got := aggregateQuality(bars, []string{"daily_bar_coverage_calendar_snapshot_time_unverified"}); got != app.QualityValid {
		t.Fatalf("historical calendar timestamp gap must not degrade valid PIT bars, got %q", got)
	}
	if got := aggregateQuality(bars, []string{"daily_bar_coverage_uses_degraded_trading_calendar"}); got != app.QualityDegraded {
		t.Fatalf("genuinely degraded trading-calendar coverage must degrade valid PIT bars, got %q", got)
	}
}

func TestReaderSearchStocksPreservesIdentityAndSourceQuality(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 18, 1, 2, 3, 0, time.UTC)
	backend := &fakeDataService{stockSearch: &model.StockSearchSnapshot{
		Query: "贵州茅台", Total: 1,
		Items:  []model.StockSearchItem{{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH"}},
		Source: "tencent", SourceVersion: "directory-v1", FetchedAt: fetchedAt,
		QualityStatus: model.QualityDegraded, QualityReasons: []string{"provider_directory_timestamp_not_exposed"},
	}}
	reader := &Reader{backend: backend}
	got, err := reader.SearchStocks(context.Background(), app.SecuritySearchQuery{Query: "贵州茅台", Limit: 10})
	if err != nil {
		t.Fatalf("SearchStocks() error = %v", err)
	}
	if got.Query != "贵州茅台" || got.Total != 1 || len(got.Items) != 1 ||
		got.Items[0].Symbol != "600519.SH" || got.Items[0].Code != "600519" ||
		got.Items[0].Name != "贵州茅台" || got.Items[0].Exchange != "SH" {
		t.Fatalf("SearchStocks() identity mapping = %+v", got)
	}
	if got.Source != "tencent" || got.SourceVersion != "directory-v1" ||
		!got.FetchedAt.Equal(fetchedAt) || got.QualityStatus != app.QualityDegraded ||
		len(got.QualityReasons) != 1 || got.QualityReasons[0] != "provider_directory_timestamp_not_exposed" {
		t.Fatalf("SearchStocks() provenance mapping = %+v", got)
	}
	got.Items[0].Name = "changed"
	got.QualityReasons[0] = "changed"
	if backend.stockSearch.Items[0].Name != "贵州茅台" ||
		backend.stockSearch.QualityReasons[0] != "provider_directory_timestamp_not_exposed" {
		t.Fatal("SearchStocks() result must not alias DataService response")
	}
}

func TestReaderSearchStocksDistinguishesEmptyResultAndFailure(t *testing.T) {
	empty := &fakeDataService{stockSearch: &model.StockSearchSnapshot{
		Query: "不存在的证券", Total: 0, Items: []model.StockSearchItem{},
		Source: "tencent", SourceVersion: "directory-v1",
		QualityStatus: model.QualityValid,
	}}
	reader := &Reader{backend: empty}
	got, err := reader.SearchStocks(context.Background(), app.SecuritySearchQuery{Query: "不存在的证券", Limit: 10})
	if err != nil || got.Total != 0 || len(got.Items) != 0 {
		t.Fatalf("successful empty search must remain a successful empty result: got=%+v err=%v", got, err)
	}

	failed := &fakeDataService{stockSearchErr: errors.New("provider unavailable")}
	reader = &Reader{backend: failed}
	if _, err := reader.SearchStocks(context.Background(), app.SecuritySearchQuery{Query: "贵州茅台", Limit: 10}); err == nil {
		t.Fatal("provider failure must be returned as an error")
	}
}

func TestReaderSearchStocksRejectsNilContext(t *testing.T) {
	reader := &Reader{backend: &fakeDataService{}}
	if _, err := reader.SearchStocks(nil, app.SecuritySearchQuery{Query: "贵州茅台", Limit: 10}); err == nil {
		t.Fatal("SearchStocks() must reject nil context")
	}
}

func TestReaderGetHistoricalSecurityIdentityAsOfUsesPITAndDoesNotClaimDelistingCompleteness(t *testing.T) {
	asOf := time.Date(2026, 12, 27, 7, 0, 0, 0, time.UTC)
	observed := asOf.Add(-time.Hour)
	record := &model.SecurityTradingStatusSnapshot{
		Symbol: "600000.SH", TradeDate: "2026-12-25", SecurityName: "浦发银行",
		NameEffectiveFrom: "2026-01-01", ListingDate: "1999-11-10", ListingStatusKnown: true,
		DelistingStatus: model.DelistingStatusNormal, TradingDayKnown: true, IsTradingDay: true,
		Source: "tushare", SourceVersion: "fixture-v1", AvailableAt: &observed,
		SystemObservedAt: &observed, QualityStatus: model.QualityValid,
	}
	backend := &fakeDataService{securityTradingStatus: record}
	reader := &Reader{backend: backend}
	got, err := reader.GetHistoricalSecurityIdentityAsOf(context.Background(), "600000", "2026-12-25", asOf)
	if err != nil {
		t.Fatal(err)
	}
	if backend.securityStatusCalls != 1 || backend.lastSecuritySymbol != "600000.SH" ||
		backend.lastSecurityTradeDate != "2026-12-25" || !backend.lastSecurityAsOf.Equal(asOf) {
		t.Fatalf("PIT identity query was not forwarded: %+v", backend)
	}
	if got.Identifier != "CN_SECURITY_SYMBOL:600000.SH" || got.IdentifierKind != "normalized_symbol" ||
		!got.ListedByDate || got.MembershipStatus != "membership_unverified_delisting" || got.MembershipQualityStatus != app.QualityDegraded ||
		got.DelistingStatus != string(model.DelistingStatusNormal) || got.AvailableAt == nil ||
		!got.AvailableAt.Equal(observed) || got.Source != "tushare" {
		t.Fatalf("historical identity facts were not mapped: %+v", got)
	}
	// 当前来源模型没有实际退市日期；不得把 ListingDate 已到或 DelistingStatus=normal
	// 错当成目标日仍有效的完整成员资格证明。
	if !containsReaderString(got.QualityReasons, "historical_delisting_date_unavailable_for_membership") {
		t.Fatalf("missing membership uncertainty reason: %+v", got)
	}
	if got.MembershipStatus == "listed" || got.MembershipStatus == "active" {
		t.Fatalf("identity reader overclaimed historical membership: %+v", got)
	}
}

func TestReaderGetHistoricalSecurityIdentityAsOfMarksNotYetListed(t *testing.T) {
	asOf := time.Date(2026, 12, 27, 7, 0, 0, 0, time.UTC)
	backend := &fakeDataService{securityTradingStatus: &model.SecurityTradingStatusSnapshot{
		Symbol: "688001.SH", TradeDate: "2020-01-02", ListingDate: "2020-07-22",
		ListingStatusKnown: true, Source: "tushare", SourceVersion: "fixture-v1",
		QualityStatus: model.QualityDegraded,
	}}
	reader := &Reader{backend: backend}
	got, err := reader.GetHistoricalSecurityIdentityAsOf(context.Background(), "688001.SH", "2020-01-02", asOf)
	if err != nil {
		t.Fatal(err)
	}
	if got.ListedByDate || got.MembershipStatus != "not_yet_listed" || got.MembershipQualityStatus != app.QualityValid {
		t.Fatalf("pre-listing security must not be treated as a valid member: %+v", got)
	}
}
