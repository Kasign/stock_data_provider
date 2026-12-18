package contract

import (
	"testing"
	"time"
)

func validResearchSnapshotRequest() ResearchDataSnapshotRequest {
	return ResearchDataSnapshotRequest{
		Universe: ResearchUniverseSpec{
			Kind:    ResearchUniverseExplicitSymbols,
			Symbols: []string{"600000.SH"},
		},
		DecisionDate:                "2026-12-11",
		DecisionAsOf:                time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC),
		ResearchSystemAsOf:          time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
		HistoryStartDate:            "2026-12-10",
		MaxForwardReturnTradingDays: 5,
		AdjustmentBasis:             "none",
		RequiredFields:              []string{"close"},
		AllowedProviderCodes:        []string{"baostock"},
	}
}

func TestResearchDataSnapshotRequestValidate(t *testing.T) {
	request := validResearchSnapshotRequest()
	if err := request.Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}

	tests := map[string]func(*ResearchDataSnapshotRequest){
		"decision_as_of_next_shanghai_day": func(request *ResearchDataSnapshotRequest) {
			request.DecisionAsOf = time.Date(2026, 12, 11, 16, 0, 1, 0, time.UTC)
		},
		"research_cutoff_before_decision": func(request *ResearchDataSnapshotRequest) {
			request.ResearchSystemAsOf = request.DecisionAsOf.Add(-time.Second)
		},
		"unordered_symbols": func(request *ResearchDataSnapshotRequest) {
			request.Universe.Symbols = []string{"600001.SH", "600000.SH"}
		},
		"missing_close": func(request *ResearchDataSnapshotRequest) {
			request.RequiredFields = []string{"high"}
		},
		"unsupported_adjustment": func(request *ResearchDataSnapshotRequest) {
			request.AdjustmentBasis = "mixed"
		},
		"empty_provider_allowlist": func(request *ResearchDataSnapshotRequest) {
			request.AllowedProviderCodes = nil
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			candidate := validResearchSnapshotRequest()
			mutate(&candidate)
			if err := candidate.Validate(); err == nil {
				t.Fatal("invalid request unexpectedly accepted")
			}
		})
	}
}

func TestResearchDataSnapshotValidateSeparatesFeatureAndOutcomeCutoffs(t *testing.T) {
	request := validResearchSnapshotRequest()
	closeValue := "10.25"
	evidence := &ResearchDecimalEvidence{
		EvidenceKind: "source_token",
		SourceToken:  "10.25",
	}
	snapshot := ResearchDataSnapshot{
		SnapshotRef:           "data_snapshot:research:test",
		ManifestSchemaVersion: ResearchDataSnapshotManifestSchemaVersion,
		PayloadSchemaVersion:  ResearchDataSnapshotPayloadSchemaVersion,
		PayloadKind:           ResearchDataSnapshotPayloadKind,
		CallerRef:             "service:quant",
		PurposeCode:           ResearchDataPurposeCode,
		DecisionDate:          request.DecisionDate,
		DecisionAsOf:          request.DecisionAsOf.Format(time.RFC3339Nano),
		ResearchSystemAsOf:    request.ResearchSystemAsOf.Format(time.RFC3339Nano),
		HistoryStartDate:      request.HistoryStartDate,
		OutcomeEndDate:        "2026-12-18",
		AdjustmentBasis:       request.AdjustmentBasis,
		TradingCalendarRef:    "calendar:cn-a-share:test",
		FeatureTradingDates:   []string{"2026-12-10", "2026-12-11"},
		OutcomeTradingDates:   []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"},
		UniverseKind:          request.Universe.Kind,
		UniverseComplete:      true,
		ExpectedMemberCount:   1,
		QualityStatus:         "valid",
		Securities: []ResearchSecurityPanel{{
			Membership: ResearchUniverseMembership{
				SecurityID:          "CN-SH-600000",
				Symbol:              "600000.SH",
				Name:                "浦发银行",
				ListedDate:          "1999-11-10",
				StatusOnDecision:    "listed",
				BusinessAvailableAt: "1999-11-10T00:00:00Z",
				SourceRef:           "source:security-master:1",
				QualityStatus:       "valid",
			},
			FeatureBars: []ResearchDailyBar{
				{
					TradeDate:           "2026-12-10",
					Close:               &closeValue,
					AdjustmentBasis:     "none",
					BusinessAvailableAt: "2026-12-10T07:00:00Z",
					SourceRef:           "source:daily-bar:feature-previous",
					ProviderCode:        "baostock",
					QualityStatus:       "valid",
					CloseEvidence:       evidence,
				},
				{
					TradeDate:           "2026-12-11",
					Close:               &closeValue,
					AdjustmentBasis:     "none",
					BusinessAvailableAt: "2026-12-11T07:00:00Z",
					SourceRef:           "source:daily-bar:feature",
					ProviderCode:        "baostock",
					QualityStatus:       "valid",
					CloseEvidence:       evidence,
				},
			},
			OutcomeBars: []ResearchDailyBar{{
				TradeDate:           "2026-12-14",
				Close:               &closeValue,
				AdjustmentBasis:     "none",
				BusinessAvailableAt: "2026-12-14T07:00:00Z",
				SourceRef:           "source:daily-bar:outcome",
				ProviderCode:        "baostock",
				QualityStatus:       "valid",
				CloseEvidence:       evidence,
			}},
			QualityStatus:  "valid",
			MissingReasons: []string{"outcome_window_not_yet_complete"},
		}},
	}
	if err := snapshot.Validate(request); err != nil {
		t.Fatalf("valid split-cutoff snapshot rejected: %v", err)
	}

	snapshot.Securities[0].FeatureBars[0].BusinessAvailableAt = "2026-12-12T00:00:00Z"
	if err := snapshot.Validate(request); err == nil {
		t.Fatal("feature fact published after DecisionAsOf was accepted")
	}
}
