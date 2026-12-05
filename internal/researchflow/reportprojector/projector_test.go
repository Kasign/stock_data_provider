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

type researchWriterStub struct {
	contextValue    researchapp.ResearchContext
	claims          []researchapp.Claim
	createCtxCalls  int
	getCtxCalls     int
	createClaimCall int
	lastCtxCmd      researchapp.CreateContextCommand
	lastCtxReq      researchapp.ContextReadRequest
}

func (s *researchWriterStub) CreateContext(_ context.Context, command researchapp.CreateContextCommand) (researchapp.ResearchContext, error) {
	s.createCtxCalls++
	s.lastCtxCmd = command
	return s.contextValue, nil
}
func (s *researchWriterStub) GetContext(_ context.Context, request researchapp.ContextReadRequest) (researchapp.ResearchContext, error) {
	s.getCtxCalls++
	s.lastCtxReq = request
	return s.contextValue, nil
}
func (s *researchWriterStub) CreateClaim(_ context.Context, _ researchapp.CreateClaimCommand) (researchapp.Claim, error) {
	s.createClaimCall++
	if len(s.claims) > 0 {
		return s.claims[0], nil
	}
	return researchapp.Claim{}, errors.New("no claim")
}
func (s *researchWriterStub) GetClaim(_ context.Context, _ researchapp.ClaimRef) (researchapp.Claim, error) {
	if len(s.claims) > 0 {
		return s.claims[0], nil
	}
	return researchapp.Claim{}, errors.New("no claim")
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
		QuantResults: &quantSourceStub{results: []resultvalidation.QuantResultEnvelope{{ResultID: "q1"}}},
		Evidence: &evidenceSourceStub{records: []researchapp.EvidenceRecord{{
			EvidenceID: "ev-1",
			EvidenceDraft: researchapp.EvidenceDraft{
				SourceRef: "news:source:1",
			},
		}}},
		Research: &researchWriterStub{
			contextValue: researchapp.ResearchContext{ContextID: "ctx-1", ContextVersion: 1},
			claims:       []researchapp.Claim{{ClaimID: "clm-1", ClaimVersion: 1}},
		},
		Model:           &modelStub{},
		IDs:             idStub{},
		QuantRules:      resultvalidation.NewRegistry(),
		CallerRef:       "service:researchflow",
		Purpose:         "research_analysis",
		ModelID:         "model-1",
		MaxOutputTokens: 256,
	}
}

func projectionRequest() application.RunResultProjectionRequest {
	return application.RunResultProjectionRequest{
		RunRef: "run-1", SystemAsOf: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		TemplateRef: "quant.research", TemplateVersion: "1.0.0",
	}
}

func TestNewProjectorRejectsIncompleteDependencies(t *testing.T) {
	if _, err := NewProjector(Dependencies{}); !errors.Is(err, ErrProjectorConfig) {
		t.Fatalf("expected ErrProjectorConfig, got %v", err)
	}
	deps := validDeps()
	deps.ModelID = ""
	if _, err := NewProjector(deps); !errors.Is(err, ErrProjectorConfig) {
		t.Fatalf("expected ErrProjectorConfig for missing model id, got %v", err)
	}
}

func TestProjectRunResultFailsClosedWithoutEvidence(t *testing.T) {
	deps := validDeps()
	deps.Evidence = &evidenceSourceStub{records: nil}
	projector, _ := NewProjector(deps)
	_, err := projector.ProjectRunResult(context.Background(), projectionRequest())
	if !errors.Is(err, ErrReportNotAvailable) || !strings.Contains(err.Error(), "missing authoritative inputs") {
		t.Fatalf("expected fail-closed for missing evidence, got %v", err)
	}
}

func TestProjectRunResultFailsClosedWithoutQuantResults(t *testing.T) {
	deps := validDeps()
	deps.QuantResults = &quantSourceStub{results: nil}
	projector, _ := NewProjector(deps)
	_, err := projector.ProjectRunResult(context.Background(), projectionRequest())
	if !errors.Is(err, ErrReportNotAvailable) || !strings.Contains(err.Error(), "missing authoritative inputs") {
		t.Fatalf("expected fail-closed for missing quant results, got %v", err)
	}
}

func TestProjectRunResultFailsClosedOnEvidenceError(t *testing.T) {
	deps := validDeps()
	deps.Evidence = &evidenceSourceStub{err: errors.New("unauthorized")}
	projector, _ := NewProjector(deps)
	_, err := projector.ProjectRunResult(context.Background(), projectionRequest())
	if !errors.Is(err, ErrReportNotAvailable) || !strings.Contains(err.Error(), "read evidence") {
		t.Fatalf("expected fail-closed on evidence error, got %v", err)
	}
}

func TestProjectRunResultRejectsCanceledContext(t *testing.T) {
	projector, _ := NewProjector(validDeps())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := projector.ProjectRunResult(ctx, projectionRequest())
	if !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("expected fail-closed on canceled context, got %v", err)
	}
}

func TestProduceResearchFactsBindsRunAsOfAndAuthorizedEvidence(t *testing.T) {
	deps := validDeps()
	research := deps.Research.(*researchWriterStub)
	projector, _ := NewProjector(deps)
	asOf := projectionRequest().SystemAsOf

	_, _, err := projector.produceResearchFacts(context.Background(), "run-1", asOf,
		[]researchapp.EvidenceRecord{{EvidenceID: "ev-1", EvidenceDraft: researchapp.EvidenceDraft{SourceRef: "news:1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if research.createCtxCalls != 1 || research.getCtxCalls != 1 || research.createClaimCall != 1 {
		t.Fatalf("expected context create/read and one claim create, got %+v", research)
	}
	if !research.lastCtxCmd.SystemAsOf.Equal(asOf) || len(research.lastCtxCmd.SubjectRefs) != 1 ||
		research.lastCtxCmd.SubjectRefs[0] != "run-1" {
		t.Fatalf("context command is not bound to Run identity/as-of: %+v", research.lastCtxCmd)
	}
	section := research.lastCtxCmd.SectionRefs[0]
	if len(section.EvidenceRefs) != 1 || section.EvidenceRefs[0] != "ev-1" {
		t.Fatalf("context section does not reference the authorized evidence set: %+v", section)
	}
	if research.lastCtxReq.CallerRef != "service:researchflow" || research.lastCtxReq.PurposeCode != "research_analysis" {
		t.Fatalf("context read did not use trusted caller/purpose: %+v", research.lastCtxReq)
	}
}

func TestGenerateExplanationCallsModelExactlyOnce(t *testing.T) {
	deps := validDeps()
	model := deps.Model.(*modelStub)
	model.response = llm.ModelResponse{
		Status: llm.ResponseCompleted, OutputText: "非权威解释", ProviderID: "p",
		ModelRequested: "m", ModelActual: "m", ModelVersion: "v1", ResponseID: "resp-1",
	}
	projector, _ := NewProjector(deps)
	req := projectionRequest()
	_, err := projector.generateExplanation(context.Background(), req,
		researchapp.ResearchContext{ContextID: "ctx-1"},
		[]researchapp.EvidenceRecord{{EvidenceID: "ev-1"}},
		[]resultvalidation.QuantResultEnvelope{{ResultID: "q1"}})
	if err != nil {
		t.Fatal(err)
	}
	if model.calls != 1 {
		t.Fatalf("expected exactly one model call, got %d", model.calls)
	}
	if model.lastReq.CorrelationID != req.RunRef || !model.lastReq.SystemAsOf.Equal(req.SystemAsOf) ||
		model.lastReq.RequestID != "req_model_request" {
		t.Fatalf("model request is not bound to Run identity/as-of: %+v", model.lastReq)
	}
}

func TestGenerateExplanationFailsClosedOnIncompleteIdentity(t *testing.T) {
	deps := validDeps()
	deps.Model = &modelStub{response: llm.ModelResponse{Status: llm.ResponseCompleted, OutputText: "text"}}
	projector, _ := NewProjector(deps)
	_, err := projector.generateExplanation(context.Background(), projectionRequest(),
		researchapp.ResearchContext{ContextID: "ctx-1"}, nil, nil)
	if !errors.Is(err, ErrReportNotAvailable) {
		t.Fatalf("expected fail-closed on incomplete model identity, got %v", err)
	}
}
