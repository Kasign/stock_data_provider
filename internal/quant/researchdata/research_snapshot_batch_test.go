package researchdata

import (
	"testing"
	"time"
)

func validResearchSnapshotBatchRequest() ResearchDataSnapshotBatchRequest {
	first := validResearchSnapshotRequest()
	first.ResearchSystemAsOf = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	second := first
	second.DecisionDate = "2026-12-14"
	second.DecisionAsOf = time.Date(2026, 12, 14, 15, 59, 59, 0, time.UTC)
	return ResearchDataSnapshotBatchRequest{Requests: []ResearchDataSnapshotRequest{first, second}}
}

func validResearchSnapshotForBatch(request ResearchDataSnapshotRequest, snapshotRef string) ResearchDataSnapshot {
	closeValue := "10.25"
	evidence := &ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: closeValue}
	featureDates := []string{request.HistoryStartDate, request.DecisionDate}
	if request.DecisionDate == "2026-12-14" {
		featureDates = []string{request.HistoryStartDate, "2026-12-11", request.DecisionDate}
	}
	outcomeDates := []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18"}
	if request.DecisionDate == "2026-12-14" {
		outcomeDates = []string{"2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-21"}
	}
	featureBars := make([]ResearchDailyBar, 0, len(featureDates))
	for _, date := range featureDates {
		featureBars = append(featureBars, ResearchDailyBar{
			TradeDate: date, Close: &closeValue, AdjustmentBasis: "none",
			SourceRef:    "source:feature:" + date,
			ProviderCode: "baostock", QualityStatus: "valid", TradingStatus: "traded", CloseEvidence: evidence,
		})
	}
	outcomeBars := make([]ResearchDailyBar, 0, len(outcomeDates))
	for _, date := range outcomeDates {
		outcomeBars = append(outcomeBars, ResearchDailyBar{
			TradeDate: date, Close: &closeValue, AdjustmentBasis: "none",
			SourceRef:    "source:outcome:" + date,
			ProviderCode: "baostock", QualityStatus: "valid", TradingStatus: "traded", CloseEvidence: evidence,
		})
	}
	outcomeEndDate := outcomeDates[len(outcomeDates)-1]
	return ResearchDataSnapshot{
		SnapshotRef:           snapshotRef,
		ManifestSchemaVersion: ResearchDataSnapshotManifestSchemaVersion,
		PayloadSchemaVersion:  ResearchDataSnapshotPayloadSchemaVersion,
		PayloadKind:           ResearchDataSnapshotPayloadKind,
		CallerRef:             "service:quant", PurposeCode: ResearchDataPurposeCode,
		DecisionDate:           request.DecisionDate,
		DecisionAsOf:           request.DecisionAsOf.Format(time.RFC3339Nano),
		ResearchSystemAsOf:     request.ResearchSystemAsOf.Format(time.RFC3339Nano),
		HistoryStartDate:       request.HistoryStartDate,
		OutcomeEndDate:         outcomeEndDate,
		FeatureAdjustmentBasis: "none", FeatureAdjustmentReferenceDate: request.DecisionDate,
		OutcomeAdjustmentBasis: "none", OutcomeAdjustmentReferenceDate: outcomeEndDate,
		TradingCalendarRef:  "calendar:cn-a-share:2026",
		FeatureTradingDates: featureDates, OutcomeTradingDates: outcomeDates,
		UniverseKind: request.Universe.Kind, UniverseComplete: true, ExpectedMemberCount: 1,
		QualityStatus: "valid",
		Securities: []ResearchSecurityPanel{{
			Membership: ResearchUniverseMembership{
				SecurityID: "CN-SH-600000", Symbol: "600000.SH", Name: "浦发银行",
				StatusOnDecision: "listed",
				SourceRef:        "source:security-master:decision-date-snapshot",
				QualityStatus:    "valid",
			},
			OutcomeBaseClose:           &closeValue,
			OutcomeBaseTradeDate:       request.DecisionDate,
			OutcomeBaseAdjustmentBasis: "none",
			OutcomeBaseSourceRef:       "source:outcome-base:" + request.DecisionDate,
			OutcomeBaseQualityStatus:   "valid",
			OutcomeBaseEvidence:        evidence,
			FeatureBars:                featureBars, OutcomeBars: outcomeBars, QualityStatus: "valid",
		}},
	}
}

func validResearchSnapshotBatch() (ResearchDataSnapshotBatchRequest, ResearchDataSnapshotBatch) {
	request := validResearchSnapshotBatchRequest()
	return request, ResearchDataSnapshotBatch{
		BatchSnapshotRef:      "data_snapshot_batch:research:test",
		ManifestSchemaVersion: ResearchDataSnapshotBatchManifestSchemaVersion,
		PayloadSchemaVersion:  ResearchDataSnapshotBatchPayloadSchemaVersion,
		PayloadKind:           ResearchDataSnapshotBatchPayloadKind,
		CallerRef:             "service:quant", PurposeCode: ResearchDataPurposeCode,
		ResearchSystemAsOf: request.Requests[0].ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		Snapshots: []ResearchDataSnapshot{
			validResearchSnapshotForBatch(request.Requests[0], "data_snapshot:research:2026-12-11"),
			validResearchSnapshotForBatch(request.Requests[1], "data_snapshot:research:2026-12-14"),
		},
		QualityStatus: "valid",
	}
}

func TestResearchDataSnapshotBatchRequestValidate(t *testing.T) {
	request := validResearchSnapshotBatchRequest()
	if err := request.Validate(); err != nil {
		t.Fatalf("valid batch request rejected: %v", err)
	}
	tests := map[string]func(*ResearchDataSnapshotBatchRequest){
		"single decision date": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests = request.Requests[:1]
		},
		"duplicate decision date": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[1].DecisionDate = request.Requests[0].DecisionDate
			request.Requests[1].DecisionAsOf = request.Requests[0].DecisionAsOf
		},
		"unordered decision dates": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[0], request.Requests[1] = request.Requests[1], request.Requests[0]
		},
		"mixed universe": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[1].Universe.Symbols = []string{"600001.SH"}
		},
		"mixed research cutoff": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[1].ResearchSystemAsOf = request.Requests[1].ResearchSystemAsOf.Add(time.Second)
		},
		"mixed forward horizon": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[1].ForwardReturnTradingDays++
		},
		"mixed adjustment basis": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[1].OutcomeAdjustmentBasis = "forward_adjusted"
		},
		"mixed history start": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[1].HistoryStartDate = "2026-12-11"
		},
		"mixed required fields": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[1].RequiredFields = []string{"close", "high"}
		},
		"mixed provider allowlist": func(request *ResearchDataSnapshotBatchRequest) {
			request.Requests[1].AllowedProviderCodes = []string{"eastmoney"}
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			candidate := validResearchSnapshotBatchRequest()
			mutate(&candidate)
			if err := candidate.Validate(); err == nil {
				t.Fatal("invalid batch request unexpectedly accepted")
			}
		})
	}
	tooLarge := validResearchSnapshotBatchRequest()
	tooLarge.Requests = make([]ResearchDataSnapshotRequest, MaxResearchDataSnapshotBatchSize+1)
	if err := tooLarge.Validate(); err == nil {
		t.Fatal("oversized batch request unexpectedly accepted")
	}
}

func TestResearchDataSnapshotBatchReferencesAndReadRequestValidate(t *testing.T) {
	references := ResearchDataSnapshotBatchReferences{
		BatchSnapshotRef: "data_snapshot_batch:research:one",
		AuthorizationRef: "authorization:research:batch",
	}
	if err := references.Validate(); err != nil {
		t.Fatalf("valid batch references rejected: %v", err)
	}
	readRequest := ResearchDataSnapshotBatchReadRequest{
		BatchSnapshotRef: references.BatchSnapshotRef,
		AuthorizationRef: references.AuthorizationRef,
		PurposeCode:      ResearchDataPurposeCode,
	}
	if err := readRequest.Validate(); err != nil {
		t.Fatalf("valid batch read request rejected: %v", err)
	}
	readRequest.PurposeCode = "risk_decision"
	if err := readRequest.Validate(); err == nil {
		t.Fatal("wrong batch read purpose accepted")
	}
}

func TestResearchDataSnapshotBatchAllowsHistoricalAdjustmentAlgorithmEvolution(t *testing.T) {
	request, batch := validResearchSnapshotBatch()
	for index := range request.Requests {
		request.Requests[index].FeatureAdjustmentBasis = "backward_adjusted"
		request.Requests[index].OutcomeAdjustmentBasis = "backward_adjusted"

		featureVersion := "feature-adjustment-v" + string(rune('1'+index))
		outcomeVersion := "outcome-adjustment-v" + string(rune('1'+index))
		snapshot := &batch.Snapshots[index]
		snapshot.FeatureAdjustmentBasis = "backward_adjusted"
		snapshot.FeatureAdjustmentAlgorithmVersion = featureVersion
		snapshot.OutcomeAdjustmentBasis = "backward_adjusted"
		snapshot.OutcomeAdjustmentAlgorithmVersion = outcomeVersion
		for barIndex := range snapshot.Securities[0].FeatureBars {
			snapshot.Securities[0].FeatureBars[barIndex].AdjustmentBasis = "backward_adjusted"
			snapshot.Securities[0].FeatureBars[barIndex].AdjustmentAlgorithmVersion = featureVersion
		}
		for barIndex := range snapshot.Securities[0].OutcomeBars {
			snapshot.Securities[0].OutcomeBars[barIndex].AdjustmentBasis = "backward_adjusted"
			snapshot.Securities[0].OutcomeBars[barIndex].AdjustmentAlgorithmVersion = outcomeVersion
		}
		snapshot.Securities[0].OutcomeBaseAdjustmentBasis = "backward_adjusted"
		snapshot.Securities[0].OutcomeBaseAdjustmentAlgorithmVersion = outcomeVersion
	}
	if err := batch.Validate(request); err != nil {
		t.Fatalf("batch with independently versioned historical child snapshots rejected: %v", err)
	}
}

func TestResearchDataSnapshotBatchValidateBindsAllDecisionDatesAndCalendar(t *testing.T) {
	request, batch := validResearchSnapshotBatch()
	if err := batch.Validate(request); err != nil {
		t.Fatalf("valid research snapshot batch rejected: %v", err)
	}
	mutations := map[string]func(*ResearchDataSnapshotBatch){
		"missing child snapshot": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots = batch.Snapshots[:1]
		},
		"duplicate child reference": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots[1].SnapshotRef = batch.Snapshots[0].SnapshotRef
		},
		"mixed trading calendar": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots[1].TradingCalendarRef = "calendar:other"
		},
		"mixed feature adjustment algorithm": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots[1].FeatureAdjustmentAlgorithmVersion = "adjustment-v2"
		},
		"mixed outcome adjustment algorithm": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots[1].OutcomeAdjustmentAlgorithmVersion = "adjustment-v2"
		},
		"mixed caller": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots[1].CallerRef = "service:other"
		},
		"padded batch caller": func(batch *ResearchDataSnapshotBatch) {
			batch.CallerRef = " service:quant "
		},
		"padded child reference": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots[0].SnapshotRef += " "
		},
		"batch reference reused by child": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots[0].SnapshotRef = batch.BatchSnapshotRef
		},
		"reordered children": func(batch *ResearchDataSnapshotBatch) {
			batch.Snapshots[0], batch.Snapshots[1] = batch.Snapshots[1], batch.Snapshots[0]
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			candidateRequest, candidate := validResearchSnapshotBatch()
			mutate(&candidate)
			if err := candidate.Validate(candidateRequest); err == nil {
				t.Fatal("invalid batch snapshot unexpectedly accepted")
			}
		})
	}
}
