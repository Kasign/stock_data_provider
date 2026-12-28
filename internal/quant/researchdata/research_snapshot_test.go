package researchdata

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
		DecisionDate:             "2026-12-11",
		DecisionAsOf:             time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC),
		ResearchSystemAsOf:       time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
		HistoryStartDate:         "2026-12-10",
		ForwardReturnTradingDays: 5,
		FeatureAdjustmentBasis:   "none",
		OutcomeAdjustmentBasis:   "none",
		RequiredFields:           []string{"close"},
		AllowedProviderCodes:     []string{"baostock"},
	}
}

func TestResearchDataSnapshotRequestValidate(t *testing.T) {
	request := validResearchSnapshotRequest()
	if err := request.Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	// 空名单表示来源选择交给 Data；不是缺少来源证据。
	request.AllowedProviderCodes = nil
	if err := request.Validate(); err != nil {
		t.Fatalf("request without provider restriction rejected: %v", err)
	}
	request = validResearchSnapshotRequest()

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
			request.FeatureAdjustmentBasis = "mixed"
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
	request.ResearchSystemAsOf = time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	zeroOffset := time.FixedZone("UTC+0", 0)
	request.DecisionAsOf = request.DecisionAsOf.In(zeroOffset)
	request.ResearchSystemAsOf = request.ResearchSystemAsOf.In(zeroOffset)
	closeValue := "10.25"
	outcomeBaseClose := "10.25"
	evidence := &ResearchDecimalEvidence{
		EvidenceKind: "source_token",
		SourceToken:  "10.25",
	}
	snapshot := ResearchDataSnapshot{
		SnapshotRef:                    "data_snapshot:research:test",
		ManifestSchemaVersion:          ResearchDataSnapshotManifestSchemaVersion,
		PayloadSchemaVersion:           ResearchDataSnapshotPayloadSchemaVersion,
		PayloadKind:                    ResearchDataSnapshotPayloadKind,
		CallerRef:                      "service:quant",
		PurposeCode:                    ResearchDataPurposeCode,
		DecisionDate:                   request.DecisionDate,
		DecisionAsOf:                   request.DecisionAsOf.UTC().Format(time.RFC3339Nano),
		ResearchSystemAsOf:             request.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		HistoryStartDate:               request.HistoryStartDate,
		OutcomeEndDate:                 "2026-12-18",
		FeatureAdjustmentBasis:         request.FeatureAdjustmentBasis,
		FeatureAdjustmentReferenceDate: request.DecisionDate,
		OutcomeAdjustmentBasis:         request.OutcomeAdjustmentBasis,
		OutcomeAdjustmentReferenceDate: "2026-12-18",
		TradingCalendarRef:             "calendar:cn-a-share:test",
		FeatureTradingDates:            []string{"2026-12-10", "2026-12-11"},
		OutcomeTradingDates:            []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"},
		UniverseKind:                   request.Universe.Kind,
		UniverseComplete:               true,
		ExpectedMemberCount:            1,
		QualityStatus:                  "valid",
		Securities: []ResearchSecurityPanel{{
			OutcomeBaseClose:           &outcomeBaseClose,
			OutcomeBaseTradeDate:       request.DecisionDate,
			OutcomeBaseAdjustmentBasis: "none",
			OutcomeBaseSourceRef:       "source:daily-bar:outcome-base",
			OutcomeBaseQualityStatus:   "valid",
			OutcomeBaseEvidence:        evidence,
			Membership: ResearchUniverseMembership{
				SecurityID:       "CN-SH-600000",
				Symbol:           "600000.SH",
				Name:             "浦发银行",
				StatusOnDecision: "listed",
				SourceRef:        "source:security-master:decision-date-snapshot",
				QualityStatus:    "valid",
			},
			FeatureBars: []ResearchDailyBar{
				{
					TradeDate:       "2026-12-10",
					Close:           &closeValue,
					AdjustmentBasis: "none",
					SourceRef:       "source:daily-bar:feature-previous",
					ProviderCode:    "baostock",
					QualityStatus:   "valid",
					TradingStatus:   "traded",
					CloseEvidence:   evidence,
				},
				{
					TradeDate:       "2026-12-11",
					Close:           &closeValue,
					AdjustmentBasis: "none",
					SourceRef:       "source:daily-bar:feature",
					ProviderCode:    "baostock",
					QualityStatus:   "valid",
					TradingStatus:   "traded",
					CloseEvidence:   evidence,
				},
			},
			OutcomeBars: []ResearchDailyBar{{
				TradeDate:       "2026-12-14",
				Close:           &closeValue,
				AdjustmentBasis: "none",
				SourceRef:       "source:daily-bar:outcome",
				ProviderCode:    "baostock",
				QualityStatus:   "valid",
				TradingStatus:   "traded",
				CloseEvidence:   evidence,
			}},
			QualityStatus:  "valid",
			MissingReasons: []string{"outcome_window_not_yet_complete"},
		}},
	}
	if err := snapshot.Validate(request); err != nil {
		t.Fatalf("valid split-cutoff snapshot rejected: %v", err)
	}
	// 不限制 Provider 时，仍要求每条日线携带真实来源与精确值证据。
	unrestrictedRequest := request
	unrestrictedRequest.AllowedProviderCodes = nil
	if err := snapshot.Validate(unrestrictedRequest); err != nil {
		t.Fatalf("snapshot with Data-selected providers rejected: %v", err)
	}

	indexRequest := request
	indexRequest.Universe = ResearchUniverseSpec{Kind: ResearchUniverseIndexConstituent, IndexCode: "000300.SH"}
	indexSnapshot := snapshot
	indexSnapshot.UniverseKind = ResearchUniverseIndexConstituent
	indexSnapshot.UniverseIndexCode = "000905.SH"
	if err := indexSnapshot.Validate(indexRequest); err == nil {
		t.Fatal("snapshot for a different index was accepted")
	}

	// Provider 不提供日线发布时间也不影响 PIT 判断；只要交易日落在决策窗口内即可。
	if err := snapshot.Validate(request); err != nil {
		t.Fatalf("daily bars without provider available_at must be accepted: %v", err)
	}

	// 未来收益窗口不能晚于本次研究系统截止日期。
	originalResearchSystemAsOf := snapshot.ResearchSystemAsOf
	lateRequest := request
	lateRequest.ResearchSystemAsOf = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	snapshot.ResearchSystemAsOf = lateRequest.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano)
	if err := snapshot.Validate(lateRequest); err == nil {
		t.Fatal("outcome window later than the research system date was accepted")
	}
	snapshot.ResearchSystemAsOf = originalResearchSystemAsOf
}

func TestResearchDataSnapshotReferencesAndReadRequestValidate(t *testing.T) {
	references := ResearchDataSnapshotReferences{SnapshotRef: "data_snapshot:research:one", AuthorizationRef: "authorization:research:one"}
	if err := references.Validate(); err != nil {
		t.Fatalf("valid snapshot references rejected: %v", err)
	}
	references.AuthorizationRef = " "
	if err := references.Validate(); err == nil {
		t.Fatal("blank authorization reference accepted")
	}
	readRequest := ResearchDataSnapshotReadRequest{SnapshotRef: "data_snapshot:research:one", AuthorizationRef: "authorization:research:one", PurposeCode: ResearchDataPurposeCode}
	if err := readRequest.Validate(); err != nil {
		t.Fatalf("valid read request rejected: %v", err)
	}
	readRequest.PurposeCode = "risk_decision"
	if err := readRequest.Validate(); err == nil {
		t.Fatal("wrong read purpose accepted")
	}
}

func TestResearchDataSnapshotAcceptsEquivalentUTCStrings(t *testing.T) {
	want := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	for _, value := range []string{"2026-12-11T08:00:00Z", "2026-12-11T08:00:00+00:00"} {
		if !validResearchUTC(value) || !sameResearchUTC(value, want) {
			t.Errorf("equivalent UTC string %q was rejected", value)
		}
	}
}

func TestResearchDataSnapshotRequestAcceptsZeroOffsetLocation(t *testing.T) {
	request := validResearchSnapshotRequest()
	zeroOffset := time.FixedZone("UTC+0", 0)
	request.DecisionAsOf = request.DecisionAsOf.In(zeroOffset)
	request.ResearchSystemAsOf = request.ResearchSystemAsOf.In(zeroOffset)
	if err := request.Validate(); err != nil {
		t.Fatalf("equal UTC instants must not depend on Go Location identity: %v", err)
	}
}

func TestResearchDataSnapshotRejectsMixedAdjustmentAlgorithmsWithinSecuritySeries(t *testing.T) {
	request := validResearchSnapshotRequest()
	request.FeatureAdjustmentBasis = "backward_adjusted"
	request.OutcomeAdjustmentBasis = "forward_adjusted"
	request.ResearchSystemAsOf = time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	closeValue := "10.25"
	evidence := &ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: closeValue}
	baseClose := "10.20"
	snapshot := ResearchDataSnapshot{
		SnapshotRef:           "data_snapshot:research:mixed-algorithms",
		ManifestSchemaVersion: ResearchDataSnapshotManifestSchemaVersion,
		PayloadSchemaVersion:  ResearchDataSnapshotPayloadSchemaVersion,
		PayloadKind:           ResearchDataSnapshotPayloadKind,
		CallerRef:             "service:quant", PurposeCode: ResearchDataPurposeCode,
		DecisionDate:                   request.DecisionDate,
		DecisionAsOf:                   request.DecisionAsOf.UTC().Format(time.RFC3339Nano),
		ResearchSystemAsOf:             request.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		HistoryStartDate:               request.HistoryStartDate,
		OutcomeEndDate:                 "2026-12-18",
		FeatureAdjustmentBasis:         request.FeatureAdjustmentBasis,
		FeatureAdjustmentReferenceDate: request.DecisionDate,
		OutcomeAdjustmentBasis:         request.OutcomeAdjustmentBasis,
		OutcomeAdjustmentReferenceDate: "2026-12-18",
		TradingCalendarRef:             "calendar:test",
		FeatureTradingDates:            []string{"2026-12-10", "2026-12-11"},
		OutcomeTradingDates:            []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"},
		UniverseKind:                   request.Universe.Kind,
		UniverseComplete:               true,
		ExpectedMemberCount:            1,
		QualityStatus:                  "valid",
		Securities: []ResearchSecurityPanel{{
			Membership: ResearchUniverseMembership{
				SecurityID: "security:600000.SH", Symbol: "600000.SH", StatusOnDecision: "listed",
				SourceRef: "identity:test", QualityStatus: "valid",
			},
			OutcomeBaseClose: &baseClose, OutcomeBaseTradeDate: request.DecisionDate, OutcomeBaseAdjustmentBasis: "forward_adjusted",
			OutcomeBaseSourceRef: "outcome-base:test", OutcomeBaseQualityStatus: "valid",
			OutcomeBaseEvidence: evidence, OutcomeBaseAdjustmentAlgorithmVersion: "out-v1",
			FeatureBars: []ResearchDailyBar{
				{TradeDate: "2026-12-10", Close: &closeValue, AdjustmentBasis: "backward_adjusted", AdjustmentAlgorithmVersion: "feature-v1", SourceRef: "feature-1", ProviderCode: "baostock", QualityStatus: "valid", TradingStatus: "traded", CloseEvidence: evidence},
				{TradeDate: "2026-12-11", Close: &closeValue, AdjustmentBasis: "backward_adjusted", AdjustmentAlgorithmVersion: "feature-v2", SourceRef: "feature-2", ProviderCode: "baostock", QualityStatus: "valid", TradingStatus: "traded", CloseEvidence: evidence},
			},
			OutcomeBars: []ResearchDailyBar{{
				TradeDate: "2026-12-14", Close: &closeValue, AdjustmentBasis: "forward_adjusted",
				AdjustmentAlgorithmVersion: "out-v1", SourceRef: "outcome", ProviderCode: "baostock",
				QualityStatus: "valid", TradingStatus: "traded", CloseEvidence: evidence,
			}},
			QualityStatus: "valid", MissingReasons: []string{"outcome_window_not_yet_complete"},
		}},
	}
	if err := snapshot.Validate(request); err == nil {
		t.Fatal("one security feature series with mixed adjustment algorithms was accepted")
	}
}

func TestResearchDataSnapshotRejectsOutcomeBaseCloseFromWrongTradeDate(t *testing.T) {
	request := validResearchSnapshotRequest()
	request.ResearchSystemAsOf = time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	closeValue := "10.25"
	evidence := &ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: closeValue}
	baseClose := "10.25"
	snapshot := ResearchDataSnapshot{
		SnapshotRef:           "data_snapshot:research:wrong-base-date",
		ManifestSchemaVersion: ResearchDataSnapshotManifestSchemaVersion,
		PayloadSchemaVersion:  ResearchDataSnapshotPayloadSchemaVersion,
		PayloadKind:           ResearchDataSnapshotPayloadKind,
		CallerRef:             "service:quant", PurposeCode: ResearchDataPurposeCode,
		DecisionDate: request.DecisionDate, DecisionAsOf: request.DecisionAsOf.UTC().Format(time.RFC3339Nano),
		ResearchSystemAsOf: request.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		HistoryStartDate:   request.HistoryStartDate, OutcomeEndDate: "2026-12-18",
		FeatureAdjustmentBasis: "none", FeatureAdjustmentReferenceDate: request.DecisionDate,
		OutcomeAdjustmentBasis: "none", OutcomeAdjustmentReferenceDate: "2026-12-18",
		TradingCalendarRef:  "calendar:test",
		FeatureTradingDates: []string{"2026-12-10", "2026-12-11"},
		OutcomeTradingDates: []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"},
		UniverseKind:        request.Universe.Kind, UniverseComplete: true, ExpectedMemberCount: 1,
		QualityStatus: "valid",
		Securities: []ResearchSecurityPanel{{
			Membership: ResearchUniverseMembership{
				SecurityID: "security:600000.SH", Symbol: "600000.SH", StatusOnDecision: "listed",
				SourceRef: "identity:test", QualityStatus: "valid",
			},
			OutcomeBaseClose: &baseClose, OutcomeBaseTradeDate: "2026-12-10",
			OutcomeBaseAdjustmentBasis: "none", OutcomeBaseSourceRef: "outcome-base:test",
			OutcomeBaseQualityStatus: "valid", OutcomeBaseEvidence: evidence,
			QualityStatus: "valid", MissingReasons: []string{"outcome_window_not_yet_complete"},
		}},
	}
	if err := snapshot.Validate(request); err == nil {
		t.Fatal("OutcomeBaseClose from a date other than DecisionDate was accepted")
	}
}
