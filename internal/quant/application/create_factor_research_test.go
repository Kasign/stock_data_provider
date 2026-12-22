package application

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/researchdata"
	"example.com/stock-analysis-flow/internal/quant/result"
)

type factorResearchRecordingRepository struct {
	inner   *result.MemoryRepository
	records []result.Record
}

func (repository *factorResearchRecordingRepository) Save(ctx context.Context, record result.Record) error {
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

type factorResearchSnapshotCreatorStub struct {
	references researchdata.ResearchDataSnapshotReferences
	requests   int
	err        error
}

func (stub *factorResearchSnapshotCreatorStub) CreateResearchDataSnapshot(_ context.Context, request researchdata.ResearchDataSnapshotRequest) (researchdata.ResearchDataSnapshotReferences, error) {
	stub.requests++
	if stub.err != nil {
		return researchdata.ResearchDataSnapshotReferences{}, stub.err
	}
	return stub.references, nil
}

type factorResearchSnapshotReaderStub struct {
	snapshot researchdata.ResearchDataSnapshot
	request  researchdata.ResearchDataSnapshotReadRequest
	calls    int
	err      error
}

func (stub *factorResearchSnapshotReaderStub) ReadAuthorizedResearchDataSnapshot(_ context.Context, request researchdata.ResearchDataSnapshotReadRequest) (researchdata.ResearchDataSnapshot, error) {
	stub.calls++
	stub.request = request
	if stub.err != nil {
		return researchdata.ResearchDataSnapshot{}, stub.err
	}
	return stub.snapshot, nil
}

func factorResearchFixture() (researchdata.ResearchDataSnapshotRequest, researchdata.ResearchDataSnapshot) {
	decisionAsOf := time.Date(2026, 12, 11, 15, 59, 59, 0, time.UTC)
	researchAsOf := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	request := researchdata.ResearchDataSnapshotRequest{
		Universe: researchdata.ResearchUniverseSpec{
			Kind:    researchdata.ResearchUniverseExplicitSymbols,
			Symbols: []string{"000001.SZ", "000002.SZ", "600000.SH"},
		},
		DecisionDate:             "2026-12-11",
		DecisionAsOf:             decisionAsOf,
		ResearchSystemAsOf:       researchAsOf,
		HistoryStartDate:         "2026-12-04",
		ForwardReturnTradingDays: 1,
		FeatureAdjustmentBasis:   "none",
		OutcomeAdjustmentBasis:   "none",
		RequiredFields:           []string{"close"},
		AllowedProviderCodes:     []string{"baostock"},
	}
	featureDates := []string{"2026-12-04", "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11"}
	members := []struct {
		symbol        string
		securityID    string
		decisionClose string
		outcomeClose  string
	}{
		{"000001.SZ", "CN-SZ-000001", "101", "102.01"},
		{"000002.SZ", "CN-SZ-000002", "102", "104.04"},
		{"600000.SH", "CN-SH-600000", "103", "106.09"},
	}
	snapshot := researchdata.ResearchDataSnapshot{
		SnapshotRef:                    "data_snapshot:factor-research:test",
		ManifestSchemaVersion:          researchdata.ResearchDataSnapshotManifestSchemaVersion,
		PayloadSchemaVersion:           researchdata.ResearchDataSnapshotPayloadSchemaVersion,
		PayloadKind:                    researchdata.ResearchDataSnapshotPayloadKind,
		CallerRef:                      "service:quant",
		PurposeCode:                    researchdata.ResearchDataPurposeCode,
		DecisionDate:                   request.DecisionDate,
		DecisionAsOf:                   decisionAsOf.Format(time.RFC3339Nano),
		ResearchSystemAsOf:             researchAsOf.Format(time.RFC3339Nano),
		HistoryStartDate:               request.HistoryStartDate,
		OutcomeEndDate:                 "2026-12-14",
		FeatureAdjustmentBasis:         "none",
		FeatureAdjustmentReferenceDate: request.DecisionDate,
		OutcomeAdjustmentBasis:         "none",
		OutcomeAdjustmentReferenceDate: "2026-12-14",
		TradingCalendarRef:             "calendar:cn-a-share:test",
		FeatureTradingDates:            featureDates,
		OutcomeTradingDates:            []string{"2026-12-14"},
		UniverseKind:                   request.Universe.Kind,
		UniverseComplete:               true,
		ExpectedMemberCount:            len(members),
		QualityStatus:                  "valid",
	}
	for _, member := range members {
		baseClose := member.decisionClose
		panel := researchdata.ResearchSecurityPanel{
			OutcomeBaseClose:               &baseClose,
			OutcomeBaseBusinessAvailableAt: "2026-12-11T07:00:00Z",
			OutcomeBaseAdjustmentBasis:     "none",
			OutcomeBaseSourceRef:           "source:daily:outcome-base:" + member.symbol,
			OutcomeBaseQualityStatus:       "valid",
			OutcomeBaseEvidence:            &researchdata.ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: baseClose},
			Membership: researchdata.ResearchUniverseMembership{
				SecurityID:          member.securityID,
				Symbol:              member.symbol,
				Name:                member.symbol,
				ListedDate:          "2000-01-01",
				StatusOnDecision:    "listed",
				BusinessAvailableAt: "2000-01-01T00:00:00Z",
				SourceRef:           "source:security-master:" + member.symbol,
				QualityStatus:       "valid",
			},
			QualityStatus: "valid",
		}
		closes := []string{"100", "100", "100", "100", "100", member.decisionClose}
		for index, date := range featureDates {
			value := closes[index]
			panel.FeatureBars = append(panel.FeatureBars, researchdata.ResearchDailyBar{
				TradeDate:           date,
				Close:               &value,
				AdjustmentBasis:     "none",
				BusinessAvailableAt: date + "T07:00:00Z",
				SourceRef:           fmt.Sprintf("source:daily:%s:%s", member.symbol, date),
				ProviderCode:        "baostock",
				QualityStatus:       "valid",
				TradingStatus:       "traded",
				CloseEvidence:       &researchdata.ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: value},
			})
		}
		outcome := member.outcomeClose
		panel.OutcomeBars = []researchdata.ResearchDailyBar{{
			TradeDate:           "2026-12-14",
			Close:               &outcome,
			AdjustmentBasis:     "none",
			BusinessAvailableAt: "2026-12-14T07:00:00Z",
			SourceRef:           "source:daily:" + member.symbol + ":2026-12-14",
			ProviderCode:        "baostock",
			QualityStatus:       "valid",
			TradingStatus:       "traded",
			CloseEvidence:       &researchdata.ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: outcome},
		}}
		snapshot.Securities = append(snapshot.Securities, panel)
	}
	return request, snapshot
}

func newFactorResearchServiceForTest(t *testing.T, snapshot researchdata.ResearchDataSnapshot, creatorErr, readerErr error) (*CreateFactorResearchService, *factorResearchSnapshotCreatorStub, *factorResearchSnapshotReaderStub, *factorResearchRecordingRepository) {
	t.Helper()
	creator := &factorResearchSnapshotCreatorStub{
		references: researchdata.ResearchDataSnapshotReferences{
			SnapshotRef:      snapshot.SnapshotRef,
			AuthorizationRef: "authorization:factor-research:test",
		},
		err: creatorErr,
	}
	reader := &factorResearchSnapshotReaderStub{snapshot: snapshot, err: readerErr}
	repository := &factorResearchRecordingRepository{inner: result.NewMemoryRepository()}
	service, err := NewCreateFactorResearchService(creator, reader, repository)
	if err != nil {
		t.Fatalf("NewCreateFactorResearchService() error = %v", err)
	}
	return service, creator, reader, repository
}

func TestCreateFactorResearchServicePersistsRankICResult(t *testing.T) {
	request, snapshot := factorResearchFixture()
	service, creator, reader, repository := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	execution, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode:      "momentum_5d",
		GroupCount:      3,
		SnapshotRequest: request,
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if creator.requests != 1 || reader.calls != 1 {
		t.Fatalf("Data calls = create:%d read:%d, want one each", creator.requests, reader.calls)
	}
	if reader.request.SnapshotRef != snapshot.SnapshotRef ||
		reader.request.AuthorizationRef != "authorization:factor-research:test" ||
		reader.request.PurposeCode != researchdata.ResearchDataPurposeCode {
		t.Fatalf("authorized read request mismatch: %+v", reader.request)
	}
	if execution.Manifest.ResultType != "factor_research" || execution.Manifest.ResultStatus != "completed" ||
		execution.Manifest.Scope != "market" || execution.Manifest.TradeDate != request.DecisionDate ||
		execution.Manifest.Period != "1d" || len(execution.Manifest.InputSnapshotRefs) != 1 {
		t.Fatalf("unexpected result manifest: %+v", execution.Manifest)
	}
	if execution.Payload.SampleCount != 3 || execution.Payload.RankIC == nil || *execution.Payload.RankIC < 1-1e-12 {
		t.Fatalf("unexpected Rank IC payload: %+v", execution.Payload)
	}
	if execution.Payload.SnapshotRef != snapshot.SnapshotRef || execution.Payload.FactorCode != "momentum_5d" {
		t.Fatalf("payload lost research identity: %+v", execution.Payload)
	}
	if len(repository.records) != 1 {
		t.Fatalf("persisted record count = %d, want 1", len(repository.records))
	}
	stored := repository.records[0]
	decoded, err := result.DecodePayload(stored.Manifest.ResultType, stored.Manifest.PayloadSchemaVersion, stored.Payload)
	if err != nil {
		t.Fatalf("decode persisted payload: %v", err)
	}
	if _, ok := decoded.(result.FactorResearchPayload); !ok {
		t.Fatalf("decoded payload type = %T", decoded)
	}
}

func TestCreateFactorResearchServicePersistsInsufficientSampleWithoutRankIC(t *testing.T) {
	request, snapshot := factorResearchFixture()
	snapshot.Securities = snapshot.Securities[:2]
	snapshot.ExpectedMemberCount = 2
	request.Universe.Symbols = request.Universe.Symbols[:2]
	service, _, _, repository := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	execution, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode:      "momentum_5d",
		GroupCount:      3,
		SnapshotRequest: request,
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if execution.Manifest.ResultStatus != "insufficient_sample" ||
		execution.Payload.SampleCount != 2 || execution.Payload.RankIC != nil {
		t.Fatalf("insufficient sample must be explicit and have null RankIC: manifest=%+v payload=%+v", execution.Manifest, execution.Payload)
	}
	if len(repository.records) != 1 {
		t.Fatalf("insufficient sample result count = %d, want 1", len(repository.records))
	}
}

func TestCreateFactorResearchServiceMarksIncompleteGroupResultAsInsufficientData(t *testing.T) {
	request, snapshot := factorResearchFixture()
	service, _, _, repository := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	execution, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode: "momentum_5d", GroupCount: 4, SnapshotRequest: request,
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if execution.Payload.RankICStatus != "completed" || execution.Payload.GroupReturnStatus != "insufficient_sample" ||
		execution.Manifest.ResultStatus != "insufficient_data" {
		t.Fatalf("incomplete group result must lower the overall result status: manifest=%+v payload=%+v", execution.Manifest, execution.Payload)
	}
	if len(repository.records) != 1 {
		t.Fatalf("incomplete but valid research should be persisted; records=%d", len(repository.records))
	}
}

func TestCreateFactorResearchServicePersistsUndefinedRankIC(t *testing.T) {
	request, snapshot := factorResearchFixture()
	// 将每只证券的特征窗口末值设为相同值，构造有效但 Rank IC 不可定义的横截面。
	for index := range snapshot.Securities {
		value := "100"
		bar := &snapshot.Securities[index].FeatureBars[len(snapshot.Securities[index].FeatureBars)-1]
		bar.Close = &value
		bar.CloseEvidence = &researchdata.ResearchDecimalEvidence{EvidenceKind: "source_token", SourceToken: value}
	}
	service, _, _, repository := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	execution, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode: "momentum_5d", GroupCount: 3, SnapshotRequest: request,
	})
	if err != nil {
		t.Fatalf("Execute() should persist a mathematically undefined Rank IC: %v", err)
	}
	if execution.Manifest.ResultStatus != "insufficient_data" ||
		execution.Payload.RankICStatus != "undefined" || execution.Payload.RankIC != nil {
		t.Fatalf("unexpected undefined Rank IC result: manifest=%+v payload=%+v", execution.Manifest, execution.Payload)
	}
	if execution.Payload.SampleCount != 3 || execution.Payload.GroupReturnStatus != "completed" || len(repository.records) != 1 {
		t.Fatalf("undefined Rank IC must retain valid sample and group results: payload=%+v records=%d", execution.Payload, len(repository.records))
	}
}

func TestCreateFactorResearchServiceDoesNotPersistOnDataFailure(t *testing.T) {
	request, snapshot := factorResearchFixture()
	readerErr := errors.New("authorization revoked")
	service, creator, reader, repository := newFactorResearchServiceForTest(t, snapshot, nil, readerErr)
	if _, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode:      "momentum_5d",
		GroupCount:      3,
		SnapshotRequest: request,
	}); !errors.Is(err, readerErr) {
		t.Fatalf("Execute() error = %v, want reader error", err)
	}
	if creator.requests != 1 || reader.calls != 1 {
		t.Fatalf("Data calls = create:%d read:%d", creator.requests, reader.calls)
	}
	if len(repository.records) != 0 {
		t.Fatalf("Data read failure must not persist a result; records=%d", len(repository.records))
	}
}

func TestCreateFactorResearchServiceRejectsMismatchedSnapshotRef(t *testing.T) {
	request, snapshot := factorResearchFixture()
	service, _, reader, _ := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	reader.snapshot.SnapshotRef = "data_snapshot:other"
	if _, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode:      "momentum_5d",
		GroupCount:      3,
		SnapshotRequest: request,
	}); !errors.Is(err, ErrInvalidFactorResearchSnapshot) {
		t.Fatalf("Execute() error = %v, want ErrInvalidFactorResearchSnapshot", err)
	}
}

func TestCreateFactorResearchServiceRejectsInvalidRequestBeforeDataAccess(t *testing.T) {
	request, snapshot := factorResearchFixture()
	service, creator, reader, _ := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	request.ForwardReturnTradingDays = 0
	if _, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode:      "momentum_5d",
		GroupCount:      3,
		SnapshotRequest: request,
	}); !errors.Is(err, ErrInvalidCreateFactorResearchRequest) {
		t.Fatalf("Execute() error = %v, want ErrInvalidCreateFactorResearchRequest", err)
	}
	if creator.requests != 0 || reader.calls != 0 {
		t.Fatalf("invalid request must not call Data; create:%d read:%d", creator.requests, reader.calls)
	}
}

func TestCreateFactorResearchServiceRejectsCanceledContextBeforeDataAccess(t *testing.T) {
	request, snapshot := factorResearchFixture()
	service, creator, reader, _ := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.Execute(ctx, CreateFactorResearchRequest{
		FactorCode:      "momentum_5d",
		GroupCount:      3,
		SnapshotRequest: request,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error = %v, want context.Canceled", err)
	}
	if creator.requests != 0 || reader.calls != 0 {
		t.Fatalf("cancelled request must not call Data; create:%d read:%d", creator.requests, reader.calls)
	}
}

func TestCreateFactorResearchServiceRejectsNilDependencies(t *testing.T) {
	_, snapshot := factorResearchFixture()
	creator := &factorResearchSnapshotCreatorStub{references: researchdata.ResearchDataSnapshotReferences{SnapshotRef: snapshot.SnapshotRef, AuthorizationRef: "authorization:test"}}
	reader := &factorResearchSnapshotReaderStub{snapshot: snapshot}
	repository := result.NewMemoryRepository()
	if _, err := NewCreateFactorResearchService(nil, reader, repository); !errors.Is(err, ErrInvalidCreateFactorResearchRequest) {
		t.Fatalf("nil creator error = %v", err)
	}
	if _, err := NewCreateFactorResearchService(creator, nil, repository); !errors.Is(err, ErrInvalidCreateFactorResearchRequest) {
		t.Fatalf("nil reader error = %v", err)
	}
	if _, err := NewCreateFactorResearchService(creator, reader, nil); !errors.Is(err, ErrInvalidCreateFactorResearchRequest) {
		t.Fatalf("nil repository error = %v", err)
	}
}

func TestCreateFactorResearchServiceRejectsUnsupportedFactorBeforeDataAccess(t *testing.T) {
	request, snapshot := factorResearchFixture()
	service, creator, reader, repository := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	if _, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode:      "unsupported_factor",
		GroupCount:      3,
		SnapshotRequest: request,
	}); !errors.Is(err, ErrInvalidCreateFactorResearchRequest) {
		t.Fatalf("Execute() error = %v, want ErrInvalidCreateFactorResearchRequest", err)
	}
	if creator.requests != 0 || reader.calls != 0 || len(repository.records) != 0 {
		t.Fatalf("unsupported factor must not touch Data or Repository; create:%d read:%d records:%d",
			creator.requests, reader.calls, len(repository.records))
	}
}

func TestCreateFactorResearchServiceDoesNotReadWhenSnapshotCreationFails(t *testing.T) {
	request, snapshot := factorResearchFixture()
	creatorErr := errors.New("snapshot creation unavailable")
	service, creator, reader, repository := newFactorResearchServiceForTest(t, snapshot, creatorErr, nil)
	if _, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode:      "momentum_5d",
		GroupCount:      3,
		SnapshotRequest: request,
	}); !errors.Is(err, creatorErr) {
		t.Fatalf("Execute() error = %v, want creator error", err)
	}
	if creator.requests != 1 || reader.calls != 0 || len(repository.records) != 0 {
		t.Fatalf("snapshot creation failure must stop the pipeline; create:%d read:%d records:%d",
			creator.requests, reader.calls, len(repository.records))
	}
}

func TestCreateFactorResearchServiceRejectsInvalidGroupCountBeforeDataAccess(t *testing.T) {
	request, snapshot := factorResearchFixture()
	service, creator, reader, repository := newFactorResearchServiceForTest(t, snapshot, nil, nil)
	if _, err := service.Execute(context.Background(), CreateFactorResearchRequest{
		FactorCode: "momentum_5d", GroupCount: 1, SnapshotRequest: request,
	}); !errors.Is(err, ErrInvalidCreateFactorResearchRequest) {
		t.Fatalf("Execute() error = %v, want invalid request", err)
	}
	if creator.requests != 0 || reader.calls != 0 || len(repository.records) != 0 {
		t.Fatalf("invalid GroupCount must not access Data or Repository")
	}
}

func TestFactorResearchParameterFingerprintIncludesGroupCount(t *testing.T) {
	request, _ := factorResearchFixture()
	first, err := factorResearchParameterFingerprint(CreateFactorResearchRequest{
		FactorCode: "momentum_5d", GroupCount: 3, SnapshotRequest: request,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := factorResearchParameterFingerprint(CreateFactorResearchRequest{
		FactorCode: "momentum_5d", GroupCount: 4, SnapshotRequest: request,
	})
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("GroupCount change did not change parameter fingerprint")
	}
}
