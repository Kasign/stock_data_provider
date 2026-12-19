package application

import (
	"context"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/researchdata"
	"example.com/stock-analysis-flow/internal/quant/result"
)

type factorResearchSeriesCreatorStub struct {
	references researchdata.ResearchDataSnapshotBatchReferences
	requests   int
}

func (stub *factorResearchSeriesCreatorStub) CreateResearchDataSnapshotBatch(_ context.Context, request researchdata.ResearchDataSnapshotBatchRequest) (researchdata.ResearchDataSnapshotBatchReferences, error) {
	stub.requests++
	return stub.references, nil
}

type factorResearchSeriesReaderStub struct {
	batch   researchdata.ResearchDataSnapshotBatch
	request researchdata.ResearchDataSnapshotBatchReadRequest
	calls   int
}

func (stub *factorResearchSeriesReaderStub) ReadAuthorizedResearchDataSnapshotBatch(_ context.Context, request researchdata.ResearchDataSnapshotBatchReadRequest) (researchdata.ResearchDataSnapshotBatch, error) {
	stub.calls++
	stub.request = request
	return stub.batch, nil
}

type factorResearchSeriesRecordingRepository struct {
	inner   *result.MemoryRepository
	records []result.Record
}

func (repository *factorResearchSeriesRecordingRepository) Save(ctx context.Context, record result.Record) error {
	if err := repository.inner.Save(ctx, record); err != nil {
		return err
	}
	snapshot, err := record.ValidatedSnapshot()
	if err != nil {
		return err
	}
	repository.records = append(repository.records, snapshot)
	return nil
}

func TestCreateFactorResearchSeriesServicePersistsOneBatchResult(t *testing.T) {
	request, secondSnapshot := factorResearchFixture()
	request.HistoryStartDate = "2026-12-03"
	secondSnapshot.HistoryStartDate = request.HistoryStartDate

	firstRequest, firstSnapshot := factorResearchEarlierFixture(request, secondSnapshot)
	batchRequest := researchdata.ResearchDataSnapshotBatchRequest{Requests: []researchdata.ResearchDataSnapshotRequest{firstRequest, request}}
	batch := researchdata.ResearchDataSnapshotBatch{
		BatchSnapshotRef:      "data_snapshot_batch:factor-series:test",
		ManifestSchemaVersion: researchdata.ResearchDataSnapshotBatchManifestSchemaVersion,
		PayloadSchemaVersion:  researchdata.ResearchDataSnapshotBatchPayloadSchemaVersion,
		PayloadKind:           researchdata.ResearchDataSnapshotBatchPayloadKind,
		CallerRef:             "service:quant",
		PurposeCode:           researchdata.ResearchDataPurposeCode,
		ResearchSystemAsOf:    request.ResearchSystemAsOf.Format(time.RFC3339Nano),
		Snapshots:             []researchdata.ResearchDataSnapshot{firstSnapshot, secondSnapshot},
		QualityStatus:         "valid",
	}
	creator := &factorResearchSeriesCreatorStub{references: researchdata.ResearchDataSnapshotBatchReferences{
		BatchSnapshotRef: batch.BatchSnapshotRef, AuthorizationRef: "authorization:factor-series:test",
	}}
	reader := &factorResearchSeriesReaderStub{batch: batch}
	repository := &factorResearchSeriesRecordingRepository{inner: result.NewMemoryRepository()}
	service, err := NewCreateFactorResearchSeriesService(creator, reader, repository)
	if err != nil {
		t.Fatalf("NewCreateFactorResearchSeriesService() error = %v", err)
	}

	execution, err := service.Execute(context.Background(), CreateFactorResearchSeriesRequest{
		FactorCode: "momentum_5d", GroupCount: 3, SnapshotBatchRequest: batchRequest,
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if creator.requests != 1 || reader.calls != 1 {
		t.Fatalf("Data batch calls = create:%d read:%d, want one each", creator.requests, reader.calls)
	}
	if reader.request.BatchSnapshotRef != batch.BatchSnapshotRef ||
		reader.request.AuthorizationRef != "authorization:factor-series:test" ||
		reader.request.PurposeCode != researchdata.ResearchDataPurposeCode {
		t.Fatalf("authorized batch read request mismatch: %+v", reader.request)
	}
	if execution.Manifest.ResultType != "factor_research_series" ||
		len(execution.Manifest.InputSnapshotRefs) != 1 ||
		execution.Manifest.InputSnapshotRefs[0] != batch.BatchSnapshotRef {
		t.Fatalf("Manifest must reference only the parent batch: %+v", execution.Manifest)
	}
	if execution.Payload.DecisionCount != 2 || len(execution.Payload.Decisions) != 2 {
		t.Fatalf("unexpected decision rows: %+v", execution.Payload)
	}
	if len(repository.records) != 1 {
		t.Fatalf("persisted result count = %d, want exactly one", len(repository.records))
	}
	decoded, err := result.DecodePayload(repository.records[0].Manifest.ResultType,
		repository.records[0].Manifest.PayloadSchemaVersion, repository.records[0].Payload)
	if err != nil {
		t.Fatalf("decode persisted payload: %v", err)
	}
	if _, ok := decoded.(result.FactorResearchSeriesPayload); !ok {
		t.Fatalf("decoded payload type = %T", decoded)
	}
}

// factorResearchEarlierFixture 构造前一交易日的独立快照，保持与批次请求一致的证券池和计算口径。
func factorResearchEarlierFixture(
	baseRequest researchdata.ResearchDataSnapshotRequest,
	base researchdata.ResearchDataSnapshot,
) (researchdata.ResearchDataSnapshotRequest, researchdata.ResearchDataSnapshot) {
	request := baseRequest
	request.DecisionDate = "2026-12-10"
	request.DecisionAsOf = time.Date(2026, 12, 10, 15, 59, 59, 0, time.UTC)
	request.HistoryStartDate = "2026-12-03"

	snapshot := base
	// 深拷贝证券面板切片，避免改造前一日样本时覆盖后一日快照的底层数组。
	snapshot.Securities = append([]researchdata.ResearchSecurityPanel{}, base.Securities...)
	snapshot.SnapshotRef = "data_snapshot:factor-research:2026-12-10"
	snapshot.DecisionDate = request.DecisionDate
	snapshot.DecisionAsOf = request.DecisionAsOf.Format(time.RFC3339Nano)
	snapshot.HistoryStartDate = request.HistoryStartDate
	snapshot.OutcomeEndDate = "2026-12-11"
	snapshot.FeatureAdjustmentReferenceDate = request.DecisionDate
	snapshot.OutcomeAdjustmentReferenceDate = snapshot.OutcomeEndDate
	snapshot.FeatureTradingDates = []string{"2026-12-03", "2026-12-04", "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10"}
	snapshot.OutcomeTradingDates = []string{"2026-12-11"}

	for index := range snapshot.Securities {
		panel := &snapshot.Securities[index]
		panel.OutcomeBaseBusinessAvailableAt = "2026-12-10T07:00:00Z"
		panel.OutcomeBaseSourceRef = "source:daily:outcome-base:" + panel.Membership.Symbol + ":2026-12-10"
		panel.FeatureBars = make([]researchdata.ResearchDailyBar, 0, len(snapshot.FeatureTradingDates))
		closes := []string{"100", "100", "100", "100", "100", *panel.OutcomeBaseClose}
		for barIndex, date := range snapshot.FeatureTradingDates {
			value := closes[barIndex]
			panel.FeatureBars = append(panel.FeatureBars, researchdata.ResearchDailyBar{
				TradeDate: date, Close: &value, AdjustmentBasis: "none",
				BusinessAvailableAt: date + "T07:00:00Z",
				SourceRef:           "source:daily:" + panel.Membership.Symbol + ":" + date,
				ProviderCode:        "baostock", QualityStatus: "valid", TradingStatus: "traded",
				CloseEvidence: &researchdata.ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: value},
			})
		}
		outcome := "103"
		panel.OutcomeBars = []researchdata.ResearchDailyBar{{
			TradeDate: "2026-12-11", Close: &outcome, AdjustmentBasis: "none",
			BusinessAvailableAt: "2026-12-11T07:00:00Z",
			SourceRef:           "source:daily:" + panel.Membership.Symbol + ":2026-12-11",
			ProviderCode:        "baostock", QualityStatus: "valid", TradingStatus: "traded",
			CloseEvidence: &researchdata.ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: outcome},
		}}
	}
	return request, snapshot
}
