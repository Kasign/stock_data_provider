package bootstrap

import (
	"context"
	"errors"
	"testing"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
	quantrisk "example.com/stock-analysis-flow/internal/quant/risk"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type evidenceIdentityStub struct {
	ids []string
	err error
}

func (s evidenceIdentityStub) VerifyEvidenceAssociation(context.Context, string, newscontract.GetEvidenceRequest) error {
	return nil
}

func (s evidenceIdentityStub) ListEvidenceIdentities(context.Context, string) ([]string, error) {
	return append([]string(nil), s.ids...), s.err
}

type evidenceReadStub struct {
	records       map[string]newscontract.ResearchEvidenceRecord
	byNewsErr     map[string]error
	byNewsCallErr map[string]map[int]error
	readCounts    map[string]int
	requests      []newscontract.GetEvidenceRequest
	err           error
}

func (s *evidenceReadStub) read(_ context.Context, _ string, request newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error) {
	s.requests = append(s.requests, request)
	if s.readCounts == nil {
		s.readCounts = map[string]int{}
	}
	s.readCounts[request.NewsID]++
	if err := s.byNewsCallErr[request.NewsID][s.readCounts[request.NewsID]]; err != nil {
		return newscontract.ResearchEvidenceRecord{}, err
	}
	if err := s.byNewsErr[request.NewsID]; err != nil {
		return newscontract.ResearchEvidenceRecord{}, err
	}
	if s.err != nil {
		return newscontract.ResearchEvidenceRecord{}, s.err
	}
	record, ok := s.records[request.NewsID]
	if !ok {
		return newscontract.ResearchEvidenceRecord{}, errors.New("unknown news id")
	}
	if request.PublishedAtTo != nil && record.PublishedAt != nil && record.PublishedAt.After(*request.PublishedAtTo) {
		return newscontract.ResearchEvidenceRecord{}, newscontract.ErrEvidencePITNotFound
	}
	return record, nil
}

type reportServiceStub struct {
	evidence       map[string]researchapp.EvidenceRecord
	evidenceByKey  map[string]researchapp.EvidenceRecord
	importCommands []researchapp.AddEvidenceCommand
	imported       int
	stored         int
	getErr         error
}

func (s *reportServiceStub) CreateContext(context.Context, researchapp.CreateContextCommand) (researchapp.ResearchContext, error) {
	return researchapp.ResearchContext{}, errors.New("not used")
}

func (s *reportServiceStub) AddEvidence(_ context.Context, command researchapp.AddEvidenceCommand) (researchapp.EvidenceRecord, error) {
	s.imported++
	s.importCommands = append(s.importCommands, command)
	if command.IdempotencyKey != "" {
		if existing, ok := s.evidenceByKey[command.IdempotencyKey]; ok {
			return existing, nil
		}
	}
	record := researchapp.EvidenceRecord{EvidenceDraft: command.Draft}
	record.EvidenceID = "res_evidence_" + string(rune('0'+s.stored+1))
	if s.evidence == nil {
		s.evidence = map[string]researchapp.EvidenceRecord{}
	}
	s.evidence[record.EvidenceID] = record
	if command.IdempotencyKey != "" {
		if s.evidenceByKey == nil {
			s.evidenceByKey = map[string]researchapp.EvidenceRecord{}
		}
		s.evidenceByKey[command.IdempotencyKey] = record
	}
	s.stored++
	return record, nil
}

func (s *reportServiceStub) GetContext(context.Context, researchapp.ContextReadRequest) (researchapp.ResearchContext, error) {
	return researchapp.ResearchContext{}, errors.New("not used")
}

func (s *reportServiceStub) GetEvidence(_ context.Context, ref researchapp.EvidenceRef) (researchapp.EvidenceRecord, error) {
	if s.getErr != nil {
		return researchapp.EvidenceRecord{}, s.getErr
	}
	record, ok := s.evidence[ref.EvidenceID]
	if !ok {
		return researchapp.EvidenceRecord{}, errors.New("unknown evidence ref")
	}
	return record, nil
}

func (s *reportServiceStub) EvaluateNewsCandidate(context.Context, researchapp.NewsCandidateAdmissionRequest) (researchapp.NewsCandidateAdmissionResult, error) {
	return researchapp.NewsCandidateAdmissionResult{}, errors.New("not used")
}

func (s *reportServiceStub) BuildNewsConclusion(context.Context, researchapp.BuildNewsConclusionCommand) (researchapp.NewsConclusion, error) {
	return researchapp.NewsConclusion{}, errors.New("not used")
}

func (s *reportServiceStub) BuildReportConclusion(context.Context, researchapp.BuildReportConclusionCommand) (researchapp.ReportConclusion, error) {
	return researchapp.ReportConclusion{}, errors.New("not used")
}

var _ researchbootstrap.Service = (*reportServiceStub)(nil)

type evidenceLedgerStub struct {
	refs      map[string]string
	recorded  int
	recordErr error
}

func stringPointer(value string) *string { return &value }

func ledgerKey(runRef, newsID string) string { return runRef + "/" + newsID }

func (s *evidenceLedgerStub) GetRunEvidenceRef(_ context.Context, runRef, newsID string) (string, bool, error) {
	value, ok := s.refs[ledgerKey(runRef, newsID)]
	return value, ok, nil
}

func (s *evidenceLedgerStub) RecordRunEvidenceRef(_ context.Context, runRef, newsID, evidenceRef string, _ time.Time) (string, error) {
	s.recorded++
	if s.recordErr != nil {
		return "", s.recordErr
	}
	if s.refs == nil {
		s.refs = map[string]string{}
	}
	key := ledgerKey(runRef, newsID)
	if existing, ok := s.refs[key]; ok {
		return existing, nil
	}
	s.refs[key] = evidenceRef
	return evidenceRef, nil
}

func testMaterializer(identity []string, research *reportServiceStub, ledger *evidenceLedgerStub) (*runEvidenceMaterializer, *evidenceReadStub) {
	asOf := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	publishedAt := asOf.Add(-time.Hour)
	read := &evidenceReadStub{records: map[string]newscontract.ResearchEvidenceRecord{
		"news:1": {
			NewsID: "news:1", VersionID: "version:1", VersionNo: 1, SourceRef: "source:1", CanonicalURL: "https://publisher.example/article/1",
			ContentFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			ContentExcerpt:     stringPointer("公司披露了最新经营数据，收入同比增长。"),
			SystemObservedAt:   asOf.Add(time.Hour), SystemAsOf: asOf, PublishedAt: &publishedAt,
			ContentLevel:  newscontract.EvidenceContentSummary,
			QualityStatus: newscontract.EvidenceQualityValid, BusinessQualityStatus: newscontract.EvidenceBusinessQualityValid,
		},
	}}
	materializer := &runEvidenceMaterializer{
		identities:   evidenceIdentityStub{ids: identity},
		readEvidence: read.read,
		research:     research,
		ledger:       ledger,
		callerRef:    "service:researchflow",
		systemAsOf:   func(context.Context, string) (time.Time, error) { return asOf, nil },
		now:          func() time.Time { return asOf },
	}
	return materializer, read
}

func TestRunEvidenceMaterializerAcceptsEquivalentZeroOffsetLocation(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{}
	materializer, _ := testMaterializer([]string{"news:1"}, research, ledger)
	asOf := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	zeroOffset := time.FixedZone("zero-offset", 0)
	materializer.systemAsOf = func(context.Context, string) (time.Time, error) {
		return asOf.In(zeroOffset), nil
	}

	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatalf("zero-offset Run cutoff must be accepted: %v", err)
	}
	if len(result.Records) != 1 || len(result.Contents) != 1 || research.imported != 1 {
		t.Fatalf("equivalent zero-offset cutoff did not materialize Evidence: records=%d contents=%d imported=%d",
			len(result.Records), len(result.Contents), research.imported)
	}
}

func TestRunEvidenceMaterializerRejectsNonZeroOffsetCutoff(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{}
	materializer, read := testMaterializer([]string{"news:1"}, research, ledger)
	asOf := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	nonZeroOffset := time.FixedZone("non-zero-offset", int(time.Hour.Seconds()))
	materializer.systemAsOf = func(context.Context, string) (time.Time, error) {
		return asOf.In(nonZeroOffset), nil
	}

	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 0 || len(result.Contents) != 0 ||
		len(result.DegradeReasons) != 1 || result.DegradeReasons[0] != "news_evidence_run_cutoff_unavailable" {
		t.Fatalf("non-zero-offset cutoff must fail closed: %+v", result)
	}
	if research.imported != 0 || ledger.recorded != 0 || len(read.requests) != 0 {
		t.Fatalf("invalid cutoff must not read or import News: imported=%d ledger=%d reads=%d",
			research.imported, ledger.recorded, len(read.requests))
	}
}

func TestRunEvidenceMaterializerImportsOnceAndReusesLedger(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{}
	materializer, read := testMaterializer([]string{"news:1"}, research, ledger)
	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 || research.imported != 1 || ledger.recorded != 1 {
		t.Fatalf("first materialization must import exactly once: records=%d imported=%d recorded=%d", len(result.Records), research.imported, ledger.recorded)
	}
	if len(read.requests) != 2 || read.requests[1].VersionID != "version:1" {
		t.Fatalf("import and report-content reads must both be authorized and the latter version-bound: %+v", read.requests)
	}
	for _, request := range read.requests {
		if request.PublishedAtTo == nil || !request.PublishedAtTo.Equal(time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)) {
			t.Fatalf("News read did not carry the independent TradeDate cutoff: %+v", request)
		}
	}
	if len(result.Contents) != 1 || result.Contents[0].EvidenceID != result.Records[0].EvidenceID ||
		result.Contents[0].ContentExcerpt != "公司披露了最新经营数据，收入同比增长。" || result.Contents[0].CanonicalURL != "https://publisher.example/article/1" {
		t.Fatalf("authorized report content was not retained as transient input: %+v", result.Contents)
	}
	if len(research.importCommands) != 1 ||
		research.importCommands[0].IdempotencyKey != "researchflow:run-evidence:\"run:1\":\"news:1\":\"2026-12-05T06:00:00Z\":\"summary\":strict" {
		t.Fatalf("Run Evidence import must carry a stable Run/News identity: %+v", research.importCommands)
	}
	if read.requests[0].VersionID != "" {
		t.Fatalf("report Evidence import must resolve the PIT-visible version, got %q", read.requests[0].VersionID)
	}

	again, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatal(err)
	}
	if research.imported != 1 || len(again.Records) != 1 || again.Records[0].EvidenceID != result.Records[0].EvidenceID {
		t.Fatalf("repeated materialization must reuse recorded Evidence: imported=%d ids=%v", research.imported, evidenceIDs(again.Records))
	}
}

func TestRunEvidenceMaterializerUsesRunSystemAsOfAsNewsPITCutoff(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{}
	materializer, read := testMaterializer([]string{"news:1"}, research, ledger)
	// 新闻晚于目标交易日也可以作为事后背景；只要发布时间不晚于 Run 冻结时点，就应保留。
	publishedAt := time.Date(2026, 12, 5, 5, 30, 0, 0, time.UTC)
	value := read.records["news:1"]
	value.PublishedAt = &publishedAt
	read.records["news:1"] = value

	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 || len(result.Contents) != 1 ||
		len(result.DegradeReasons) != 0 || research.imported != 1 || ledger.recorded != 1 {
		t.Fatalf("News published after a market trade date but before Run cutoff must remain available as background: %+v", result)
	}
	if len(read.requests) != 2 || read.requests[0].PublishedAtTo == nil ||
		!read.requests[0].PublishedAtTo.Equal(time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)) {
		t.Fatalf("News PIT cutoff must equal Run SystemAsOf: %+v", read.requests)
	}
}

func TestRunEvidenceMaterializerDoesNotFallbackWhenRunSystemAsOfUnavailable(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{}
	materializer, read := testMaterializer([]string{"news:1"}, research, ledger)
	materializer.systemAsOf = func(context.Context, string) (time.Time, error) {
		return time.Time{}, errors.New("Run cutoff unavailable")
	}

	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 0 || len(result.Contents) != 0 ||
		len(result.DegradeReasons) != 1 || result.DegradeReasons[0] != "news_evidence_run_cutoff_unavailable" {
		t.Fatalf("missing Run cutoff must be explicit and fail closed: %+v", result)
	}
	if research.imported != 0 || ledger.recorded != 0 || len(read.requests) != 0 {
		t.Fatalf("missing Run cutoff must not read or import News using a fallback clock: imported=%d ledger=%d reads=%d",
			research.imported, ledger.recorded, len(read.requests))
	}
}

func TestRunEvidenceMaterializerRetriesLedgerFailureWithoutDuplicatingResearchEvidence(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{recordErr: errors.New("ledger write unavailable")}
	materializer, _ := testMaterializer([]string{"news:1"}, research, ledger)

	if _, err := materializer.ReadEvidence(context.Background(), "run:1"); err == nil {
		t.Fatal("first materialization must surface the ledger write failure")
	}
	if research.imported != 1 || research.stored != 1 {
		t.Fatalf("first attempt did not create exactly one Research Evidence: imported=%d stored=%d", research.imported, research.stored)
	}

	ledger.recordErr = nil
	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatalf("retry after ledger failure failed: %v", err)
	}
	if len(result.Records) != 1 || research.imported != 2 || research.stored != 1 ||
		result.Records[0].EvidenceID != "res_evidence_1" {
		t.Fatalf("retry duplicated Research Evidence or lost its identity: records=%+v imported=%d stored=%d", result.Records, research.imported, research.stored)
	}
	if len(research.importCommands) != 2 ||
		research.importCommands[0].IdempotencyKey == "" ||
		research.importCommands[0].IdempotencyKey != research.importCommands[1].IdempotencyKey {
		t.Fatalf("retry did not reuse the same Research Evidence idempotency key: %+v", research.importCommands)
	}
}

func TestRunEvidenceMaterializerRejectsLedgerEvidenceWithDifferentRunSystemAsOf(t *testing.T) {
	asOf := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	staleAsOf := asOf.Add(-24 * time.Hour)
	publishedAt := staleAsOf.Add(-time.Hour)
	sourceVersion, sourceLocator := "version:stale", "news:1"
	research := &reportServiceStub{evidence: map[string]researchapp.EvidenceRecord{
		"res_evidence_stale": {
			EvidenceID: "res_evidence_stale",
			EvidenceDraft: researchapp.EvidenceDraft{
				SourceOwner: "news", SourceRef: "source:1",
				SourceVersion: &sourceVersion, SourceLocator: &sourceLocator,
				ContentLevel: "summary", PublishedAt: &publishedAt,
				SystemAsOf: staleAsOf, SystemObservedAt: staleAsOf.Add(-time.Hour),
			},
		},
	}}
	ledger := &evidenceLedgerStub{refs: map[string]string{"run:1/news:1": "res_evidence_stale"}}
	materializer, read := testMaterializer([]string{"news:1"}, research, ledger)

	if _, err := materializer.ReadEvidence(context.Background(), "run:1"); err == nil {
		t.Fatal("Ledger Evidence created at another SystemAsOf must not be reused by this Run")
	}
	if len(read.requests) != 0 || research.imported != 0 {
		t.Fatalf("mismatched Ledger Evidence must fail before News content read or re-import: reads=%d imports=%d",
			len(read.requests), research.imported)
	}
}

func TestRunEvidenceMaterializerHonoursConcurrentLedgerWinner(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{refs: map[string]string{"run:1/news:1": "res_evidence_winner"}}
	sourceVersion, sourceLocator := "version:1", "news:1"
	asOf := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	publishedAt := asOf.Add(-time.Hour)
	research.evidence = map[string]researchapp.EvidenceRecord{
		"res_evidence_winner": {
			EvidenceID: "res_evidence_winner",
			EvidenceDraft: researchapp.EvidenceDraft{
				SourceOwner: "news", SourceRef: "source:1",
				SourceVersion: &sourceVersion, SourceLocator: &sourceLocator,
				ContentLevel: "summary", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(time.Hour),
			},
		},
	}
	materializer, _ := testMaterializer([]string{"news:1"}, research, ledger)
	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 || result.Records[0].EvidenceID != "res_evidence_winner" || research.imported != 0 {
		t.Fatalf("existing ledger entry must be reused without importing: %+v imported=%d", evidenceIDs(result.Records), research.imported)
	}
}

func TestRunEvidenceMaterializerSkipsOnlyPITInvisibleNewsAndReportsDegradation(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{}
	materializer, read := testMaterializer([]string{"news:1", "news:2", "news:3"}, research, ledger)
	read.byNewsErr = map[string]error{
		"news:2": newscontract.ErrEvidencePITNotFound,
		"news:3": newscontract.ErrEvidenceAuthorizationDenied,
	}

	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatalf("PIT-invisible optional News must not block report materialization: %v", err)
	}
	if len(result.Records) != 1 || result.Records[0].EvidenceID == "" ||
		len(result.DegradeReasons) != 2 || result.DegradeReasons[0] != "news_evidence_not_pit_visible" ||
		result.DegradeReasons[1] != "news_evidence_not_authorized" {
		t.Fatalf("PIT-invisible News must be omitted and explicitly reported: %+v", result)
	}
	if research.imported != 1 || ledger.recorded != 1 {
		t.Fatalf("only PIT-visible News may be imported and recorded: imported=%d ledger=%d", research.imported, ledger.recorded)
	}
	if len(read.requests) != 4 {
		t.Fatalf("expected one initial read per Run identity plus one version-bound content read for the authorized item, got %d", len(read.requests))
	}
}

func TestRunEvidenceMaterializerOmitsEvidenceWhenContentReauthorizationIsDenied(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{}
	materializer, read := testMaterializer([]string{"news:1"}, research, ledger)
	read.byNewsCallErr = map[string]map[int]error{
		"news:1": {2: newscontract.ErrEvidenceAuthorizationDenied},
	}
	result, err := materializer.ReadEvidence(context.Background(), "run:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 0 || len(result.Contents) != 0 ||
		len(result.DegradeReasons) != 1 || result.DegradeReasons[0] != "news_evidence_content_not_authorized" {
		t.Fatalf("Evidence denied on the content re-read must not enter the report Context: %+v", result)
	}
}

func TestRunEvidenceMaterializerStillFailsClosedForOtherReadErrors(t *testing.T) {
	research := &reportServiceStub{}
	ledger := &evidenceLedgerStub{}
	materializer, read := testMaterializer([]string{"news:missing"}, research, ledger)
	read.byNewsErr = map[string]error{"news:missing": errors.New("authorization unavailable")}
	if _, err := materializer.ReadEvidence(context.Background(), "run:1"); err == nil {
		t.Fatal("authorization and infrastructure failures must remain errors")
	}

	unconfigured := &runEvidenceMaterializer{}
	if _, err := unconfigured.ReadEvidence(context.Background(), "run:1"); err == nil {
		t.Fatal("an unconfigured materializer must fail closed")
	}
}

func TestReportProjectionCallerRefUsesDeclaredPrepareEvidencePrincipal(t *testing.T) {
	declarations := []stageport.ModuleCapabilities{{
		ModuleCode: "news",
		Stages: []stageport.StageCapability{{
			Registration:    stageport.Registration{StageCode: "news.prepare_evidence"},
			ServiceIdentity: &stageport.ServiceIdentityRequirement{PrincipalRef: "service:news-feed"},
		}},
	}}
	if got := reportProjectionCallerRef(declarations); got != "service:news-feed" {
		t.Fatalf("caller ref = %q, want the declared feed principal", got)
	}
	if got := reportProjectionCallerRef(nil); got != "service:researchflow" {
		t.Fatalf("fallback caller ref = %q", got)
	}
}

func evidenceIDs(records []researchapp.EvidenceRecord) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.EvidenceID)
	}
	return ids
}

// TestMapQuantEnvelopesPreservesNilAndEmptySnapshotRefs 验证 Server 映射不会改变快照引用的原始语义。
func TestMapQuantEnvelopesPreservesNilAndEmptySnapshotRefs(t *testing.T) {
	// Envelope.Payload 是 Quant 定义的强类型联合，测试也必须使用真实 Payload，
	// 不能用普通 map 绕过生产代码要求的类型约束。
	payload, err := quantresult.NewRiskPayload(quantrisk.Decision{
		DecisionID:     "risk-decision-test",
		Status:         quantrisk.DecisionReject,
		RuleSetVersion: "risk-rules.test",
		EvaluatedAt:    "2026-12-19T08:01:00Z",
		SystemAsOf:     "2026-12-19T08:00:00Z",
		Reasons: []quantrisk.Reason{{
			Code: "HARD_GATE", Severity: quantrisk.SeverityBlock,
			Status: quantrisk.ReasonTriggered, SafeMessage: "测试硬门禁已触发",
			EvidenceRefs: []string{},
		}},
		InputRefs: []string{},
	})
	if err != nil {
		t.Fatalf("build valid Quant Risk payload: %v", err)
	}

	envelopes := []quantresult.Envelope{
		{
			ResultID: "empty", SystemAsOf: "2026-12-19T08:00:00Z",
			InputSnapshotRefs: []string{}, Payload: payload,
		},
		{
			ResultID: "nil", SystemAsOf: "2026-12-19T08:00:00Z",
			InputSnapshotRefs: nil, Payload: payload,
		},
	}

	mapped, err := mapQuantEnvelopes(envelopes)
	if err != nil {
		t.Fatalf("map Quant envelopes: %v", err)
	}
	if len(mapped) != 2 {
		t.Fatalf("mapped results = %d, want 2", len(mapped))
	}
	if mapped[0].InputSnapshotRefs == nil {
		t.Fatal("explicit empty input_snapshot_refs array was converted to nil")
	}
	if mapped[1].InputSnapshotRefs != nil {
		t.Fatal("missing input_snapshot_refs must remain nil")
	}
}
