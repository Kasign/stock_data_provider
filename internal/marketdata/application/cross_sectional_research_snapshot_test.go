package application

import (
	"context"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
)

type crossSectionalIdentityReaderFunc func(context.Context, string, string, time.Time) (app.HistoricalSecurityIdentitySnapshot, error)

func (f crossSectionalIdentityReaderFunc) GetHistoricalSecurityIdentityAsOf(ctx context.Context, symbol, date string, asOf time.Time) (app.HistoricalSecurityIdentitySnapshot, error) {
	return f(ctx, symbol, date, asOf)
}

type crossSectionalBarsReaderFunc func(context.Context, app.DailyBarsQuery) (app.DailyBarsSnapshot, error)

func (f crossSectionalBarsReaderFunc) GetDailyBars(ctx context.Context, query app.DailyBarsQuery) (app.DailyBarsSnapshot, error) {
	return f(ctx, query)
}

func TestCrossSectionalCreatorReadsFeatureAndOutcomeAtDifferentCutoffs(t *testing.T) {
	decisionAsOf := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	systemAsOf := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	identityCalls := 0
	identityReader := crossSectionalIdentityReaderFunc(func(_ context.Context, symbol, date string, asOf time.Time) (app.HistoricalSecurityIdentitySnapshot, error) {
		identityCalls++
		if symbol != "600000" || date != "2026-12-24" || !asOf.Equal(decisionAsOf) {
			t.Fatalf("unexpected PIT identity query: %s %s %s", symbol, date, asOf)
		}
		return app.HistoricalSecurityIdentitySnapshot{
			Symbol:             symbol, Identifier: "CN_SECURITY_SYMBOL:" + symbol, IdentifierKind: "normalized_symbol",
			TradeDate:          date, SecurityName: "浦发银行", ListingDate: "1999-11-10",
			ListingStatusKnown: true, ListedByDate: true, QualityStatus: app.QualityValid,
			Source:             "security_master", SourceVersion: "v1",
		}, nil
	})
	var queries []app.DailyBarsQuery
	barsReader := crossSectionalBarsReaderFunc(func(_ context.Context, query app.DailyBarsQuery) (app.DailyBarsSnapshot, error) {
		queries = append(queries, query)
		cutoff := *query.SystemObservedAtCutoff
		if query.StartDate == "2020-01-01" {
			if !cutoff.Equal(decisionAsOf) || query.EndDate != "2026-12-24" || query.AdjustmentBasis != app.AdjustmentBackward {
				t.Fatalf("feature query did not use DecisionAsOf: %+v", query)
			}
			return app.DailyBarsSnapshot{
				Symbol:        "600000", Interval: "1d", AdjustmentBasis: app.AdjustmentBackward,
				QualityStatus: app.QualityValid, CoverageEvidence: app.DailyBarCoverageEvidence{CoverageSufficient: true}, Bars: []app.DailyBar{crossSectionalTestBar("2026-12-23", app.AdjustmentBackward)},
			}, nil
		}
		if !cutoff.Equal(systemAsOf) || query.StartDate != "2026-12-24" || query.EndDate != "2026-12-26" || query.AdjustmentBasis != app.AdjustmentForward {
			t.Fatalf("outcome query did not use ResearchSystemAsOf: %+v", query)
		}
		return app.DailyBarsSnapshot{
			Symbol:        "600000", Interval: "1d", AdjustmentBasis: app.AdjustmentForward,
			QualityStatus: app.QualityValid, CoverageEvidence: app.DailyBarCoverageEvidence{CoverageSufficient: true}, Bars: []app.DailyBar{
				crossSectionalTestBar("2026-12-24", app.AdjustmentForward),
				crossSectionalTestBar("2026-12-25", app.AdjustmentForward),
			},
		}, nil
	})
	creator := &CrossSectionalResearchSnapshotCreator{identityReader: identityReader, barsReader: barsReader}
	_, security, _, _ := creator.readCrossSectionalSecurity(context.Background(), "600000", CrossSectionalResearchCreateRequest{
		DecisionDate:           "2026-12-24", HistoryStartDate: "2020-01-01", OutcomeEndDate: "2026-12-26",
		DecisionAsOf:           decisionAsOf, ResearchSystemAsOf: systemAsOf,
		FeatureAdjustmentBasis: app.AdjustmentBackward, OutcomeAdjustmentBasis: app.AdjustmentForward,
	}, []string{"2026-12-23", "2026-12-24"}, []string{"2026-12-25"})
	if identityCalls != 1 || len(queries) != 2 {
		t.Fatalf("expected one identity read and two bar reads, got identity=%d bars=%d", identityCalls, len(queries))
	}
	if len(security.FeatureBars) != 1 || len(security.OutcomeBars) != 1 ||
		security.OutcomeBaseClose == nil || *security.OutcomeBaseClose != "10.25" || security.OutcomeBaseTradeDate != "2026-12-24" {
		t.Fatalf("unexpected feature/outcome split: %+v", security)
	}
	if security.OutcomeBaseAdjustmentMethod != "test-adjustment-method" {
		t.Fatalf("outcome base adjustment method was not preserved: %+v", security)
	}
	if security.QualityStatus != app.QualityValid || len(security.MissingReasons) != 0 {
		t.Fatalf("complete member should remain valid: %+v", security)
	}
}

func TestCrossSectionalCreatorKeepsExplicitMemberWhenHistoricalIdentityIsMissing(t *testing.T) {
	barsCalls := 0
	barsReader := crossSectionalBarsReaderFunc(func(_ context.Context, query app.DailyBarsQuery) (app.DailyBarsSnapshot, error) {
		barsCalls++
		return app.DailyBarsSnapshot{
			Symbol:        query.Symbol, Interval: "1d", AdjustmentBasis: query.AdjustmentBasis,
			QualityStatus: app.QualityUnknown,
		}, nil
	})
	creator := &CrossSectionalResearchSnapshotCreator{
		identityReader: crossSectionalIdentityReaderFunc(func(context.Context, string, string, time.Time) (app.HistoricalSecurityIdentitySnapshot, error) {
			return app.HistoricalSecurityIdentitySnapshot{}, context.DeadlineExceeded
		}),
		barsReader:     barsReader,
	}
	_, security, _, warnings := creator.readCrossSectionalSecurity(context.Background(), "000001", CrossSectionalResearchCreateRequest{
		DecisionDate:           "2026-12-24", HistoryStartDate: "2020-01-01", OutcomeEndDate: "2026-12-26",
		DecisionAsOf:           time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC),
		ResearchSystemAsOf:     time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC),
		FeatureAdjustmentBasis: app.AdjustmentNone, OutcomeAdjustmentBasis: app.AdjustmentNone,
	}, nil, nil)
	if security.Membership.Symbol != "000001" || security.Membership.SourceRef != "explicit_symbols" {
		t.Fatalf("explicit membership was lost when PIT identity was unavailable: %+v", security.Membership)
	}
	if barsCalls != 0 || len(security.FeatureBars) != 0 || len(security.OutcomeBars) != 0 {
		t.Fatalf("a member without PIT identity must be excluded from calculations: bars=%d security=%+v", barsCalls, security)
	}
	if security.QualityStatus != app.QualityDegraded || len(security.MissingReasons) == 0 || len(warnings) == 0 {
		t.Fatalf("identity and bar gaps must degrade only this member: %+v warnings=%v", security, warnings)
	}
}

func TestCanonicalCrossSectionalSymbolsSortsAndRejectsDuplicates(t *testing.T) {
	values, err := canonicalCrossSectionalSymbols([]string{"000001", "600000"})
	if err != nil || len(values) != 2 || values[0] != "000001.SZ" || values[1] != "600000.SH" {
		t.Fatalf("symbols should be normalized and sorted: %v %v", values, err)
	}
	if _, err := canonicalCrossSectionalSymbols([]string{"600000", "600000"}); err == nil {
		t.Fatal("duplicate explicit symbols must be rejected")
	}
}

func crossSectionalTestBar(date string, basis app.AdjustmentBasis) app.DailyBar {
	fractionDigits := 2
	evidence := &app.DailyBarDecimalEvidence{
		EvidenceKind: "observed_token", SourceToken: "10.25", SourceFractionDigits: &fractionDigits,
	}
	return app.DailyBar{
		Symbol:                  "600000", TradeDate: date, Period: "1d", AdjustmentBasis: basis,
		AdjustmentMethod:        "test-adjustment-method", Source: "baostock", SourceVersion: "interface-v1",
		AdjustmentReferenceDate: crossSectionalTestReferenceDate(basis),
		QualityStatus:           app.QualityValid,
		ExactValues:             &app.DailyBarExactValues{
			Open:         "10.20", High: "10.30", Low: "10.10", Close: "10.25",
			RawVolume:    "1000", AmountCNY: stringPointer("10250"),
			OpenEvidence: evidence, HighEvidence: evidence, LowEvidence: evidence, CloseEvidence: evidence,
		},
	}
}

func crossSectionalTestReferenceDate(basis app.AdjustmentBasis) string {
	if basis == app.AdjustmentBackward {
		return "2026-12-24"
	}
	if basis == app.AdjustmentForward {
		return "2026-12-26"
	}
	return ""
}

func stringPointer(value string) *string {
	return &value
}

func TestMapCrossSectionalResearchBarUsesNoneMethodForUnadjustedBars(t *testing.T) {
	bar := crossSectionalTestBar("2026-12-24", app.AdjustmentNone)
	mapped, ok := mapCrossSectionalResearchBar(bar)
	if !ok || mapped.AdjustmentMethod != "none" {
		t.Fatalf("unadjusted bars must use the explicit none method, mapped=%+v ok=%v", mapped, ok)
	}
}

func TestNormalizeCrossSectionalAdjustmentMethodsKeepsEachSecuritySeries(t *testing.T) {
	closeValue := "10.25"
	makeSecurity := func(symbol, featureMethod, outcomeMethod string) app.CrossSectionalResearchSecurity {
		return app.CrossSectionalResearchSecurity{
			Membership:                  app.CrossSectionalResearchMembership{
				SecurityID: "CN_SECURITY_SYMBOL:" + symbol, IdentifierKind: "normalized_symbol",
				Symbol:     symbol, StatusOnDecision: "listing_date_on_or_before_decision_date",
				SourceRef:  "explicit_symbols", QualityStatus: app.QualityValid,
			},
			OutcomeBaseClose:            &closeValue, OutcomeBaseTradeDate: "2026-12-24", OutcomeBaseAdjustmentBasis: app.AdjustmentForward,
			OutcomeBaseSourceRef:        "provider-a", OutcomeBaseQualityStatus: app.QualityValid,
			OutcomeBaseEvidence:         &app.CrossSectionalResearchDecimalEvidence{EvidenceKind: "observed_token", SourceToken: closeValue},
			OutcomeBaseAdjustmentMethod: outcomeMethod,
			FeatureBars:                 []app.CrossSectionalResearchBar{{
				TradeDate:       "2026-12-24", Close: &closeValue,
				AdjustmentBasis: app.AdjustmentBackward, AdjustmentMethod: featureMethod,
			}},
			OutcomeBars:                 []app.CrossSectionalResearchBar{{
				TradeDate:       "2026-12-25", Close: &closeValue,
				AdjustmentBasis: app.AdjustmentForward, AdjustmentMethod: outcomeMethod,
			}},
			QualityStatus:               app.QualityValid, MissingReasons: []string{},
		}
	}
	payload := app.CrossSectionalResearchPayload{
		FeatureAdjustmentBasis: app.AdjustmentBackward,
		OutcomeAdjustmentBasis: app.AdjustmentForward,
		FeatureTradingDates:    []string{"2026-12-24"},
		OutcomeTradingDates:    []string{"2026-12-25"},
		Securities:             []app.CrossSectionalResearchSecurity{
			makeSecurity("600000.SH", "feature-method-a", "outcome-method-a"),
			makeSecurity("600001.SH", "feature-method-b", "outcome-method-b"),
		},
	}
	normalizeCrossSectionalAdjustmentMethods(&payload)
	if payload.FeatureAdjustmentMethod != "" || payload.OutcomeAdjustmentMethod != "" {
		t.Fatalf("mixed per-security methods must not be misrepresented as one global method: feature=%q outcome=%q",
			payload.FeatureAdjustmentMethod, payload.OutcomeAdjustmentMethod)
	}
	for _, security := range payload.Securities {
		if len(security.FeatureBars) != 1 || len(security.OutcomeBars) != 1 ||
			security.OutcomeBaseClose == nil || security.QualityStatus != app.QualityValid || len(security.MissingReasons) != 0 {
			t.Fatalf("normalization must preserve each valid security series: %+v", security)
		}
	}
}

func TestNormalizeCrossSectionalAdjustmentMethodsKeepsNoneBasisWhenAllBarsAreMissing(t *testing.T) {
	payload := app.CrossSectionalResearchPayload{
		PayloadKind:                    app.CrossSectionalResearchPayloadKind,
		DecisionDate:                   "2026-12-24",
		DecisionAsOf:                   "2026-12-24T08:00:00Z",
		ResearchSystemAsOf:             "2026-12-27T08:00:00Z",
		HistoryStartDate:               "2026-12-24",
		OutcomeEndDate:                 "2026-12-25",
		FeatureAdjustmentBasis:         app.AdjustmentNone,
		FeatureAdjustmentReferenceDate: "2026-12-24",
		OutcomeAdjustmentBasis:         app.AdjustmentNone,
		OutcomeAdjustmentReferenceDate: "2026-12-25",
		TradingCalendarRef:             "calendar:test",
		FeatureTradingDates:            []string{"2026-12-24"},
		OutcomeTradingDates:            []string{"2026-12-25"},
		UniverseKind:                   "explicit_symbols",
		UniverseComplete:               true,
		ExpectedMemberCount:            1,
		QualityStatus:                  app.QualityDegraded,
		Securities:                     []app.CrossSectionalResearchSecurity{{
			Membership:     app.CrossSectionalResearchMembership{
				SecurityID: "CN_SECURITY_SYMBOL:600000.SH", IdentifierKind: "normalized_symbol",
				Symbol:     "600000.SH", StatusOnDecision: "historical_identity_unavailable",
				SourceRef:  "explicit_symbols", QualityStatus: app.QualityDegraded,
			},
			FeatureBars:    []app.CrossSectionalResearchBar{},
			OutcomeBars:    []app.CrossSectionalResearchBar{},
			QualityStatus:  app.QualityDegraded,
			MissingReasons: []string{"historical_security_identity_unavailable"},
		}},
		Warnings:                       []string{},
	}
	normalizeCrossSectionalAdjustmentMethods(&payload)
	if payload.FeatureAdjustmentMethod != "none" || payload.OutcomeAdjustmentMethod != "none" {
		t.Fatalf("unadjusted basis must keep its explicit method even without bars: feature=%q outcome=%q",
			payload.FeatureAdjustmentMethod, payload.OutcomeAdjustmentMethod)
	}
	if err := payload.Validate(); err != nil {
		t.Fatalf("a fully degraded member with missing bars should remain a valid snapshot: %v", err)
	}
}

func TestValidCrossSectionalRequestAcceptsEquivalentZeroOffsetLocation(t *testing.T) {
	request := CrossSectionalResearchCreateRequest{
		Symbols:                  []string{"600000.SH"},
		DecisionDate:             "2026-12-24",
		HistoryStartDate:         "2026-12-01",
		ForwardReturnTradingDays: 5,
		DecisionAsOf:             time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC),
		ResearchSystemAsOf:       time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC),
		FeatureAdjustmentBasis:   app.AdjustmentNone,
		OutcomeAdjustmentBasis:   app.AdjustmentNone,
		RequiredFields:           []string{"close"},
	}
	zeroOffset := time.FixedZone("UTC+0", 0)
	request.DecisionAsOf = request.DecisionAsOf.In(zeroOffset)
	request.ResearchSystemAsOf = request.ResearchSystemAsOf.In(zeroOffset)
	if !validCrossSectionalRequest(request) {
		t.Fatal("equivalent zero-offset timestamps must not depend on Go Location identity")
	}
}
