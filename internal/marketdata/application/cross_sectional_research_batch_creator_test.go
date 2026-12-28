package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

type crossSectionalBatchCalendarReaderFunc func(context.Context, string, string, time.Time) (app.TradingCalendarSnapshot, error)

func (f crossSectionalBatchCalendarReaderFunc) GetTradingCalendarAsOf(ctx context.Context, startDate, endDate string, asOf time.Time) (app.TradingCalendarSnapshot, error) {
	return f(ctx, startDate, endDate, asOf)
}

type crossSectionalBatchPolicyResolverFake struct {
	*dataAuthorizationPolicyStoreFake
}

func (f *crossSectionalBatchPolicyResolverFake) ResolveCurrentDataAuthorizationPolicyByRef(
	ctx context.Context, policyRef string,
) (authorization.CurrentPolicy, error) {
	current, err := f.ResolveCurrentDataAuthorizationPolicy(ctx)
	if err != nil {
		return authorization.CurrentPolicy{}, err
	}
	current.Version.PolicyRef = policyRef
	return current, nil
}

var _ app.TradingCalendarReader = crossSectionalBatchCalendarReaderFunc(nil)

type crossSectionalBatchSnapshotRepositoryFake struct {
	batch           app.CrossSectionalResearchBatchSnapshot
	batchSaveCalls  int
	singleSaveCalls int
	decisionStore   *dataAuthorizationDecisionStoreFake
	currentPolicy   authorization.CurrentPolicy
}

func (f *crossSectionalBatchSnapshotRepositoryFake) SaveCrossSectionalResearchSnapshot(context.Context, app.CrossSectionalResearchSnapshot) error {
	f.singleSaveCalls++
	return nil
}

func (f *crossSectionalBatchSnapshotRepositoryFake) GetCrossSectionalResearchSnapshot(context.Context, string) (app.CrossSectionalResearchSnapshot, error) {
	return app.CrossSectionalResearchSnapshot{}, errors.New("unexpected single snapshot read")
}

func (f *crossSectionalBatchSnapshotRepositoryFake) SaveCrossSectionalResearchBatchSnapshot(_ context.Context, snapshot app.CrossSectionalResearchBatchSnapshot) error {
	f.batchSaveCalls++
	f.batch = snapshot
	return nil
}

func (f *crossSectionalBatchSnapshotRepositoryFake) GetCrossSectionalResearchBatchSnapshot(_ context.Context, snapshotRef string) (app.CrossSectionalResearchBatchSnapshot, error) {
	if f.batch.SnapshotRef != snapshotRef {
		return app.CrossSectionalResearchBatchSnapshot{}, errors.New("batch snapshot not found")
	}
	return f.batch, nil
}

var (
	_ snapshotport.CrossSectionalResearchSnapshotRepository      = (*crossSectionalBatchSnapshotRepositoryFake)(nil)
	_ snapshotport.CrossSectionalResearchBatchSnapshotRepository = (*crossSectionalBatchSnapshotRepositoryFake)(nil)
	_ app.DataAuthorizedCrossSectionalResearchBatchRepository    = (*crossSectionalBatchSnapshotRepositoryFake)(nil)
)

func (f *crossSectionalBatchSnapshotRepositoryFake) ReadDataAuthorizedCrossSectionalResearchBatchSnapshot(
	ctx context.Context, authorizationRef, snapshotRef string,
) (app.DataAuthorizationDecision, app.CrossSectionalResearchBatchSnapshot, authorization.CurrentPolicy, error) {
	if f.batch.SnapshotRef != snapshotRef || f.decisionStore == nil {
		return app.DataAuthorizationDecision{}, app.CrossSectionalResearchBatchSnapshot{}, authorization.CurrentPolicy{}, errors.New("authorized batch snapshot not found")
	}
	decision, err := f.decisionStore.GetDataAuthorizationDecision(ctx, authorizationRef)
	if err != nil {
		return app.DataAuthorizationDecision{}, app.CrossSectionalResearchBatchSnapshot{}, authorization.CurrentPolicy{}, err
	}
	return decision, f.batch, f.currentPolicy, nil
}

func crossSectionalBatchTestDailyBar(symbol, tradeDate string, basis app.AdjustmentBasis, referenceDate string) app.DailyBar {
	fractionDigits := 2
	amountFractionDigits := 0
	evidence := func(token string, digits *int) *app.DailyBarDecimalEvidence {
		return &app.DailyBarDecimalEvidence{
			EvidenceKind: "observed_token", SourceToken: token, SourceFractionDigits: digits,
		}
	}
	return app.DailyBar{
		Symbol: symbol, TradeDate: tradeDate, Period: "1d", AdjustmentBasis: basis,
		AdjustmentAlgorithmVersion: "test-adjustment-v1", AdjustmentReferenceDate: referenceDate,
		Source: "baostock", SourceVersion: "interface-v1", QualityStatus: app.QualityValid,
		ExactValues: &app.DailyBarExactValues{
			Open: "10.20", High: "10.30", Low: "10.10", Close: "10.25",
			RawVolume: "1000", AmountCNY: stringPointer("10250"),
			OpenEvidence:      evidence("10.20", &fractionDigits),
			HighEvidence:      evidence("10.30", &fractionDigits),
			LowEvidence:       evidence("10.10", &fractionDigits),
			CloseEvidence:     evidence("10.25", &fractionDigits),
			RawVolumeEvidence: evidence("1000", &amountFractionDigits),
			AmountCNYEvidence: evidence("10250", &amountFractionDigits),
		},
	}
}

func TestCrossSectionalResearchBatchCreatorUsesOneCalendarOneParentAndOneAuthorization(t *testing.T) {
	systemAsOf := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	firstDecisionAsOf := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	secondDecisionAsOf := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	tradingDates := []string{"2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25"}

	calendarCalls, identityCalls, barsCalls := 0, 0, 0
	calendarReader := crossSectionalBatchCalendarReaderFunc(func(_ context.Context, startDate, endDate string, asOf time.Time) (app.TradingCalendarSnapshot, error) {
		calendarCalls++
		if startDate != "2026-12-22" || endDate != "2026-12-25" || !asOf.Equal(systemAsOf) {
			t.Fatalf("unexpected frozen calendar request: start=%s end=%s asOf=%s", startDate, endDate, asOf)
		}
		return app.TradingCalendarSnapshot{
			CalendarRef: "calendar:2026-12", StartDate: startDate, EndDate: endDate,
			QualityStatus: app.QualityValid, QualityReasons: []string{},
			TradingDates: tradingDates, SystemObservedAt: &systemAsOf,
		}, nil
	})
	identityReader := crossSectionalIdentityReaderFunc(func(_ context.Context, symbol, tradeDate string, asOf time.Time) (app.HistoricalSecurityIdentitySnapshot, error) {
		identityCalls++
		availableAt := asOf.Add(-time.Minute)
		return app.HistoricalSecurityIdentitySnapshot{
			Symbol: symbol, Identifier: "CN_SECURITY_SYMBOL:" + symbol, IdentifierKind: "normalized_symbol",
			TradeDate: tradeDate, SecurityName: "浦发银行", NameEffectiveFrom: "1999-11-10",
			ListingDate: "1999-11-10", ListingStatusKnown: true, ListedByDate: true,
			DelistingStatus: "normal", TradingDayKnown: true, IsTradingDay: true,
			QualityStatus: app.QualityValid, QualityReasons: []string{},
			Source: "security_master", SourceVersion: "identity-v1",
			AvailableAt: &availableAt, SystemObservedAt: &asOf,
		}, nil
	})
	barsReader := crossSectionalBarsReaderFunc(func(_ context.Context, query app.DailyBarsQuery) (app.DailyBarsV2Snapshot, error) {
		barsCalls++
		if query.SystemObservedAtCutoff == nil {
			t.Fatal("daily-bars query must retain its PIT cutoff")
		}
		dates := make([]string, 0, 2)
		isOutcome := query.SystemObservedAtCutoff.Equal(systemAsOf)
		if isOutcome {
			dates = append(dates, query.StartDate, query.EndDate)
		} else {
			for _, date := range tradingDates {
				if date >= query.StartDate && date <= query.EndDate {
					dates = append(dates, date)
				}
			}
		}
		bars := make([]app.DailyBar, 0, len(dates))
		for _, date := range dates {
			bars = append(bars, crossSectionalBatchTestDailyBar(query.Symbol, date, query.AdjustmentBasis, query.EndDate))
		}
		calendarRef := "calendar:feature"
		if isOutcome {
			calendarRef = "calendar:outcome"
		}
		return app.DailyBarsV2Snapshot{
			Symbol: query.Symbol, Interval: "1d", AdjustmentBasis: query.AdjustmentBasis,
			QualityStatus: app.QualityValid, Warnings: []string{},
			SystemObservedAtCutoff: query.SystemObservedAtCutoff, TradingCalendarRef: &calendarRef,
			CoverageEvidence: app.DailyBarCoverageEvidence{
				CalendarQualityStatus: app.QualityValid, ExpectedTradingDays: len(bars),
				MinimumRequiredBars: len(bars), CoverageBasis: "complete_trading_calendar",
				CoverageSufficient: true, Warnings: []string{},
			},
			Bars: bars,
		}, nil
	})

	_, basePolicyStore, decisionStore := newDataAuthorizationTestOwner(t, systemAsOf)
	policyResolver := &crossSectionalBatchPolicyResolverFake{dataAuthorizationPolicyStoreFake: basePolicyStore}
	owner, err := NewDataAuthorizationOwner(policyResolver, decisionStore)
	if err != nil {
		t.Fatal(err)
	}
	owner.now = func() time.Time { return systemAsOf }
	repository := &crossSectionalBatchSnapshotRepositoryFake{decisionStore: decisionStore}
	creator, err := NewCrossSectionalResearchSnapshotCreator(identityReader, calendarReader, barsReader, repository, owner)
	if err != nil {
		t.Fatalf("NewCrossSectionalResearchSnapshotCreator() error = %v", err)
	}

	ctx := dataAuthorizationPrincipalContext(t)
	refs, err := creator.CreateBatch(ctx, CrossSectionalResearchBatchCreateRequest{
		Symbols: []string{"600000.SH"}, HistoryStartDate: "2026-12-22",
		Decisions: []CrossSectionalResearchBatchDecision{
			{DecisionDate: "2026-12-22", DecisionAsOf: firstDecisionAsOf, ForwardReturnTradingDays: 1},
			{DecisionDate: "2026-12-23", DecisionAsOf: secondDecisionAsOf, ForwardReturnTradingDays: 1},
		},
		RequiredFields: []string{"close"}, AllowedProviderCodes: []string{"baostock"},
		ResearchSystemAsOf:     systemAsOf,
		FeatureAdjustmentBasis: app.AdjustmentBackward, OutcomeAdjustmentBasis: app.AdjustmentForward,
	}, "quant_analysis")
	if err != nil {
		t.Fatalf("CreateBatch() error = %v", err)
	}
	if calendarCalls != 1 || identityCalls != 2 || barsCalls != 4 {
		t.Fatalf("batch must freeze one calendar and read each date's identity/feature/outcome once: calendar=%d identity=%d bars=%d",
			calendarCalls, identityCalls, barsCalls)
	}
	if repository.batchSaveCalls != 1 || repository.singleSaveCalls != 0 || len(decisionStore.decisions) != 1 {
		t.Fatalf("batch must persist one parent and issue one authorization: batchSaves=%d singleSaves=%d authorizations=%d",
			repository.batchSaveCalls, repository.singleSaveCalls, len(decisionStore.decisions))
	}
	if refs.SnapshotRef == "" || refs.AuthorizationRef == "" ||
		repository.batch.SnapshotRef != refs.SnapshotRef ||
		len(repository.batch.Payload.Snapshots) != 2 ||
		repository.batch.Payload.Snapshots[0].Payload.DecisionDate != "2026-12-22" ||
		repository.batch.Payload.Snapshots[1].Payload.DecisionDate != "2026-12-23" ||
		repository.batch.Payload.CallerRef != "principal:service:quant" ||
		repository.batch.Payload.PurposeCode != "quant_analysis" ||
		repository.batch.Payload.TradingCalendarRef != "calendar:2026-12" {
		t.Fatalf("unexpected parent batch snapshot or references: refs=%+v batch=%+v", refs, repository.batch)
	}

	repository.currentPolicy, err = policyResolver.ResolveCurrentDataAuthorizationPolicyByRef(ctx, authorization.CrossSectionalResearchPolicyRef)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewAuthorizedCrossSectionalResearchBatchSnapshotReader(repository)
	if err != nil {
		t.Fatal(err)
	}
	reader.now = func() time.Time { return systemAsOf }
	loaded, err := reader.Read(ctx, refs.SnapshotRef, refs.AuthorizationRef, "quant_analysis")
	if err != nil {
		t.Fatalf("authorized batch Read() error = %v", err)
	}
	if loaded.SnapshotRef != refs.SnapshotRef || len(loaded.Payload.Snapshots) != 2 {
		t.Fatalf("authorized reader returned unexpected batch: %+v", loaded)
	}
	if _, err := reader.Read(ctx, refs.SnapshotRef, refs.AuthorizationRef, "backtest"); !errors.Is(err, ErrDataAuthorizationDenied) {
		t.Fatalf("wrong purpose must be denied, got %v", err)
	}
	repository.currentPolicy.Version.PolicyRef = authorization.DailyBarsV2PolicyRef
	if _, err := reader.Read(ctx, refs.SnapshotRef, refs.AuthorizationRef, "quant_analysis"); !errors.Is(err, ErrDataAuthorizationDenied) {
		t.Fatalf("wrong current policy class must be denied, got %v", err)
	}
	repository.currentPolicy.Version.PolicyRef = authorization.CrossSectionalResearchPolicyRef
	repository.batch.Payload.CallerRef = "principal:service:other"
	if _, err := reader.Read(ctx, refs.SnapshotRef, refs.AuthorizationRef, "quant_analysis"); !errors.Is(err, ErrDataAuthorizationDenied) {
		t.Fatalf("batch payload caller mismatch must be denied, got %v", err)
	}
}
