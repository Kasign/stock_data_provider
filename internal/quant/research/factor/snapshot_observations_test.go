package factor

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/researchdata"
)

func rankICSnapshotFixture() (researchdata.ResearchDataSnapshotRequest, researchdata.ResearchDataSnapshot) {
	decisionAsOf := time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC)
	researchSystemAsOf := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	request := researchdata.ResearchDataSnapshotRequest{
		Universe: researchdata.ResearchUniverseSpec{
			Kind:    researchdata.ResearchUniverseExplicitSymbols,
			Symbols: []string{"000001.SZ", "000002.SZ", "600000.SH", "600001.SH"},
		},
		DecisionDate:             "2026-12-11",
		DecisionAsOf:             decisionAsOf,
		ResearchSystemAsOf:       researchSystemAsOf,
		HistoryStartDate:         "2026-12-04",
		ForwardReturnTradingDays: 1,
		FeatureAdjustmentBasis:   "none",
		OutcomeAdjustmentBasis:   "none",
		RequiredFields:           []string{"close"},
		AllowedProviderCodes:     []string{"baostock"},
	}
	featureDates := []string{"2026-12-04", "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11"}
	symbols := []struct {
		symbol        string
		securityID    string
		baseClose     string
		decisionClose string
		outcomeClose  string
	}{
		{"000001.SZ", "CN-SZ-000001", "100", "101", "102.01"},
		{"000002.SZ", "CN-SZ-000002", "100", "102", "104.04"},
		{"600000.SH", "CN-SH-600000", "100", "103", "106.09"},
		{"600001.SH", "CN-SH-600001", "100", "104", "108.16"},
	}
	snapshot := researchdata.ResearchDataSnapshot{
		SnapshotRef:                    "data_snapshot:rank-ic:test",
		ManifestSchemaVersion:          researchdata.ResearchDataSnapshotManifestSchemaVersion,
		PayloadSchemaVersion:           researchdata.ResearchDataSnapshotPayloadSchemaVersion,
		PayloadKind:                    researchdata.ResearchDataSnapshotPayloadKind,
		CallerRef:                      "service:quant",
		PurposeCode:                    researchdata.ResearchDataPurposeCode,
		DecisionDate:                   request.DecisionDate,
		DecisionAsOf:                   decisionAsOf.Format(time.RFC3339Nano),
		ResearchSystemAsOf:             researchSystemAsOf.Format(time.RFC3339Nano),
		HistoryStartDate:               request.HistoryStartDate,
		OutcomeEndDate:                 "2026-12-14",
		FeatureAdjustmentBasis:         request.FeatureAdjustmentBasis,
		FeatureAdjustmentReferenceDate: request.DecisionDate,
		OutcomeAdjustmentBasis:         request.OutcomeAdjustmentBasis,
		OutcomeAdjustmentReferenceDate: "2026-12-14",
		TradingCalendarRef:             "calendar:cn-a-share:test",
		FeatureTradingDates:            featureDates,
		OutcomeTradingDates:            []string{"2026-12-14"},
		UniverseKind:                   request.Universe.Kind,
		UniverseComplete:               true,
		ExpectedMemberCount:            len(symbols),
		QualityStatus:                  "valid",
	}
	for _, item := range symbols {
		baseClose := item.decisionClose
		panel := researchdata.ResearchSecurityPanel{
			OutcomeBaseClose:               &baseClose,
			OutcomeBaseBusinessAvailableAt: "2026-12-11T07:00:00Z",
			OutcomeBaseAdjustmentBasis:     "none",
			OutcomeBaseSourceRef:           "source:daily:outcome-base:" + item.symbol,
			OutcomeBaseQualityStatus:       "valid",
			OutcomeBaseEvidence:            &researchdata.ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: baseClose},
			Membership: researchdata.ResearchUniverseMembership{
				SecurityID:          item.securityID,
				Symbol:              item.symbol,
				Name:                item.symbol,
				ListedDate:          "2000-01-01",
				StatusOnDecision:    "listed",
				BusinessAvailableAt: "2000-01-01T00:00:00Z",
				SourceRef:           "source:security-master:" + item.symbol,
				QualityStatus:       "valid",
			},
			QualityStatus: "valid",
		}
		closes := []string{item.baseClose, item.baseClose, item.baseClose, item.baseClose, item.baseClose, item.decisionClose}
		for barIndex, date := range featureDates {
			value := closes[barIndex]
			panel.FeatureBars = append(panel.FeatureBars, researchdata.ResearchDailyBar{
				TradeDate:           date,
				Close:               &value,
				AdjustmentBasis:     "none",
				BusinessAvailableAt: date + "T07:00:00Z",
				SourceRef:           fmt.Sprintf("source:daily:%s:%s", item.symbol, date),
				ProviderCode:        "baostock",
				QualityStatus:       "valid",
				TradingStatus:       "traded",
				CloseEvidence: &researchdata.ResearchDecimalEvidence{
					EvidenceKind: "source_token",
					SourceToken:  value,
				},
			})
		}
		outcome := item.outcomeClose
		panel.OutcomeBars = []researchdata.ResearchDailyBar{{
			TradeDate:           "2026-12-14",
			Close:               &outcome,
			AdjustmentBasis:     "none",
			BusinessAvailableAt: "2026-12-14T07:00:00Z",
			SourceRef:           "source:daily:" + item.symbol + ":2026-12-14",
			ProviderCode:        "baostock",
			QualityStatus:       "valid",
			TradingStatus:       "traded",
			CloseEvidence: &researchdata.ResearchDecimalEvidence{
				EvidenceKind: "source_token",
				SourceToken:  outcome,
			},
		}}
		snapshot.Securities = append(snapshot.Securities, panel)
	}
	return request, snapshot
}

func TestBuildRankICInputFromPITSnapshot(t *testing.T) {
	request, snapshot := rankICSnapshotFixture()
	built, err := BuildRankICInput(snapshot, request, "momentum_5d")
	if err != nil {
		t.Fatal(err)
	}
	if built.FactorCode != "momentum_5d" || built.ForwardReturnTradingDays != 1 ||
		len(built.Request.Observations) != 4 || len(built.Exclusions) != 0 {
		t.Fatalf("unexpected input composition: %+v", built)
	}
	result, err := AnalyzeRankIC(built.Request)
	if err != nil {
		t.Fatal(err)
	}
	if result.SampleCount != 4 || result.RankIC < 1-1e-12 {
		t.Fatalf("unexpected Rank IC result: %+v", result)
	}
}

func TestBuildRankICInputPreservesMissingOutcomeSecuritiesAsExclusions(t *testing.T) {
	request, snapshot := rankICSnapshotFixture()
	snapshot.Securities[3].OutcomeBars = nil
	snapshot.Securities[3].MissingReasons = []string{"outcome_not_available"}
	built, err := BuildRankICInput(snapshot, request, "momentum_5d")
	if err != nil {
		t.Fatal(err)
	}
	if len(built.Request.Observations) != 3 || len(built.Exclusions) != 1 ||
		built.Exclusions[0].Symbol != "600001.SH" || built.Exclusions[0].ReasonCode != "forward_return_bar_missing" {
		t.Fatalf("missing outcome was not made explicit: %+v", built)
	}
	if _, err := AnalyzeRankIC(built.Request); err != nil {
		t.Fatalf("three valid observations should remain analyzable: %v", err)
	}
}

func TestBuildRankICInputRejectsPITAndWindowViolations(t *testing.T) {
	request, snapshot := rankICSnapshotFixture()
	snapshot.Securities[0].OutcomeBars[0].BusinessAvailableAt = request.DecisionAsOf.Format(time.RFC3339Nano)
	if _, err := BuildRankICInput(snapshot, request, "momentum_5d"); err == nil {
		t.Fatal("outcome bar available at DecisionAsOf was accepted")
	}

	request, snapshot = rankICSnapshotFixture()
	request.ForwardReturnTradingDays = 0
	if _, err := BuildRankICInput(snapshot, request, "momentum_5d"); err == nil {
		t.Fatal("zero forward return window was accepted")
	}

	request, snapshot = rankICSnapshotFixture()
	if _, err := BuildRankICInput(snapshot, request, "unsupported_factor"); !errors.Is(err, ErrUnsupportedResearchFactor) {
		t.Fatalf("unsupported factor error = %v", err)
	}
}

func TestBuildRankICInputKeepsFeatureAndOutcomeAdjustmentBasesSeparate(t *testing.T) {
	request, snapshot := rankICSnapshotFixture()
	request.OutcomeAdjustmentBasis = "total_return_adjusted"
	snapshot.OutcomeAdjustmentBasis = request.OutcomeAdjustmentBasis
	snapshot.OutcomeAdjustmentAlgorithmVersion = "1.0.0"
	for index := range snapshot.Securities {
		security := &snapshot.Securities[index]
		security.OutcomeBaseAdjustmentBasis = request.OutcomeAdjustmentBasis
		security.OutcomeBaseAdjustmentAlgorithmVersion = "1.0.0"
		for barIndex := range security.OutcomeBars {
			security.OutcomeBars[barIndex].AdjustmentBasis = request.OutcomeAdjustmentBasis
			security.OutcomeBars[barIndex].AdjustmentAlgorithmVersion = "1.0.0"
		}
	}
	built, err := BuildRankICInput(snapshot, request, "momentum_5d")
	if err != nil {
		t.Fatal(err)
	}
	if len(built.Request.Observations) != 4 {
		t.Fatalf("separate adjustment bases lost observations: %+v", built)
	}
}
