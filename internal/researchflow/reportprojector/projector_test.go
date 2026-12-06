package reportprojector

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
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
	records   []researchapp.EvidenceRecord
	err       error
	readCalls int
}

func (s *evidenceSourceStub) ReadEvidenceForRun(context.Context, string) ([]researchapp.EvidenceRecord, error) {
	s.readCalls++
	return s.records, s.err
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
			DegradeReasons: []string{"available_at_unverified"}, NewsConclusionRefs: []string{"clm-1"},
			GeneratorVersion: researchapp.ReportConclusionRuleSet,
		}},
		IDs:        idStub{},
		QuantRules: resultvalidation.NewRegistry(),
		CallerRef:  "service:researchflow",
		Purpose:    "research_analysis",
	}
}

func projectionRequest() application.RunResultProjectionRequest {
	return application.RunResultProjectionRequest{
		RunRef: "run-1", SystemAsOf: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		TemplateRef: "quant.research", TemplateVersion: "2.0.0",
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
		"caller":            func(d *Dependencies) { d.CallerRef = "" },
	} {
		t.Run(name, func(t *testing.T) {
			deps := validDeps()
			mutate(&deps)
			if _, err := NewProjector(deps); !errors.Is(err, ErrProjectorConfig) {
				t.Fatalf("expected ErrProjectorConfig for missing %s, got %v", name, err)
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
	if _, err := projector.ProjectRunResult(context.Background(), projectionRequest()); !errors.Is(err, ErrReportNotAvailable) ||
		!strings.Contains(err.Error(), "missing authoritative inputs") {
		t.Fatalf("expected fail-closed for missing evidence, got %v", err)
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
	if !errors.Is(err, ErrReportNotAvailable) || !strings.Contains(err.Error(), "read evidence") {
		t.Fatalf("expected fail-closed on evidence error, got %v", err)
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
		[]researchapp.EvidenceRecord{{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{SourceRef: "news:1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if writer.createCalls != 1 || writer.getCalls != 1 {
		t.Fatalf("expected context create/read, got %+v", writer)
	}
	if !writer.lastCmd.SystemAsOf.Equal(asOf) || len(writer.lastCmd.SubjectRefs) != 1 ||
		writer.lastCmd.SubjectRefs[0] != "run-1" {
		t.Fatalf("context command is not bound to Run identity/as-of: %+v", writer.lastCmd)
	}
	section := writer.lastCmd.SectionRefs[0]
	if len(section.EvidenceRefs) != 1 || section.EvidenceRefs[0] != "ev-1" {
		t.Fatalf("context section does not reference the authorized evidence set: %+v", section)
	}
	if writer.lastReq.CallerRef != "service:researchflow" || writer.lastReq.PurposeCode != "research_analysis" {
		t.Fatalf("context read did not use trusted caller/purpose: %+v", writer.lastReq)
	}
}

func TestBuildNewsConclusionsBindsRunAndCollectsDegradeReasons(t *testing.T) {
	deps := validDeps()
	news := deps.NewsConclusions.(*newsConclusionStub)
	news.value = researchapp.NewsConclusion{
		Claim:          researchapp.Claim{ClaimID: "clm-1", ClaimVersion: 1, SystemAsOf: projectionRequest().SystemAsOf},
		DegradeReasons: []string{"available_at_unverified"},
	}
	projector, _ := NewProjector(deps)
	evidence := []researchapp.EvidenceRecord{
		{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{SourceRef: "news:1"}},
		{EvidenceID: "ev-2", EvidenceDraft: researchapp.EvidenceDraft{SourceRef: "news:2"}},
	}
	claims, refs, reasons, err := projector.buildNewsConclusions(context.Background(), projectionRequest(), evidence)
	if err != nil {
		t.Fatal(err)
	}
	if news.calls != 2 || len(claims) != 2 || len(refs) != 2 {
		t.Fatalf("expected one conclusion per evidence, got calls=%d claims=%d refs=%d", news.calls, len(claims), len(refs))
	}
	if news.lastCmd.RunRef != "run-1" || news.lastCmd.CallerRef != "service:researchflow" ||
		!news.lastCmd.SystemAsOf.Equal(projectionRequest().SystemAsOf) {
		t.Fatalf("conclusion command is not bound to the Run: %+v", news.lastCmd)
	}
	if len(reasons) != 1 || reasons[0] != "available_at_unverified" {
		t.Fatalf("degrade reasons must be merged and deduplicated: %+v", reasons)
	}
}

func TestBuildNewsConclusionsFailsClosed(t *testing.T) {
	deps := validDeps()
	news := deps.NewsConclusions.(*newsConclusionStub)
	news.err = errors.New("strict PIT rejected")
	projector, _ := NewProjector(deps)
	_, _, _, err := projector.buildNewsConclusions(context.Background(), projectionRequest(),
		[]researchapp.EvidenceRecord{{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{SourceRef: "news:1"}}})
	if !errors.Is(err, ErrReportNotAvailable) || !strings.Contains(err.Error(), "build news conclusion") {
		t.Fatalf("expected fail-closed on news conclusion error, got %v", err)
	}
}

func TestGenerateExplanationRecordsEveryState(t *testing.T) {
	ctx := context.Background()
	request := projectionRequest()
	base := []researchapp.EvidenceRecord{{EvidenceID: "ev-1"}}
	quant := []resultvalidation.QuantResultEnvelope{{ResultID: "q1"}}
	researchContext := researchapp.ResearchContext{ContextID: "ctx-1"}

	projector, _ := NewProjector(validDeps())
	if response, status := projector.generateExplanation(ctx, request, researchContext, base, quant); response != nil ||
		status != ExplanationStatusUnconfigured {
		t.Fatalf("model-less projector must report unconfigured, got %v/%s", response, status)
	}

	failing := validDeps()
	failing.Model = &modelStub{err: errors.New("gateway down")}
	failing.ModelID = "model-1"
	failing.MaxOutputTokens = 128
	projector, _ = NewProjector(failing)
	if response, status := projector.generateExplanation(ctx, request, researchContext, base, quant); response != nil ||
		status != ExplanationStatusFailed {
		t.Fatalf("failed model must be recorded without blocking, got %v/%s", response, status)
	}

	incomplete := validDeps()
	incomplete.Model = &modelStub{response: llm.ModelResponse{Status: llm.ResponseCompleted, OutputText: "text"}}
	incomplete.ModelID = "model-1"
	incomplete.MaxOutputTokens = 128
	projector, _ = NewProjector(incomplete)
	if response, status := projector.generateExplanation(ctx, request, researchContext, base, quant); response != nil ||
		status != ExplanationStatusFailed {
		t.Fatalf("incomplete model identity must be recorded as failed, got %v/%s", response, status)
	}

	complete := validDeps()
	model := &modelStub{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, OutputText: "非权威解释", ProviderID: "p",
		ModelRequested: "m", ModelActual: "m", ModelVersion: "v1", ResponseID: "resp-1",
	}}
	complete.Model = model
	complete.ModelID = "model-1"
	complete.MaxOutputTokens = 256
	projector, _ = NewProjector(complete)
	response, status := projector.generateExplanation(ctx, request, researchContext, base, quant)
	if status != ExplanationStatusComplete || response == nil {
		t.Fatalf("complete model must produce an explanation, got %v/%s", response, status)
	}
	if model.calls != 1 || model.lastReq.CorrelationID != request.RunRef ||
		!model.lastReq.SystemAsOf.Equal(request.SystemAsOf) || model.lastReq.RequestID != "req_model_request" {
		t.Fatalf("model call is not bound to the Run or repeated: %+v", model.lastReq)
	}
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
