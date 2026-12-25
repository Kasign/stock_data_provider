package reportprojector

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
	quantrisk "example.com/stock-analysis-flow/internal/quant/risk"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/resultvalidation"
)

type quantSourceStub struct {
	results   []resultvalidation.QuantResultEnvelope
	err       error
	readCalls int
}

func (s *quantSourceStub) ReadResultsForRun(context.Context, string) ([]resultvalidation.QuantResultEnvelope, error) {
	s.readCalls++
	return s.results, s.err
}

type evidenceSourceStub struct {
	records        []researchapp.EvidenceRecord
	degradeReasons []string
	err            error
	readCalls      int
}

func (s *evidenceSourceStub) ReadEvidenceForRun(context.Context, string) (EvidenceReadResult, error) {
	s.readCalls++
	return EvidenceReadResult{
		Records:        append([]researchapp.EvidenceRecord(nil), s.records...),
		DegradeReasons: append([]string(nil), s.degradeReasons...),
	}, s.err
}

type contextWriterStub struct {
	value       researchapp.ResearchContext
	createCalls int
	getCalls    int
	lastCmd     researchapp.CreateContextCommand
	lastReq     researchapp.ContextReadRequest
}

func (s *contextWriterStub) CreateContext(_ context.Context, command researchapp.CreateContextCommand) (researchapp.ResearchContext, error) {
	s.createCalls++
	s.lastCmd = command
	if s.value.ContextID == "" {
		s.value = researchapp.ResearchContext{
			SchemaVersion: "1.0.0", ContextID: "ctx-1", ContextVersion: 1,
			ResearchQuestion: command.ResearchQuestion, Scope: command.Scope,
			SubjectRefs: append([]string{}, command.SubjectRefs...), SystemAsOf: command.SystemAsOf,
			SectionRefs:      append([]researchapp.ContextSectionRef{}, command.SectionRefs...),
			QualitySummary:   command.QualitySummary,
			IncludedSections: append([]string{}, command.IncludedSections...),
			OmittedSections:  append([]researchapp.ContextOmittedSection{}, command.OmittedSections...),
			BuilderVersion:   command.BuilderVersion, CreatedAt: command.SystemAsOf,
		}
	}
	return s.value, nil
}

func (s *contextWriterStub) GetContext(_ context.Context, request researchapp.ContextReadRequest) (researchapp.ResearchContext, error) {
	s.getCalls++
	s.lastReq = request
	return s.value, nil
}

type newsConclusionStub struct {
	value   researchapp.NewsConclusion
	err     error
	calls   int
	lastCmd researchapp.BuildNewsConclusionCommand
}

func (s *newsConclusionStub) BuildNewsConclusion(_ context.Context, command researchapp.BuildNewsConclusionCommand) (researchapp.NewsConclusion, error) {
	s.calls++
	s.lastCmd = command
	if s.err != nil {
		return researchapp.NewsConclusion{}, s.err
	}
	return s.value, nil
}

type reportConclusionStub struct {
	value   researchapp.ReportConclusion
	err     error
	calls   int
	lastCmd researchapp.BuildReportConclusionCommand
}

func (s *reportConclusionStub) BuildReportConclusion(_ context.Context, command researchapp.BuildReportConclusionCommand) (researchapp.ReportConclusion, error) {
	s.calls++
	s.lastCmd = command
	if s.err != nil {
		return researchapp.ReportConclusion{}, s.err
	}
	return s.value, nil
}

type modelStub struct {
	response llm.ModelResponse
	err      error
	calls    int
	lastReq  llm.ModelRequest
}

func (s *modelStub) Generate(_ context.Context, request llm.ModelRequest) (llm.ModelResponse, error) {
	s.calls++
	s.lastReq = request
	return s.response, s.err
}

type idStub struct{}

func (idStub) NewRef(_ context.Context, kind string) (string, error) { return "req_" + kind, nil }

func validDeps() Dependencies {
	return Dependencies{
		QuantResults: &quantSourceStub{results: []resultvalidation.QuantResultEnvelope{{ResultID: "q1", ResultType: "trend"}}},
		Evidence: &evidenceSourceStub{records: []researchapp.EvidenceRecord{{
			EvidenceID:    "ev-1",
			EvidenceDraft: researchapp.EvidenceDraft{SourceRef: "news:source:1"},
		}}},
		Context: &contextWriterStub{value: researchapp.ResearchContext{ContextID: "ctx-1", ContextVersion: 1}},
		NewsConclusions: &newsConclusionStub{value: researchapp.NewsConclusion{
			Claim: researchapp.Claim{
				ClaimID: "clm-1", ClaimVersion: 1,
				SystemAsOf: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			},
		}},
		ReportConclusion: &reportConclusionStub{value: researchapp.ReportConclusion{
			Text: "规则结论", Actionability: "research_only", DataStatus: "degraded",
			DegradeReasons: []string{"news_stage_degraded"}, NewsConclusionRefs: []string{"clm-1"},
			GeneratorVersion: researchapp.ReportConclusionRuleSet,
		}},
		IDs: idStub{},
		NowUTC: func(context.Context) (time.Time, error) {
			return time.Date(2026, 12, 5, 0, 1, 0, 0, time.UTC), nil
		},
		QuantRules: resultvalidation.NewRegistry(),
		QuantStageResultTypes: map[string]string{
			"quant.sma20": "indicator", "quant.factor": "factor",
			"quant.trend": "trend", "quant.risk": "risk",
		},
		NewsStageCode: "news.prepare_evidence",
		TemplateRef:   "report.research", TemplateVersion: "1.0.0",
		CallerRef: "service:researchflow",
		Purpose:   "research_analysis",
	}
}

func projectionRequest() application.RunResultProjectionRequest {
	return application.RunResultProjectionRequest{
		RunRef: "run-1", SystemAsOf: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		// SystemAsOf 是历史研究时点；DeadlineAt 是本次执行的真实等待截止时间，
		// 两者不能共用固定历史日期，否则测试运行时会得到负数 LLM 超时预算。
		DeadlineAt:  time.Now().UTC().Add(time.Hour),
		TemplateRef: "report.research", TemplateVersion: "1.0.0",
		StageOutcomes: map[string]string{
			"news.prepare_evidence": "succeeded",
			"quant.sma20":           "failed", "quant.factor": "failed",
			"quant.trend": "succeeded", "quant.risk": "succeeded",
		},
	}
}

func TestNewProjectorRequiresAuthoritativePorts(t *testing.T) {
	if _, err := NewProjector(Dependencies{}); !errors.Is(err, ErrProjectorConfig) {
		t.Fatalf("expected ErrProjectorConfig, got %v", err)
	}
	for name, mutate := range map[string]func(*Dependencies){
		"context":           func(d *Dependencies) { d.Context = nil },
		"news conclusions":  func(d *Dependencies) { d.NewsConclusions = nil },
		"report conclusion": func(d *Dependencies) { d.ReportConclusion = nil },
		"quant rules":       func(d *Dependencies) { d.QuantRules = nil },
		"Quant stage result mapping": func(d *Dependencies) {
			d.QuantStageResultTypes = map[string]string{
				"quant.sma20": "indicator", "quant.factor": "factor",
				"quant.trend": "trend", "quant.risk": "trend",
			}
		},
		"caller": func(d *Dependencies) { d.CallerRef = "" },
	} {
		t.Run(name, func(t *testing.T) {
			deps := validDeps()
			mutate(&deps)
			if _, err := NewProjector(deps); !errors.Is(err, ErrProjectorConfig) {
				t.Fatalf("expected ErrProjectorConfig for invalid %s, got %v", name, err)
			}
		})
	}
}

func TestNewProjectorTreatsModelAsOptionalButConsistent(t *testing.T) {
	deps := validDeps()
	if _, err := NewProjector(deps); err != nil {
		t.Fatalf("model-less projector must be valid: %v", err)
	}
	deps.Model = &modelStub{}
	if _, err := NewProjector(deps); !errors.Is(err, ErrProjectorConfig) {
		t.Fatalf("configured model without model id must fail, got %v", err)
	}
	deps.ModelProviderID = "provider-1"
	deps.ModelID = "model-1"
	deps.MaxOutputTokens = 256
	if _, err := NewProjector(deps); err != nil {
		t.Fatalf("consistent model configuration must be valid: %v", err)
	}
}

func TestProjectRunResultFailsClosedWithoutAuthoritativeInputs(t *testing.T) {
	withoutEvidence := validDeps()
	withoutEvidence.Evidence = &evidenceSourceStub{records: nil}
	projector, _ := NewProjector(withoutEvidence)
	if _, err := projector.ProjectRunResult(context.Background(), projectionRequest()); !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("expected fail-closed for invalid Quant input, got %v", err)
	}

	withoutQuant := validDeps()
	withoutQuant.QuantResults = &quantSourceStub{results: nil}
	projector, _ = NewProjector(withoutQuant)
	if _, err := projector.ProjectRunResult(context.Background(), projectionRequest()); !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("expected fail-closed for missing quant results, got %v", err)
	}

	evidenceError := validDeps()
	evidenceError.Evidence = &evidenceSourceStub{err: errors.New("unauthorized")}
	projector, _ = NewProjector(evidenceError)
	_, err := projector.ProjectRunResult(context.Background(), projectionRequest())
	if err == nil || errors.Is(err, ErrReportNotAvailable) || !strings.Contains(err.Error(), "read evidence") {
		t.Fatalf("evidence read failure must remain retryable, got %v", err)
	}
}

func TestGenerateExplanationUsesRunDeadline(t *testing.T) {
	deps := validDeps()
	model := &modelStub{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, ProviderID: "provider-1",
		ModelRequested: "model-1", ModelActual: "model-1", ModelVersion: "v1",
		ResponseID: "response-1", OutputText: "非权威解释",
	}}
	deps.Model = model
	deps.ModelProviderID = "provider-1"
	deps.ModelID = "model-1"
	deps.MaxOutputTokens = 1024
	projector, err := NewProjector(deps)
	if err != nil {
		t.Fatal(err)
	}
	request := projectionRequest()
	_, status := projector.generateExplanation(context.Background(), request, researchapp.ResearchContext{ContextID: "ctx-1"}, nil, nil, nil, nil, researchapp.ReportConclusion{})
	if status != ExplanationStatusComplete {
		t.Fatalf("explanation status = %s, want complete", status)
	}
	if !model.lastReq.DeadlineAt.Equal(request.DeadlineAt) {
		t.Fatalf("model deadline = %s, want Run deadline %s", model.lastReq.DeadlineAt, request.DeadlineAt)
	}
}

func TestNewsStageDegradeReasonPreservesRunOutcome(t *testing.T) {
	projector, err := NewProjector(validDeps())
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ status, want string }{
		{status: "succeeded", want: ""},
		{status: "degraded", want: "news_stage_degraded"},
		{status: "failed", want: "news_stage_failed"},
		{status: "blocked", want: "news_stage_blocked"},
		{status: "timed_out", want: "news_stage_timed_out"},
		{status: "skipped", want: "news_stage_skipped"},
	}
	for _, tc := range cases {
		request := projectionRequest()
		request.StageOutcomes["news.prepare_evidence"] = tc.status
		got, err := projector.newsStageDegradeReason(request)
		if err != nil || got != tc.want {
			t.Fatalf("status %q => reason %q, err %v; want %q", tc.status, got, err, tc.want)
		}
	}
	request := projectionRequest()
	delete(request.StageOutcomes, "news.prepare_evidence")
	request.ExcludedStageCodes = append(request.ExcludedStageCodes, "news.prepare_evidence")
	if got, err := projector.newsStageDegradeReason(request); err != nil || got != "news_stage_excluded" {
		t.Fatalf("excluded News Stage => reason %q, err %v", got, err)
	}
}

func TestProjectRunResultRejectsOldReportTemplateVersion(t *testing.T) {
	projector, err := NewProjector(validDeps())
	if err != nil {
		t.Fatal(err)
	}
	request := projectionRequest()
	request.TemplateVersion = "1.0.1"
	if _, err := projector.ProjectRunResult(context.Background(), request); !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("old report template version must not be projected, got %v", err)
	}
}

func TestProjectRunResultRejectsCanceledContext(t *testing.T) {
	projector, _ := NewProjector(validDeps())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := projector.ProjectRunResult(ctx, projectionRequest()); !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("expected fail-closed on canceled context, got %v", err)
	}
}

func TestProjectRunResultFailsClosedOnUnvalidatedQuant(t *testing.T) {
	projector, _ := NewProjector(validDeps())
	_, err := projector.ProjectRunResult(context.Background(), projectionRequest())
	if !errors.Is(err, ErrReportNotAvailable) || !strings.Contains(err.Error(), "validate quant result") {
		t.Fatalf("expected fail-closed before composing unvalidated Quant results, got %v", err)
	}
}

func TestProduceResearchContextBindsRunAsOfAndCaller(t *testing.T) {
	deps := validDeps()
	writer := deps.Context.(*contextWriterStub)
	projector, _ := NewProjector(deps)
	asOf := projectionRequest().SystemAsOf

	_, err := projector.produceResearchContext(context.Background(), "run-1", asOf,
		[]researchapp.EvidenceRecord{{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{
			SourceRef: "news:1", QualityStatus: "valid",
		}}})
	if err != nil {
		t.Fatal(err)
	}
	if writer.createCalls != 1 || writer.getCalls != 1 {
		t.Fatalf("expected context create/read, got %+v", writer)
	}
	if writer.lastCmd.Scope != "stock" {
		t.Fatalf("Research Context scope = %q, want the supported stock scope", writer.lastCmd.Scope)
	}
	if !writer.lastCmd.SystemAsOf.Equal(asOf) || len(writer.lastCmd.SubjectRefs) != 1 ||
		writer.lastCmd.SubjectRefs[0] != "run-1" {
		t.Fatalf("context command is not bound to Run identity/as-of: %+v", writer.lastCmd)
	}
	if writer.lastCmd.IdempotencyKey != "reportprojector:context:run-1:2026-12-05T00:00:00Z:reportprojector/1.0.0" {
		t.Fatalf("Context idempotency identity is not stable and Run-scoped: %q", writer.lastCmd.IdempotencyKey)
	}
	section := writer.lastCmd.SectionRefs[0]
	if section.QualityStatus != "valid" || writer.lastCmd.QualitySummary.Status != "valid" ||
		len(writer.lastCmd.QualitySummary.ReasonCodes) != 0 {
		t.Fatalf("all-valid News Evidence must keep Context quality valid: section=%+v summary=%+v", section, writer.lastCmd.QualitySummary)
	}
	if !section.AssembledAt.Equal(time.Date(2026, 12, 5, 0, 1, 0, 0, time.UTC)) || section.AssembledAt.Equal(asOf) {
		t.Fatalf("Context section assembly time must use the actual database clock, not the historical cutoff: assembled_at=%s system_as_of=%s", section.AssembledAt, section.SystemAsOf)
	}
	if len(section.EvidenceRefs) != 1 || section.EvidenceRefs[0] != "ev-1" {
		t.Fatalf("context section does not reference the authorized evidence set: %+v", section)
	}
	if writer.lastReq.CallerRef != "service:researchflow" || writer.lastReq.PurposeCode != "research_analysis" {
		t.Fatalf("context read did not use trusted caller/purpose: %+v", writer.lastReq)
	}
}

func TestProduceResearchContextDegradesWhenEvidenceQualityIsNotValid(t *testing.T) {
	deps := validDeps()
	writer := deps.Context.(*contextWriterStub)
	projector, err := NewProjector(deps)
	if err != nil {
		t.Fatal(err)
	}
	_, err = projector.produceResearchContext(context.Background(), "run-1", projectionRequest().SystemAsOf,
		[]researchapp.EvidenceRecord{{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{
			SourceRef: "news:1", QualityStatus: "degraded",
		}}})
	if err != nil {
		t.Fatal(err)
	}
	section := writer.lastCmd.SectionRefs[0]
	if section.QualityStatus != "degraded" || writer.lastCmd.QualitySummary.Status != "degraded" ||
		!slices.Contains(writer.lastCmd.QualitySummary.ReasonCodes, "news_evidence_quality_not_valid") {
		t.Fatalf("non-valid News Evidence must degrade Context quality: section=%+v summary=%+v", section, writer.lastCmd.QualitySummary)
	}
}

func TestBuildNewsConclusionsBindsRunAndCollectsDegradeReasons(t *testing.T) {
	deps := validDeps()
	news := deps.NewsConclusions.(*newsConclusionStub)
	news.value = researchapp.NewsConclusion{
		Claim:          researchapp.Claim{ClaimID: "clm-1", ClaimVersion: 1, SystemAsOf: projectionRequest().SystemAsOf},
		DegradeReasons: []string{"news_stage_degraded"},
	}
	projector, _ := NewProjector(deps)
	version1, locator1 := "version-1", "news-1"
	version2, locator2 := "version-2", "news-2"
	asOf := projectionRequest().SystemAsOf
	publishedAt := asOf.Add(-2 * time.Hour)
	evidence := []researchapp.EvidenceRecord{
		{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{SourceOwner: "news", SourceRef: "news:1", SourceVersion: &version1, SourceLocator: &locator1, ContentLevel: "summary", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour)}},
		{EvidenceID: "ev-2", EvidenceDraft: researchapp.EvidenceDraft{SourceOwner: "news", SourceRef: "news:2", SourceVersion: &version2, SourceLocator: &locator2, ContentLevel: "summary", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour)}},
	}
	contents := []EvidenceContent{
		{EvidenceID: "ev-1", NewsID: "news-1", VersionID: "version-1", SourceRef: "news:1", Title: "公告一", ContentLevel: "summary", ContentExcerpt: "营业收入同比增长。", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour)},
		{EvidenceID: "ev-2", NewsID: "news-2", VersionID: "version-2", SourceRef: "news:2", Title: "公告二", ContentLevel: "summary", ContentExcerpt: "净利润同比下降。", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour)},
	}
	claims, refs, reasons, err := projector.buildNewsConclusions(context.Background(), projectionRequest(), evidence, contents)
	if err != nil {
		t.Fatal(err)
	}
	if news.calls != 2 || len(claims) != 2 || len(refs) != 2 {
		t.Fatalf("expected one conclusion per evidence, got calls=%d claims=%d refs=%d", news.calls, len(claims), len(refs))
	}
	if news.lastCmd.RunRef != "run-1" || news.lastCmd.CallerRef != "service:researchflow" ||
		!news.lastCmd.SystemAsOf.Equal(projectionRequest().SystemAsOf) ||
		news.lastCmd.ContentExcerpt != "净利润同比下降。" || news.lastCmd.ContentTitle != "公告二" {
		t.Fatalf("conclusion command is not bound to the Run: %+v", news.lastCmd)
	}
	if news.lastCmd.IdempotencyKey != "reportprojector:news-conclusion:run-1:ev-2:2026-12-05T00:00:00Z:research-news-conclusion-rules/1.1.0" {
		t.Fatalf("news Claim idempotency identity is not stable and Run-scoped: %q", news.lastCmd.IdempotencyKey)
	}
	if len(reasons) != 1 || reasons[0] != "news_stage_degraded" {
		t.Fatalf("degrade reasons must be merged and deduplicated: %+v", reasons)
	}
}

func TestBuildNewsConclusionsPropagatesFailure(t *testing.T) {
	deps := validDeps()
	news := deps.NewsConclusions.(*newsConclusionStub)
	news.err = errors.New("strict PIT rejected")
	projector, _ := NewProjector(deps)
	version, locator := "version-1", "news-1"
	asOf := projectionRequest().SystemAsOf
	_, _, _, err := projector.buildNewsConclusions(context.Background(), projectionRequest(),
		[]researchapp.EvidenceRecord{{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{SourceOwner: "news", SourceRef: "news:1", SourceVersion: &version, SourceLocator: &locator, ContentLevel: "summary", SystemAsOf: asOf, SystemObservedAt: asOf.Add(-time.Hour)}}},
		[]EvidenceContent{{EvidenceID: "ev-1", NewsID: "news-1", VersionID: "version-1", SourceRef: "news:1", ContentLevel: "summary", ContentExcerpt: "有效摘要", SystemAsOf: asOf, SystemObservedAt: asOf.Add(-time.Hour)}})
	if err == nil || errors.Is(err, ErrReportNotAvailable) || !strings.Contains(err.Error(), "build news conclusion") {
		t.Fatalf("news conclusion service failure must remain retryable, got %v", err)
	}
}

func TestClassifyNewsTimePositionUsesPublishedAt(t *testing.T) {
	tradeDates := []string{"2026-12-03"}
	systemAsOf := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	publishedAt := time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC)
	got := classifyNewsTimePosition(&publishedAt, "", tradeDates, systemAsOf)
	if !strings.Contains(got, "来源发布时间晚于目标交易日") {
		t.Fatalf("PublishedAt after trade date should be described as later background, got %q", got)
	}
	publishedAt = time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	got = classifyNewsTimePosition(&publishedAt, "", tradeDates, systemAsOf)
	if !strings.Contains(got, "来源发布时间早于目标交易日") {
		t.Fatalf("PublishedAt before trade date should be explicit, got %q", got)
	}
	publishedAt = time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC) // 09:00 Asia/Shanghai
	got = classifyNewsTimePosition(&publishedAt, "", tradeDates, systemAsOf)
	if !strings.Contains(got, "盘前") {
		t.Fatalf("pre-market publication should be distinguished, got %q", got)
	}
	publishedAt = time.Date(2026, 12, 3, 2, 30, 0, 0, time.UTC) // 10:30 Asia/Shanghai
	got = classifyNewsTimePosition(&publishedAt, "", tradeDates, systemAsOf)
	if !strings.Contains(got, "上午交易时段") {
		t.Fatalf("intraday publication should be distinguished, got %q", got)
	}
	publishedAt = time.Date(2026, 12, 3, 7, 30, 0, 0, time.UTC) // 15:30 Asia/Shanghai
	got = classifyNewsTimePosition(&publishedAt, "", tradeDates, systemAsOf)
	if !strings.Contains(got, "收盘后") {
		t.Fatalf("post-close publication should be distinguished, got %q", got)
	}
	var missing *time.Time
	got = classifyNewsTimePosition(missing, "", tradeDates, systemAsOf)
	if !strings.Contains(got, "发布时间未知") {
		t.Fatalf("missing PublishedAt should remain unknown, got %q", got)
	}
}

func TestExplanationInputPreservesDateOnlyNewsPublication(t *testing.T) {
	asOf := projectionRequest().SystemAsOf
	publishedDate := "2026-12-03"
	sourceVersion, sourceLocator := "version-date-only", "news-date-only"
	fingerprint := strings.Repeat("d", 64)
	evidence := []researchapp.EvidenceRecord{{
		EvidenceID: "ev-date-only",
		EvidenceDraft: researchapp.EvidenceDraft{
			SubjectRefs: []string{"600036.SH"},
			SourceOwner: "news", SourceRef: "source:date-only",
			SourceVersion: &sourceVersion, SourceLocator: &sourceLocator,
			ContentLevel: "summary", PublishedDate: publishedDate,
			SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour),
			QualityStatus: "valid", Limitations: []string{},
		},
		ContentFingerprint: fingerprint,
	}}
	contents := []EvidenceContent{{
		EvidenceID: "ev-date-only", NewsID: sourceLocator, VersionID: sourceVersion,
		SourceRef: "source:date-only", NewsContentFingerprint: fingerprint,
		Title: "仅日期发布时间新闻", ContentLevel: "summary",
		ContentExcerpt: "这条新闻只提供发布日期，没有具体时刻。",
		PublishedDate:  publishedDate, SystemAsOf: asOf,
		SystemObservedAt: asOf.Add(2 * time.Hour), QualityStatus: "valid",
	}}

	input, err := explanationInput(
		projectionRequest(), researchapp.ResearchContext{ContextID: "ctx-date-only"},
		evidence, contents, []resultvalidation.QuantResultEnvelope{{
			ResultID: "quant-date-only", ResultType: "indicator", Scope: "stock",
			SecurityID: "600036.SH", SystemAsOf: asOf, TradeDate: "2026-12-03",
			QualityStatus: "valid", ResultStatus: "completed",
		}}, nil, researchapp.ReportConclusion{},
	)
	if err != nil {
		t.Fatalf("date-only News should be accepted after Shanghai day end: %v", err)
	}
	if !strings.Contains(input, "发布时间："+publishedDate+"（仅日期，未提供具体时刻）") {
		t.Fatalf("report input must preserve date-only publication precision: %s", input)
	}
	if strings.Contains(input, publishedDate+" 00:00:00") {
		t.Fatalf("report input must not fabricate a midnight publication time: %s", input)
	}
	if !strings.Contains(input, "无法确认盘中发布时间") {
		t.Fatalf("same-day date-only News must not be described as intraday-known: %s", input)
	}
}

func TestExplanationInputUsesNaturalLanguageAndPreservesEvidenceIdentity(t *testing.T) {
	asOf := projectionRequest().SystemAsOf
	sourceVersion, sourceLocator := "version:1", "news:1"
	excerpt := "公司披露了最新经营数据，收入同比增长。"
	publishedAt := asOf.Add(-2 * time.Hour)
	evidence := []researchapp.EvidenceRecord{{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{
		SubjectRefs: []string{"600519.SH"}, SourceOwner: "news", SourceRef: "source:1",
		DiscoveryProvider: stringPtr("brave"), PublisherName: stringPtr("贵州茅台"), PublisherDomain: stringPtr("www.sse.com.cn"),
		SourceVersion: &sourceVersion, SourceLocator: &sourceLocator, ContentLevel: "summary", PublishedAt: &publishedAt, SystemAsOf: asOf,
		SystemObservedAt: asOf.Add(2 * time.Hour), QualityStatus: "valid", Limitations: []string{},
	}}}
	evidence[0].ContentFingerprint = strings.Repeat("a", 64)
	contents := []EvidenceContent{{EvidenceID: "ev-1", NewsID: "news:1", VersionID: "version:1", SourceRef: "source:1",
		DiscoveryProvider: "brave", PublisherName: "贵州茅台", PublisherDomain: "www.sse.com.cn",
		NewsContentFingerprint: evidence[0].ContentFingerprint, ContentLevel: "summary", ContentExcerpt: excerpt,
		PublishedAt: &publishedAt, SystemObservedAt: asOf.Add(2 * time.Hour), SystemAsOf: asOf, QualityStatus: "valid"}}
	quant := []resultvalidation.QuantResultEnvelope{{ResultID: "quant-1", ResultType: "indicator", Scope: "stock", SecurityID: "600519.SH",
		SystemAsOf: asOf, TradeDate: "2026-12-03", Period: "20d", QualityStatus: "valid", ResultStatus: "completed",
		Payload: json.RawMessage("{\"sma20\":123.45,\"metrics\":[{\"metric_code\":\"momentum_5d\",\"value\":\"0.12\",\"unit\":\"ratio\",\"period\":\"5d\",\"metric_status\":\"available\"}]}")}}
	factorResult := quant[0]
	factorResult.ResultID = "quant-2"
	factorResult.ResultType = "factor"
	quant = append(quant, factorResult)
	input, err := explanationInput(projectionRequest(), researchapp.ResearchContext{ContextID: "ctx-1"}, evidence, contents, quant, nil,
		researchapp.ReportConclusion{Text: "规则结论：数据存在限制。", Actionability: "research_only", DataStatus: "degraded", DegradeReasons: []string{"news_stage_degraded"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"600519.SH", "2026-12-03", "分析截止时间", "新闻证据", "证据编号", "ev-1", "新闻编号", "news:1",
		"贵州茅台", "公司披露了最新经营数据", "发布时间：2026-12-04 22:00:00 UTC", "内容级别均为摘要级", "质量状态均为有效", "候选关联", "发布时间", "量化观察", "5日动量", "20日均线 123.45",
		"风险评估", "没有有效的权威 Risk 结论", "规则结论：数据存在限制", "仅供研究，不构成可执行交易结论", "新闻检索阶段部分降级"} {
		if !strings.Contains(input, expected) {
			t.Fatalf("model input missing %q: %s", expected, input)
		}
	}
	if strings.Count(input, "5日动量") != 1 || strings.Count(input, "20日均线") != 1 {
		t.Fatalf("identical metrics from different Quant result types must appear once: %s", input)
	}
	if json.Valid([]byte(input)) {
		t.Fatalf("model input should be natural-language text, not JSON: %s", input)
	}
	for _, forbidden := range []string{"来源摘录陈述", "新闻记录总数", "独立内容指纹组数", "缺少内容指纹的记录数", "发现渠道", "发布域名", "sma20", "claim-1", "经营数据出现改善"} {
		if strings.Contains(input, forbidden) {
			t.Fatalf("redundant or internal content %q was sent to the model: %s", forbidden, input)
		}
	}
	if _, err := explanationInput(projectionRequest(), researchapp.ResearchContext{ContextID: "ctx-1"}, evidence,
		[]EvidenceContent{{EvidenceID: "ev-1", NewsID: "news:other", VersionID: "version:1", SourceRef: "source:1",
			NewsContentFingerprint: evidence[0].ContentFingerprint, ContentLevel: "summary", ContentExcerpt: excerpt,
			PublishedAt: evidence[0].PublishedAt, SystemObservedAt: asOf.Add(-time.Hour), SystemAsOf: asOf}}, quant, nil, researchapp.ReportConclusion{}); err == nil {
		t.Fatal("content from a different News identity must not be sent to the model")
	}
}

func TestExplanationInputPreservesRiskRejectConstraint(t *testing.T) {
	asOf := projectionRequest().SystemAsOf
	decision := quantrisk.Decision{
		DecisionID:     "risk-decision-1",
		Status:         quantrisk.DecisionReject,
		RuleSetVersion: "qnt-risk-tradability/1.0.0",
		EvaluatedAt:    asOf.Format(time.RFC3339Nano),
		SystemAsOf:     asOf.Format(time.RFC3339Nano),
		Reasons: []quantrisk.Reason{{
			Code:         "tradability_unverified",
			Severity:     quantrisk.SeverityBlock,
			Status:       quantrisk.ReasonTriggered,
			SafeMessage:  "可交易性硬门禁已触发",
			EvidenceRefs: []string{},
		}},
		InputRefs: []string{"snapshot-risk"},
	}
	payload, err := quantresult.NewRiskPayload(decision)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	risk := resultvalidation.QuantResultEnvelope{
		SchemaVersion:        resultvalidation.DefaultQuantEnvelopeSchemaVersion,
		PayloadSchemaVersion: "1.0.0",
		ResultID:             "quant_result:sha256:" + strings.Repeat("c", 64),
		ResultType:           "risk",
		Scope:                "stock",
		SecurityID:           "600519.SH",
		SystemAsOf:           asOf,
		TradeDate:            "2026-12-03",
		Period:               "1d",
		AlgorithmVersion:     "risk.v1",
		ParameterFingerprint: "sha256:risk-parameters",
		InputSnapshotRefs:    []string{"snapshot-risk"},
		QualityStatus:        "valid",
		ResultStatus:         "rejected",
		AuthorizationRef:     "authorization-risk",
		Payload:              raw,
	}
	input, err := explanationInput(projectionRequest(), researchapp.ResearchContext{}, nil, nil,
		[]resultvalidation.QuantResultEnvelope{risk}, nil, researchapp.ReportConclusion{
			Actionability: "research_only",
			DataStatus:    "degraded",
		})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"拒绝（Reject）",
		"可交易性硬门禁已触发",
		"可交易性尚未验证",
		"该风险结论具有约束性",
		"不得给出可操作交易结论",
	} {
		if !strings.Contains(input, expected) {
			t.Fatalf("Risk reject constraint missing %q: %s", expected, input)
		}
	}
}

func TestExplanationInputDeduplicatesExactContentFingerprints(t *testing.T) {
	asOf := projectionRequest().SystemAsOf
	publishedAt := asOf.Add(-time.Hour)
	makeEvidence := func(id, newsID, version, source string) researchapp.EvidenceRecord {
		locator, sourceVersion := newsID, version
		record := researchapp.EvidenceRecord{EvidenceID: id, EvidenceDraft: researchapp.EvidenceDraft{
			SourceOwner: "news", SourceRef: source, SourceVersion: &sourceVersion, SourceLocator: &locator,
			ContentLevel: "summary", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour), QualityStatus: "valid",
		}}
		record.ContentFingerprint = strings.Repeat("b", 64)
		return record
	}
	evidence := []researchapp.EvidenceRecord{makeEvidence("ev-1", "news-1", "v1", "source-1"), makeEvidence("ev-2", "news-2", "v2", "source-2")}
	contents := []EvidenceContent{
		{EvidenceID: "ev-1", NewsID: "news-1", VersionID: "v1", SourceRef: "source-1", NewsContentFingerprint: evidence[0].ContentFingerprint,
			Title: "同一公告", ContentLevel: "summary", ContentExcerpt: "完全相同的新闻摘要。", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour)},
		{EvidenceID: "ev-2", NewsID: "news-2", VersionID: "v2", SourceRef: "source-2", NewsContentFingerprint: evidence[1].ContentFingerprint,
			Title: "同一公告", ContentLevel: "summary", ContentExcerpt: "完全相同的新闻摘要。", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour)},
	}
	input, err := explanationInput(projectionRequest(), researchapp.ResearchContext{}, evidence, contents, nil, nil, researchapp.ReportConclusion{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(input, "完全相同的新闻摘要") != 1 {
		t.Fatalf("identical content should be described once: %s", input)
	}
	for _, id := range []string{"ev-1", "ev-2", "news-1", "news-2", "相同内容指纹"} {
		if !strings.Contains(input, id) {
			t.Fatalf("deduplication lost traceability marker %q: %s", id, input)
		}
	}
}

func TestExplanationInputMarksIdenticalExcerptsAsNonIndependent(t *testing.T) {
	asOf := projectionRequest().SystemAsOf
	publishedAt := asOf.Add(-time.Hour)
	makeEvidence := func(id, newsID, fingerprint string) researchapp.EvidenceRecord {
		version, locator := "version-"+id, newsID
		record := researchapp.EvidenceRecord{EvidenceID: id, EvidenceDraft: researchapp.EvidenceDraft{
			SourceOwner: "news", SourceRef: "source-" + id, SourceVersion: &version, SourceLocator: &locator,
			ContentLevel: "summary", PublishedAt: &publishedAt, SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour), QualityStatus: "unknown",
		}}
		record.ContentFingerprint = fingerprint
		return record
	}
	first := makeEvidence("ev-a", "news-a", strings.Repeat("a", 64))
	second := makeEvidence("ev-b", "news-b", strings.Repeat("b", 64))
	makeContent := func(record researchapp.EvidenceRecord, newsID string) EvidenceContent {
		return EvidenceContent{
			EvidenceID: record.EvidenceID, NewsID: newsID, VersionID: *record.SourceVersion,
			SourceRef: record.SourceRef, NewsContentFingerprint: record.ContentFingerprint,
			Title: "不同转载标题", ContentLevel: "summary", ContentExcerpt: "完全相同的摘要文本。", PublishedAt: &publishedAt,
			SystemAsOf: asOf, SystemObservedAt: asOf.Add(2 * time.Hour), QualityStatus: "unknown",
		}
	}
	input, err := explanationInput(projectionRequest(), researchapp.ResearchContext{}, []researchapp.EvidenceRecord{first, second},
		[]EvidenceContent{makeContent(first, "news-a"), makeContent(second, "news-b")}, nil, nil, researchapp.ReportConclusion{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(input, "该摘要文本与其他新闻记录完全一致") != 2 {
		t.Fatalf("identical excerpts with distinct content fingerprints must be marked as non-independent: %s", input)
	}
	for _, id := range []string{"ev-a", "ev-b", "news-a", "news-b"} {
		if !strings.Contains(input, id) {
			t.Fatalf("suspected repost marker lost identity %q: %s", id, input)
		}
	}
}

func TestGenerateExplanationRecordsEveryState(t *testing.T) {
	ctx := context.Background()
	request := projectionRequest()
	publishedAt := request.SystemAsOf.Add(-time.Hour)
	base := []researchapp.EvidenceRecord{{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{
		SourceOwner: "news", SourceRef: "news:1", ContentLevel: "summary",
		PublishedAt: &publishedAt, SystemAsOf: request.SystemAsOf,
		SystemObservedAt: request.SystemAsOf.Add(time.Hour),
	}}}
	quant := []resultvalidation.QuantResultEnvelope{{ResultID: "q1"}}
	researchContext := researchapp.ResearchContext{ContextID: "ctx-1"}

	projector, _ := NewProjector(validDeps())
	if response, status := projector.generateExplanation(ctx, request, researchContext, base, nil, quant, nil, researchapp.ReportConclusion{}); response != nil ||
		status != ExplanationStatusUnconfigured {
		t.Fatalf("model-less projector must report unconfigured, got %v/%s", response, status)
	}

	failing := validDeps()
	failing.Model = &modelStub{err: errors.New("gateway down")}
	failing.ModelProviderID = "provider-1"
	failing.ModelID = "model-1"
	failing.MaxOutputTokens = 128
	projector, _ = NewProjector(failing)
	if response, status := projector.generateExplanation(ctx, request, researchContext, base, nil, quant, nil, researchapp.ReportConclusion{}); response != nil ||
		status != ExplanationStatusFailed {
		t.Fatalf("failed model must be recorded without blocking, got %v/%s", response, status)
	}

	incomplete := validDeps()
	incomplete.Model = &modelStub{response: llm.ModelResponse{Status: llm.ResponseCompleted, OutputText: "text"}}
	incomplete.ModelProviderID = "provider-1"
	incomplete.ModelID = "model-1"
	incomplete.MaxOutputTokens = 128
	projector, _ = NewProjector(incomplete)
	response, status := projector.generateExplanation(ctx, request, researchContext, base, nil, quant, nil, researchapp.ReportConclusion{})
	if response == nil || status != ExplanationStatusComplete {
		t.Fatalf("missing model identity metadata must not invalidate a completed explanation: %v/%s", response, status)
	}
	if response.ProviderID != "" || response.ModelRequested != "" || response.ModelActual != "" ||
		response.ModelVersion != "" || response.ResponseID != "" {
		t.Fatalf("test response unexpectedly contains model identity metadata: %+v", response)
	}

	complete := validDeps()
	// model_actual and model_version are optional in ModelResponse; a completed
	// response with valid required identity and text remains a successful explanation.
	model := &modelStub{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, OutputText: "非权威解释", ProviderID: "p",
		ModelRequested: "m", ResponseID: "resp-1",
	}}
	complete.Model = model
	complete.ModelProviderID = "provider-1"
	complete.ModelID = "model-1"
	complete.MaxOutputTokens = 256
	projector, _ = NewProjector(complete)
	response, status = projector.generateExplanation(ctx, request, researchContext, base, nil, quant, nil, researchapp.ReportConclusion{})
	if status != ExplanationStatusComplete || response == nil {
		t.Fatalf("complete model must produce an explanation, got %v/%s", response, status)
	}
	if model.calls != 1 || model.lastReq.ProviderID != "provider-1" || model.lastReq.CorrelationID != request.RunRef ||
		!model.lastReq.SystemAsOf.Equal(request.SystemAsOf) || model.lastReq.RequestID != "req_model_request" ||
		!model.lastReq.DeadlineAt.Equal(request.DeadlineAt) {
		t.Fatalf("model call is not bound to the Run or repeated: %+v", model.lastReq)
	}
}

func TestGenerateExplanationUsesConfiguredTimeout(t *testing.T) {
	deps := validDeps()
	model := &modelStub{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, OutputText: "非权威解释", ProviderID: "p",
		ModelRequested: "m", ModelActual: "m", ModelVersion: "v1", ResponseID: "resp-1",
	}}
	deps.Model = model
	deps.ModelProviderID = "provider-1"
	deps.ModelID = "model-1"
	deps.MaxOutputTokens = 128
	deps.ModelTimeout = 30 * time.Minute
	projector, err := NewProjector(deps)
	if err != nil {
		t.Fatal(err)
	}
	request := projectionRequest()
	request.DeadlineAt = time.Now().UTC().Add(2 * time.Hour)
	started := time.Now().UTC()
	_, status := projector.generateExplanation(context.Background(), request,
		researchapp.ResearchContext{}, nil, nil, nil, nil, researchapp.ReportConclusion{})
	if status != ExplanationStatusComplete {
		t.Fatalf("explanation status = %s, want complete", status)
	}
	remaining := model.lastReq.DeadlineAt.Sub(started)
	if remaining > 30*time.Minute+time.Second || remaining < 29*time.Minute {
		t.Fatalf("model deadline remaining = %s, want approximately 30m", remaining)
	}
}

func TestGenerateExplanationIsBoundedByRemainingRunDeadline(t *testing.T) {
	deps := validDeps()
	model := &modelStub{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, OutputText: "非权威解释", ProviderID: "p",
		ModelRequested: "m", ModelActual: "m", ModelVersion: "v1", ResponseID: "resp-1",
	}}
	deps.Model = model
	deps.ModelProviderID = "provider-1"
	deps.ModelID = "model-1"
	deps.MaxOutputTokens = 128
	deps.ModelTimeout = 60 * time.Minute
	projector, err := NewProjector(deps)
	if err != nil {
		t.Fatal(err)
	}
	request := projectionRequest()
	request.DeadlineAt = time.Now().UTC().Add(10 * time.Minute)
	started := time.Now().UTC()
	_, status := projector.generateExplanation(context.Background(), request,
		researchapp.ResearchContext{}, nil, nil, nil, nil, researchapp.ReportConclusion{})
	if status != ExplanationStatusComplete {
		t.Fatalf("explanation status = %s, want complete", status)
	}
	remaining := model.lastReq.DeadlineAt.Sub(started)
	if remaining > 10*time.Minute+time.Second || remaining < 9*time.Minute {
		t.Fatalf("model deadline remaining = %s, want approximately 10m from remaining Run budget", remaining)
	}
}

func TestBuildNewsConclusionsSkipsEvidenceWithoutSourceContent(t *testing.T) {
	deps := validDeps()
	projector, _ := NewProjector(deps)
	claims, refs, reasons, err := projector.buildNewsConclusions(context.Background(), projectionRequest(),
		[]researchapp.EvidenceRecord{{EvidenceID: "ev-meta", EvidenceDraft: researchapp.EvidenceDraft{SourceRef: "news:meta"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 0 || len(refs) != 0 || deps.NewsConclusions.(*newsConclusionStub).calls != 0 {
		t.Fatalf("metadata-only Evidence must not become a Claim: claims=%v refs=%v", claims, refs)
	}
	if !slices.Contains(reasons, "news_evidence_content_unavailable") {
		t.Fatalf("missing content must be visible: %v", reasons)
	}
}

func TestQuantHighlightsExplainsTrendMetrics(t *testing.T) {
	payload := json.RawMessage(`{"direction":"bearish","period":"20d","evidence_metrics":[
		{"metric_code":"ma20_distance","value":"-0.1511","unit":"ratio","period":"20d","metric_status":"available"},
		{"metric_code":"momentum_5d","value":"-0.0499","unit":"ratio","period":"5d","metric_status":"available"},
		{"metric_code":"momentum_20d","value":"-0.1511","unit":"ratio","period":"20d","metric_status":"available"},
		{"metric_code":"momentum_60d","value":"-0.4325","unit":"ratio","period":"60d","metric_status":"available"}
	]}`)
	got := strings.Join(quantHighlights(resultvalidation.QuantResultEnvelope{ResultType: "trend", Payload: payload}), "；")
	for _, want := range []string{"趋势偏弱（20d）", "20日均线偏离（20d） -15.11%", "5日动量（5d） -4.99%", "60日动量（60d） -43.25%"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestProjectQuantDetailsKeepsSecurityAndPeriod(t *testing.T) {
	items := projectQuantDetails([]resultvalidation.QuantResultEnvelope{{
		ResultID: "quant-1", ResultType: "trend", SecurityID: "600519.SH",
		TradeDate: "2026-12-03", Period: "20d", Payload: json.RawMessage(`{}`),
	}})
	if len(items) != 1 || items[0].SecurityID != "600519.SH" || items[0].Period != "20d" {
		t.Fatalf("quant identity and period were lost: %+v", items)
	}
}

func TestBuildQuantStepsIncludesIndependentMissingStageOutcomes(t *testing.T) {
	projector, err := NewProjector(validDeps())
	if err != nil {
		t.Fatal(err)
	}
	steps, err := projector.buildQuantSteps(context.Background(), nil, projectionRequest().SystemAsOf,
		map[string]string{
			"quant.sma20": "failed", "quant.factor": "blocked",
			"quant.trend": "timed_out", "quant.risk": "failed",
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 4 {
		t.Fatalf("missing independent Quant outcomes = %d, want 4: %+v", len(steps), steps)
	}
	for _, step := range steps {
		if step.Usable || step.Status == "succeeded" {
			t.Fatalf("missing Stage was presented as usable: %+v", step)
		}
	}
	_, err = projector.buildQuantSteps(context.Background(), nil, projectionRequest().SystemAsOf,
		map[string]string{
			"quant.sma20": "succeeded", "quant.factor": "failed",
			"quant.trend": "failed", "quant.risk": "failed",
		}, nil)
	if !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("succeeded Stage without its Envelope must fail closed, got %v", err)
	}
}

func TestAuthoritativeQuantResultsExcludesNonSuccessfulStages(t *testing.T) {
	projector, err := NewProjector(validDeps())
	if err != nil {
		t.Fatal(err)
	}
	results := []resultvalidation.QuantResultEnvelope{
		{ResultType: "indicator", Payload: json.RawMessage("{")},
		{ResultType: "factor", Payload: json.RawMessage("{}")},
		{ResultType: "trend", Payload: json.RawMessage("{}")},
		{ResultType: "risk", Payload: json.RawMessage("{}")},
	}
	filtered, err := projector.authoritativeQuantResults(results, map[string]string{
		"quant.sma20": "failed", "quant.factor": "blocked",
		"quant.trend": "succeeded", "quant.risk": "degraded",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 2 || filtered[0].ResultType != "trend" || filtered[1].ResultType != "risk" {
		t.Fatalf("non-successful Stage results leaked into report consumers: %+v", filtered)
	}
	if _, err := projector.authoritativeQuantResults(results[:1], map[string]string{"quant.sma20": "succeeded"}, nil); err != nil {
		t.Fatalf("successful Stage result should remain available for strict Envelope validation: %v", err)
	}
}

func TestBuildQuantStepsIgnoresDiagnosticEnvelopeFromFailedStage(t *testing.T) {
	deps := validDeps()
	rules := resultvalidation.NewRegistry()
	if err := rules.Register("trend", "1.0.0", resultvalidation.PayloadValidatorFunc(func(json.RawMessage) error { return nil })); err != nil {
		t.Fatal(err)
	}
	deps.QuantRules = rules
	projector, err := NewProjector(deps)
	if err != nil {
		t.Fatal(err)
	}
	asOf := projectionRequest().SystemAsOf
	// A malformed diagnostic Envelope from a failed optional Stage is not an authoritative result.
	diagnostic := resultvalidation.QuantResultEnvelope{ResultType: "indicator", Payload: json.RawMessage("{")}
	validTrend := resultvalidation.QuantResultEnvelope{
		SchemaVersion:        resultvalidation.DefaultQuantEnvelopeSchemaVersion,
		PayloadSchemaVersion: "1.0.0", ResultID: "quant_result:sha256:" + strings.Repeat("b", 64),
		ResultType: "trend", Scope: "stock", SecurityID: "600519.SH", SystemAsOf: asOf,
		TradeDate: "2026-12-05", Period: "20d", AlgorithmVersion: "trend.v1",
		ParameterFingerprint: "sha256:parameters", InputSnapshotRefs: []string{"snapshot-1"},
		QualityStatus: "valid", ResultStatus: "completed", AuthorizationRef: "auth-1", Payload: json.RawMessage("{}"),
	}
	steps, err := projector.buildQuantSteps(context.Background(), []resultvalidation.QuantResultEnvelope{diagnostic, validTrend},
		asOf,
		map[string]string{
			"quant.sma20": "failed", "quant.factor": "failed",
			"quant.trend": "succeeded", "quant.risk": "failed",
		}, nil)
	if err != nil {
		t.Fatalf("failed Stage diagnostic data must not block independent results: %v", err)
	}
	foundTrend, foundFailedSMA := false, false
	for _, step := range steps {
		switch step.StageCode {
		case "trend":
			foundTrend = step.Status == "succeeded" && step.Usable
		case "indicator":
			foundFailedSMA = step.Status == "failed" && !step.Usable
		}
	}
	if !foundTrend || !foundFailedSMA {
		t.Fatalf("independent successful result or failed-stage status was lost: %+v", steps)
	}
}

func TestBuildQuantStepsUsesQuantOwnedResultTypeMapping(t *testing.T) {
	deps := validDeps()
	rules := resultvalidation.NewRegistry()
	if err := rules.Register("indicator", "1.0.0", resultvalidation.PayloadValidatorFunc(func(json.RawMessage) error {
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	deps.QuantRules = rules
	projector, err := NewProjector(deps)
	if err != nil {
		t.Fatal(err)
	}
	asOf := projectionRequest().SystemAsOf
	result := resultvalidation.QuantResultEnvelope{
		SchemaVersion:        resultvalidation.DefaultQuantEnvelopeSchemaVersion,
		PayloadSchemaVersion: "1.0.0", ResultID: "quant_result:sha256:" + strings.Repeat("a", 64),
		ResultType: "indicator", Scope: "stock", SecurityID: "600519.SH", SystemAsOf: asOf,
		TradeDate: "2026-12-05", Period: "20d", AlgorithmVersion: "indicator.v1",
		ParameterFingerprint: "sha256:parameters", InputSnapshotRefs: []string{"snapshot-1"},
		QualityStatus: "valid", ResultStatus: "completed", AuthorizationRef: "auth-1", Payload: json.RawMessage(`{}`),
	}
	steps, err := projector.buildQuantSteps(context.Background(), []resultvalidation.QuantResultEnvelope{result}, asOf,
		map[string]string{
			"quant.sma20": "failed", "quant.factor": "failed",
			"quant.trend": "failed", "quant.risk": "failed",
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		if step.StageCode == "indicator" {
			if step.Status != "failed" || step.Usable {
				t.Fatalf("Quant-owned indicator result inherited a successful status from its Envelope: %+v", step)
			}
			return
		}
	}
	t.Fatalf("SMA20 Stage mapping to Quant indicator result type was not consumed: %+v", steps)
}

func TestBuildRiskSummaryRequiresExactlyOneAuthoritativeRiskEnvelope(t *testing.T) {
	summary, err := buildRiskSummary([]resultvalidation.QuantResultEnvelope{{ResultType: "trend"}})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Present {
		t.Fatalf("missing risk must be reported as absent: %+v", summary)
	}

	if _, err := buildRiskSummary([]resultvalidation.QuantResultEnvelope{
		{ResultType: "risk"}, {ResultType: "risk"},
	}); !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("multiple risk envelopes must fail closed, got %v", err)
	}

	if _, err := buildRiskSummary([]resultvalidation.QuantResultEnvelope{{
		ResultType:           "risk",
		PayloadSchemaVersion: "1.0.0",
		Payload:              []byte(`{}`),
	}}); !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("invalid risk payload must fail closed, got %v", err)
	}
}

func TestProjectRunResultRequiresRiskStageForCompleteReport(t *testing.T) {
	projector, err := NewProjector(validDeps())
	if err != nil {
		t.Fatal(err)
	}
	for _, outcome := range []string{"failed", "skipped", "blocked", "timed_out", "cancelled"} {
		t.Run(outcome, func(t *testing.T) {
			request := projectionRequest()
			request.StageOutcomes["quant.risk"] = outcome
			if _, err := projector.ProjectRunResult(context.Background(), request); !errors.Is(err, ErrReportNotAvailable) {
				t.Fatalf("Risk Stage outcome %q must not produce a complete report, got %v", outcome, err)
			}
		})
	}
	request := projectionRequest()
	request.ExcludedStageCodes = []string{"quant.risk"}
	if _, err := projector.ProjectRunResult(context.Background(), request); !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("excluded Risk Stage must not produce a complete report, got %v", err)
	}
}

func TestProjectRunResultAllowsNoNewsWhenQuantAndRiskAreAvailable(t *testing.T) {
	asOf := projectionRequest().SystemAsOf
	riskDecision := quantrisk.Decision{
		DecisionID: "risk-decision-1", Status: quantrisk.DecisionReject,
		RuleSetVersion: "qnt-risk-tradability/1.0.0",
		EvaluatedAt:    asOf.Add(time.Minute).Format(time.RFC3339Nano),
		SystemAsOf:     asOf.Format(time.RFC3339Nano),
		Reasons: []quantrisk.Reason{{
			Code: "tradability_unverified", Severity: quantrisk.SeverityBlock,
			Status: quantrisk.ReasonTriggered, SafeMessage: "可交易性硬门禁已触发",
			EvidenceRefs: []string{},
		}},
		// 无任何事实快照时，Risk 仍必须保留明确的拒绝结论。
		InputRefs: []string{},
	}
	riskPayload, err := quantresult.NewRiskPayload(riskDecision)
	if err != nil {
		t.Fatal(err)
	}
	riskRaw, err := json.Marshal(riskPayload)
	if err != nil {
		t.Fatal(err)
	}
	trendRaw := json.RawMessage(`{"trend_code":"price_trend","direction":"unknown","phase":"emerging","strength":null,"period":"20d","evidence_metrics":[],"conflict_refs":[],"quality_status":"valid","system_as_of":"2026-12-05T00:00:00Z","algorithm_version":"trend-algorithm.v1"}`)
	envelope := func(resultType, resultID, payloadVersion, period string, refs []string, payload json.RawMessage) resultvalidation.QuantResultEnvelope {
		return resultvalidation.QuantResultEnvelope{
			SchemaVersion:        resultvalidation.DefaultQuantEnvelopeSchemaVersion,
			PayloadSchemaVersion: payloadVersion, ResultID: resultID, ResultType: resultType,
			Scope: "stock", SecurityID: "600519.SH", SystemAsOf: asOf,
			TradeDate: "2026-12-05", Period: period, AlgorithmVersion: "trend-algorithm.v1",
			ParameterFingerprint: "sha256:parameter-fingerprint",
			InputSnapshotRefs:    refs, QualityStatus: "valid", ResultStatus: func() string {
				if resultType == "risk" {
					return "rejected"
				}
				return "completed"
			}(),
			AuthorizationRef: "authorization-" + resultType, Payload: payload,
		}
	}
	quantRegistry, err := resultvalidation.NewQuantOwnerPayloadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	deps := validDeps()
	deps.QuantResults = &quantSourceStub{results: []resultvalidation.QuantResultEnvelope{
		// Failed optional stages may leave malformed diagnostic Envelopes. They
		// must be filtered before validation and never reach report consumers.
		{ResultType: "indicator", Payload: json.RawMessage("{")},
		{ResultType: "factor", Payload: json.RawMessage("{")},
		envelope("trend", "quant_result:sha256:"+strings.Repeat("a", 64), "1.0.0", "20d", []string{"snapshot-trend"}, trendRaw),
		envelope("risk", "quant_result:sha256:"+strings.Repeat("b", 64), "1.0.0", "1d", []string{}, riskRaw),
	}}
	deps.QuantRules = quantRegistry
	model := &modelStub{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, ProviderID: "provider-1",
		ModelRequested: "model-1", ModelActual: "model-1", ModelVersion: "v1",
		ResponseID: "response-1", OutputText: "仅作解释的报告文本",
		// Composer 会再次核对模型响应的研究时点，不能只在请求中传入 SystemAsOf。
		SystemAsOf: asOf,
	}}
	deps.Model = model
	deps.ModelProviderID = "provider-1"
	deps.ModelID = "model-1"
	deps.MaxOutputTokens = 1024
	deps.Evidence = &evidenceSourceStub{
		records:        []researchapp.EvidenceRecord{},
		degradeReasons: []string{"news_evidence_not_pit_visible"},
	}
	deps.Context = &contextWriterStub{}
	deps.ReportConclusion = &reportConclusionStub{value: researchapp.ReportConclusion{
		Text: "量化结果可用，暂无新闻证据。", Actionability: "research_only",
		DataStatus: "degraded", DegradeReasons: []string{"news_conclusions_missing"},
		NewsConclusionRefs: []string{}, GeneratorVersion: researchapp.ReportConclusionRuleSet,
	}}
	projector, err := NewProjector(deps)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := projector.ProjectRunResult(context.Background(), projectionRequest())
	if err != nil {
		t.Fatalf("Quant + Risk should still produce a degraded report without news: %v", err)
	}
	if projection == nil || projection.ResultRef != "run-1" {
		t.Fatalf("expected a persisted report projection, got %+v", projection)
	}
	if model.calls != 1 {
		t.Fatalf("an explicitly rejected Risk with empty input refs must reach LLM exactly once, got %d calls", model.calls)
	}
	if risk := deps.ReportConclusion.(*reportConclusionStub).lastCmd.Risk; !risk.Present || risk.Status != "reject" {
		t.Fatalf("the authoritative Risk rejection must remain unchanged in the report conclusion: %+v", risk)
	}
	if deps.Context.(*contextWriterStub).lastCmd.QualitySummary.MissingOptionalCount != 1 ||
		len(deps.Context.(*contextWriterStub).lastCmd.IncludedSections) != 0 ||
		len(deps.Context.(*contextWriterStub).lastCmd.OmittedSections) != 1 {
		t.Fatalf("missing news must be represented as an omitted optional context section: %+v", deps.Context.(*contextWriterStub).lastCmd)
	}
	if deps.ReportConclusion.(*reportConclusionStub).lastCmd.NewsConclusionRefs == nil ||
		len(deps.ReportConclusion.(*reportConclusionStub).lastCmd.NewsConclusionRefs) != 0 {
		t.Fatalf("report conclusion must receive an empty, non-null news reference list: %+v", deps.ReportConclusion.(*reportConclusionStub).lastCmd)
	}
	if !slices.Contains(deps.ReportConclusion.(*reportConclusionStub).lastCmd.DegradeReasons, "news_evidence_not_pit_visible") {
		t.Fatalf("PIT-invisible News must be recorded as an explicit report degradation: %+v", deps.ReportConclusion.(*reportConclusionStub).lastCmd.DegradeReasons)
	}
	quantSteps := deps.ReportConclusion.(*reportConclusionStub).lastCmd.QuantSteps
	if len(quantSteps) != 4 {
		t.Fatalf("report conclusion must receive all independent Quant outcomes, got %+v", quantSteps)
	}
	for _, step := range quantSteps {
		if (step.StageCode == "indicator" || step.StageCode == "factor") && (step.Status != "failed" || step.Usable) {
			t.Fatalf("failed optional diagnostic result leaked as usable: %+v", step)
		}
	}

	// 同一条完整报告链路还要证明：Risk 决策为 pass 却没有事实引用时，不能调用 LLM。
	t.Run("risk pass without input refs is rejected before LLM", func(t *testing.T) {
		passingDecision := riskDecision
		passingDecision.Status = quantrisk.DecisionPass
		passingDecision.Reasons = []quantrisk.Reason{{
			Code: "tradability_verified", Severity: quantrisk.SeverityBlock,
			Status: quantrisk.ReasonNotTriggered, SafeMessage: "可交易性硬门禁未触发",
			EvidenceRefs: []string{},
		}}
		// 这里特意保留空 InputRefs，确保测试验证的是“无事实的 Risk pass”，
		// 而不是只修改 Envelope 生命周期状态、实际仍使用 reject Payload。
		passingDecision.InputRefs = []string{}
		passingPayload, err := quantresult.NewRiskPayload(passingDecision)
		if err != nil {
			t.Fatal(err)
		}
		passingRaw, err := json.Marshal(passingPayload)
		if err != nil {
			t.Fatal(err)
		}

		results := append([]resultvalidation.QuantResultEnvelope{}, deps.QuantResults.(*quantSourceStub).results...)
		for i := range results {
			if results[i].ResultType == "risk" {
				results[i].ResultStatus = "completed"
				results[i].InputSnapshotRefs = []string{}
				results[i].Payload = passingRaw
			}
		}
		negativeDeps := deps
		negativeDeps.QuantResults = &quantSourceStub{results: results}
		negativeModel := &modelStub{response: model.response}
		negativeDeps.Model = negativeModel
		projector, err := NewProjector(negativeDeps)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := projector.ProjectRunResult(context.Background(), projectionRequest()); !errors.Is(err, ErrReportNotAvailable) {
			t.Fatalf("Risk pass without input refs must not produce a report, got %v", err)
		}
		if negativeModel.calls != 0 {
			t.Fatalf("invalid Risk must be rejected before LLM, got %d calls", negativeModel.calls)
		}
	})

	// 即使引用齐全，Risk Envelope 的状态也必须与权威 Decision 一致。
	t.Run("risk status mismatch is rejected before LLM", func(t *testing.T) {
		passingDecision := riskDecision
		passingDecision.Status = quantrisk.DecisionPass
		passingDecision.Reasons = []quantrisk.Reason{{
			Code: "tradability_verified", Severity: quantrisk.SeverityBlock,
			Status: quantrisk.ReasonNotTriggered, SafeMessage: "可交易性硬门禁未触发",
			EvidenceRefs: []string{},
		}}
		passingDecision.InputRefs = []string{"snapshot-risk"}
		passingPayload, err := quantresult.NewRiskPayload(passingDecision)
		if err != nil {
			t.Fatal(err)
		}
		passingRaw, err := json.Marshal(passingPayload)
		if err != nil {
			t.Fatal(err)
		}
		results := append([]resultvalidation.QuantResultEnvelope{}, deps.QuantResults.(*quantSourceStub).results...)
		for i := range results {
			if results[i].ResultType == "risk" {
				// 保留 rejected 状态，但把 Payload 换成 pass，制造状态与权威决策不一致。
				results[i].InputSnapshotRefs = []string{"snapshot-risk"}
				results[i].Payload = passingRaw
			}
		}
		negativeDeps := deps
		negativeDeps.QuantResults = &quantSourceStub{results: results}
		negativeModel := &modelStub{response: model.response}
		negativeDeps.Model = negativeModel
		projector, err := NewProjector(negativeDeps)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := projector.ProjectRunResult(context.Background(), projectionRequest()); !errors.Is(err, ErrReportNotAvailable) {
			t.Fatalf("Risk Envelope status must match the authoritative Decision, got %v", err)
		}
		if negativeModel.calls != 0 {
			t.Fatalf("mismatched Risk decision must be rejected before LLM, got %d calls", negativeModel.calls)
		}
	})

	// Indicator 不属于 Risk 的窄范围例外；即使其他结果有效，它的空引用也必须阻断报告。
	t.Run("indicator without input refs is rejected before LLM", func(t *testing.T) {
		results := append([]resultvalidation.QuantResultEnvelope{}, deps.QuantResults.(*quantSourceStub).results...)
		indicator := resultvalidation.QuantResultEnvelope{
			SchemaVersion:        resultvalidation.DefaultQuantEnvelopeSchemaVersion,
			PayloadSchemaVersion: "1.0.0",
			ResultID:             "quant_result:sha256:" + strings.Repeat("c", 64),
			ResultType:           "indicator",
			Scope:                "stock",
			SecurityID:           "600519.SH",
			SystemAsOf:           asOf,
			TradeDate:            "2026-12-05",
			Period:               "20d",
			AlgorithmVersion:     "indicator.v1",
			ParameterFingerprint: "sha256:indicator",
			InputSnapshotRefs:    []string{},
			QualityStatus:        "valid",
			ResultStatus:         "completed",
			AuthorizationRef:     "authorization-indicator",
			Payload:              json.RawMessage(`{}`),
		}
		// 替换此前失败 Stage 留下的诊断记录，并把该 Stage 标记为成功，
		// 让它进入正常 Envelope 校验，而不是被 Stage 过滤逻辑提前忽略。
		for i := range results {
			if results[i].ResultType == "indicator" {
				results[i] = indicator
			}
		}
		negativeDeps := deps
		negativeDeps.QuantResults = &quantSourceStub{results: results}
		negativeModel := &modelStub{response: model.response}
		negativeDeps.Model = negativeModel
		projector, err := NewProjector(negativeDeps)
		if err != nil {
			t.Fatal(err)
		}
		request := projectionRequest()
		request.StageOutcomes["quant.sma20"] = "succeeded"
		if _, err := projector.ProjectRunResult(context.Background(), request); !errors.Is(err, ErrReportNotAvailable) {
			t.Fatalf("Indicator without input refs must not produce a report, got %v", err)
		}
		if negativeModel.calls != 0 {
			t.Fatalf("invalid Indicator must be rejected before LLM, got %d calls", negativeModel.calls)
		}
	})
}

func TestProjectNewsItemsIncludesAuthorizedCanonicalURL(t *testing.T) {
	newsID := "news-1"
	records := []researchapp.EvidenceRecord{{
		EvidenceID: "ev-1",
		EvidenceDraft: researchapp.EvidenceDraft{
			SourceOwner: "news", SourceRef: "source-1", SourceLocator: &newsID,
			ContentLevel: "summary",
		},
	}}
	contents := []EvidenceContent{{
		EvidenceID: "ev-1", CanonicalURL: "https://publisher.example/article/1",
		Title: "公告一", PublisherName: "示例来源", PublisherDomain: "publisher.example",
		ContentExcerpt: "公告摘要",
	}}
	items := projectNewsItems(records, contents)
	if len(items) != 1 || items[0].CanonicalURL != "https://publisher.example/article/1" {
		t.Fatalf("authorized canonical URL was not projected: %+v", items)
	}
}

func TestProjectNewsItemsPreservesDateOnlyPublication(t *testing.T) {
	newsID := "news-date-only"
	record := researchapp.EvidenceRecord{
		EvidenceID: "ev-date-only",
		EvidenceDraft: researchapp.EvidenceDraft{
			SourceOwner: "news", SourceRef: "source:date-only",
			SourceLocator: &newsID, ContentLevel: "summary",
			PublishedDate: "2026-12-03", Limitations: []string{},
		},
	}
	items := projectNewsItems([]researchapp.EvidenceRecord{record}, nil)
	if len(items) != 1 {
		t.Fatalf("projected news item count = %d, want 1", len(items))
	}
	if items[0].PublishedAt != nil || items[0].PublishedDate != "2026-12-03" {
		t.Fatalf("date-only publication precision changed: %+v", items[0])
	}
	encoded, err := json.Marshal(items[0])
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["published_at"] != nil || payload["published_date"] != "2026-12-03" {
		t.Fatalf("RunResult JSON must preserve null precise time and date-only value: %s", encoded)
	}
}

func stringPtr(value string) *string { return &value }

// TestBuildQuantStepsReportsQuantResultIdentityWhenValidationFails 验证校验错误能定位到具体结果。
func TestBuildQuantStepsReportsQuantResultIdentityWhenValidationFails(t *testing.T) {
	deps := validDeps()
	deps.QuantRules = resultvalidation.NewRegistry()
	if err := deps.QuantRules.Register("trend", "1.0.0", resultvalidation.PayloadValidatorFunc(func(json.RawMessage) error {
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	projector, err := NewProjector(deps)
	if err != nil {
		t.Fatal(err)
	}
	asOf := projectionRequest().SystemAsOf
	result := resultvalidation.QuantResultEnvelope{
		SchemaVersion:        resultvalidation.DefaultQuantEnvelopeSchemaVersion,
		PayloadSchemaVersion: "1.0.0",
		ResultID:             "quant_result:sha256:" + strings.Repeat("d", 64),
		ResultType:           "trend", Scope: "stock", SecurityID: "600519.SH",
		SystemAsOf: asOf, TradeDate: "2026-12-05", Period: "20d",
		AlgorithmVersion: "trend.v1", ParameterFingerprint: "sha256:parameters",
		InputSnapshotRefs: nil, QualityStatus: "valid", ResultStatus: "completed",
		AuthorizationRef: "authorization-1", Payload: json.RawMessage(`{}`),
	}
	_, err = projector.buildQuantSteps(context.Background(), []resultvalidation.QuantResultEnvelope{result}, asOf,
		map[string]string{"quant.trend": "succeeded"}, nil)
	if err == nil || !strings.Contains(err.Error(), result.ResultID) ||
		!strings.Contains(err.Error(), `type="trend"`) ||
		!strings.Contains(err.Error(), "input_snapshot_refs_nil=true") {
		t.Fatalf("validation error must include result identity and refs state, got %v", err)
	}
}

func TestClassifyNewsDateOnlyDoesNotInventIntradayTime(t *testing.T) {
	tradeDates := []string{"2026-11-05"}
	systemAsOf := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	got := classifyNewsTimePosition(nil, "2026-11-05", tradeDates, systemAsOf)
	if !strings.Contains(got, "无法确认盘中发布时间") {
		t.Fatalf("date-only publication on target date must not be treated as intraday-known, got %q", got)
	}
	got = classifyNewsTimePosition(nil, "2026-11-04", tradeDates, systemAsOf)
	if !strings.Contains(got, "早于目标交易日") {
		t.Fatalf("earlier date-only publication should be classified as prior, got %q", got)
	}
	got = classifyNewsTimePosition(nil, "2026-11-06", tradeDates, systemAsOf)
	if !strings.Contains(got, "事后背景") {
		t.Fatalf("later date-only publication should be classified as background, got %q", got)
	}
}
