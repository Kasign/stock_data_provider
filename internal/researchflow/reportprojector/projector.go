// Package reportprojector implements the single complete-report projection
// owner. It assembles authoritative Research/Quant facts and a non-authoritative
// LLM explanation into a persistable RunResult. It never fabricates evidence,
// claims or source times; any missing or unauthorized input fails closed.
package reportprojector

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/resultvalidation"
)

var (
	// ErrReportNotAvailable means a complete report cannot be produced from the
	// current authoritative inputs. It is the fail-closed signal; the Run still
	// finalizes with its ResultSummary and must not expose a result_ref.
	ErrReportNotAvailable = errors.New("complete report is not available")
	ErrProjectorConfig    = errors.New("complete report projector configuration is invalid")
)

const (
	contextSectionID     = "news_evidence"
	contextSectionVer    = "1"
	contextBuilderVer    = "reportprojector/1.0.0"
	contextQuestion      = "权威事实与非权威解释的完整研究报告"
	contextScope         = "research_analysis"
	minExplanationTokens = 1
)

// QuantResultSource provides Run-associated, already-authorized Quant results.
type QuantResultSource interface {
	ReadResultsForRun(ctx context.Context, runRef string) ([]resultvalidation.QuantResultEnvelope, error)
}

// ResearchEvidenceSource provides Run-associated, already-authorized Research
// Evidence records (News imported through Research and PIT-checked).
type ResearchEvidenceSource interface {
	ReadEvidenceForRun(ctx context.Context, runRef string) ([]researchapp.EvidenceRecord, error)
}

// ResearchWriter creates immutable Context/Claim versions from authoritative
// inputs and reads them back through the trusted authorization boundary.
type ResearchWriter interface {
	CreateContext(ctx context.Context, command researchapp.CreateContextCommand) (researchapp.ResearchContext, error)
	GetContext(ctx context.Context, request researchapp.ContextReadRequest) (researchapp.ResearchContext, error)
	CreateClaim(ctx context.Context, command researchapp.CreateClaimCommand) (researchapp.Claim, error)
	GetClaim(ctx context.Context, ref researchapp.ClaimRef) (researchapp.Claim, error)
}

// ModelProvider generates the non-authoritative explanation text.
type ModelProvider interface {
	Generate(ctx context.Context, request llm.ModelRequest) (llm.ModelResponse, error)
}

// IDGenerator mints the RequestID and correlation identity for a model call.
type IDGenerator interface {
	NewRef(ctx context.Context, kind string) (string, error)
}

// Dependencies is the immutable dependency set owned by the composition root.
type Dependencies struct {
	QuantResults QuantResultSource
	Evidence     ResearchEvidenceSource
	Research     ResearchWriter
	Model        ModelProvider
	IDs          IDGenerator
	QuantPolicy  resultvalidation.ValidationPolicy
	QuantRules   *resultvalidation.Registry
	// CallerRef is the trusted service principal under which the Run executes.
	CallerRef string
	Purpose   string
	ModelID   string
	// MaxOutputTokens bounds the explanation response.
	MaxOutputTokens int
}

// Projector is the sole producer of complete-report projections.
type Projector struct {
	deps Dependencies
}

var _ application.RunResultProjector = (*Projector)(nil)

// NewProjector validates the dependency set. A nil dependency is a
// configuration error and prevents Server startup rather than producing an
// empty report at runtime.
func NewProjector(deps Dependencies) (*Projector, error) {
	if deps.QuantResults == nil || deps.Evidence == nil || deps.Research == nil ||
		deps.Model == nil || deps.IDs == nil || deps.QuantRules == nil ||
		strings.TrimSpace(deps.CallerRef) == "" || strings.TrimSpace(deps.Purpose) == "" ||
		strings.TrimSpace(deps.ModelID) == "" || deps.MaxOutputTokens <= 0 {
		return nil, ErrProjectorConfig
	}
	return &Projector{deps: deps}, nil
}

// ProjectRunResult assembles a complete report for a terminal Run. It returns
// ErrReportNotAvailable when authoritative inputs are missing, so the Finalizer
// omits result_ref and the Run still ends with its ResultSummary.
func (p *Projector) ProjectRunResult(
	ctx context.Context,
	request application.RunResultProjectionRequest,
) (*application.RunResultProjection, error) {
	if p == nil || ctx == nil ||
		strings.TrimSpace(request.RunRef) == "" || request.SystemAsOf.IsZero() ||
		request.SystemAsOf.Location() != time.UTC {
		return nil, fmt.Errorf("%w: invalid projection request", ErrReportNotAvailable)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrReportNotAvailable, err)
	}

	quantResults, err := p.deps.QuantResults.ReadResultsForRun(ctx, request.RunRef)
	if err != nil {
		return nil, fmt.Errorf("%w: read quant results: %v", ErrReportNotAvailable, err)
	}
	evidence, err := p.deps.Evidence.ReadEvidenceForRun(ctx, request.RunRef)
	if err != nil {
		return nil, fmt.Errorf("%w: read evidence: %v", ErrReportNotAvailable, err)
	}
	if len(quantResults) == 0 || len(evidence) == 0 {
		return nil, fmt.Errorf("%w: missing authoritative inputs", ErrReportNotAvailable)
	}

	contextValue, claims, err := p.produceResearchFacts(ctx, request.RunRef, request.SystemAsOf, evidence)
	if err != nil {
		return nil, err
	}

	modelResponse, err := p.generateExplanation(ctx, request, contextValue, evidence, quantResults)
	if err != nil {
		return nil, err
	}

	composed, err := resultvalidation.ComposeResult(resultvalidation.ResultCompositionInput{
		RunID:        request.RunRef,
		SystemAsOf:   request.SystemAsOf,
		Context:      contextValue,
		QuantResults: quantResults,
		Evidence:     evidence,
		Claims:       claims,
		LLMResponse:  &modelResponse,
		QuantPolicy:  p.deps.QuantPolicy,
	}, p.deps.QuantRules)
	if err != nil {
		return nil, fmt.Errorf("%w: compose facts: %v", ErrReportNotAvailable, err)
	}
	payload, err := resultvalidation.RunResultFromComposed(composed, request.RunRef)
	if err != nil {
		return nil, fmt.Errorf("%w: project run result: %v", ErrReportNotAvailable, err)
	}
	raw, err := marshalRunResultPayload(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: encode run result: %v", ErrReportNotAvailable, err)
	}
	return &application.RunResultProjection{
		ResultRef:     request.RunRef,
		SchemaVersion: resultvalidation.RunResultPayloadSchemaVersion,
		Payload:       raw,
	}, nil
}

// produceResearchFacts persists an immutable Research Context whose single
// included section references exactly the authorized Evidence set, and one
// reported_fact Claim per Evidence. It reads both back through the trusted
// authorization boundary so DEC-069/070 hold on the exact values projected.
func (p *Projector) produceResearchFacts(
	ctx context.Context,
	runRef string,
	systemAsOf time.Time,
	evidence []researchapp.EvidenceRecord,
) (researchapp.ResearchContext, []researchapp.Claim, error) {
	evidenceRefs := make([]string, 0, len(evidence))
	sourceRefs := make([]string, 0, len(evidence))
	for _, record := range evidence {
		if strings.TrimSpace(record.EvidenceID) == "" || strings.TrimSpace(record.EvidenceDraft.SourceRef) == "" {
			return researchapp.ResearchContext{}, nil, fmt.Errorf("%w: evidence identity is incomplete", ErrReportNotAvailable)
		}
		evidenceRefs = append(evidenceRefs, record.EvidenceID)
		sourceRefs = append(sourceRefs, record.EvidenceDraft.SourceRef)
	}
	section := researchapp.ContextSectionRef{
		SectionID: contextSectionID, SectionVersion: contextSectionVer,
		SourceOwner: "news", SourceRefs: uniqueSorted(sourceRefs),
		EvidenceRefs: uniqueSorted(evidenceRefs), QualityStatus: "degraded",
		Required: true, Included: true, AssembledAt: systemAsOf, SystemAsOf: systemAsOf,
	}
	createdContext, err := p.deps.Research.CreateContext(ctx, researchapp.CreateContextCommand{
		ResearchQuestion: contextQuestion, Scope: contextScope,
		SubjectRefs: []string{runRef}, SystemAsOf: systemAsOf,
		SectionRefs: []researchapp.ContextSectionRef{section},
		QualitySummary: researchapp.ContextQualitySummary{
			Status: "degraded", ReasonCodes: []string{"derived_from_authorized_news_evidence"},
		},
		IncludedSections: []string{contextSectionID}, OmittedSections: []researchapp.ContextOmittedSection{},
		BuilderVersion: contextBuilderVer,
	})
	if err != nil {
		return researchapp.ResearchContext{}, nil, fmt.Errorf("%w: create context: %v", ErrReportNotAvailable, err)
	}
	readContext, err := p.deps.Research.GetContext(ctx, researchapp.ContextReadRequest{
		Ref: researchapp.ContextRef{ContextID: createdContext.ContextID, ContextVersion: createdContext.ContextVersion},
		CallerRef: p.deps.CallerRef, PurposeCode: p.deps.Purpose,
	})
	if err != nil {
		return researchapp.ResearchContext{}, nil, fmt.Errorf("%w: read context: %v", ErrReportNotAvailable, err)
	}

	claims := make([]researchapp.Claim, 0, len(evidence))
	for _, record := range evidence {
		created, createErr := p.deps.Research.CreateClaim(ctx, researchapp.CreateClaimCommand{
			Statement: fmt.Sprintf("已授权新闻证据 %s 支持一项带 PIT 约束的事实陈述", record.EvidenceID),
			EpistemicType: "reported_fact", ScopeRefs: []string{runRef}, SystemAsOf: systemAsOf,
			SupportingEvidenceRefs: []string{record.EvidenceID},
			ContradictingEvidenceRefs: []string{}, RequiredDataRefs: []string{},
			Status: "proposed", Limitations: []string{"derived_from_news_evidence"},
		})
		if createErr != nil {
			return researchapp.ResearchContext{}, nil, fmt.Errorf("%w: create claim: %v", ErrReportNotAvailable, createErr)
		}
		read, readErr := p.deps.Research.GetClaim(ctx, researchapp.ClaimRef{
			ClaimID: created.ClaimID, ClaimVersion: created.ClaimVersion,
		})
		if readErr != nil {
			return researchapp.ResearchContext{}, nil, fmt.Errorf("%w: read claim: %v", ErrReportNotAvailable, readErr)
		}
		claims = append(claims, read)
	}
	return readContext, claims, nil
}

// generateExplanation calls the model exactly once and only uses a completed
// response with full identity, matching validateLLMExplanation's requirements.
func (p *Projector) generateExplanation(
	ctx context.Context,
	request application.RunResultProjectionRequest,
	contextValue researchapp.ResearchContext,
	evidence []researchapp.EvidenceRecord,
	quantResults []resultvalidation.QuantResultEnvelope,
) (llm.ModelResponse, error) {
	requestID, err := p.deps.IDs.NewRef(ctx, "model_request")
	if err != nil {
		return llm.ModelResponse{}, fmt.Errorf("%w: model request id: %v", ErrReportNotAvailable, err)
	}
	deadline := time.Now().UTC().Add(2 * time.Minute)
	if remaining, ok := ctx.Deadline(); ok && remaining.Before(deadline) {
		deadline = remaining.UTC()
	}
	response, err := p.deps.Model.Generate(ctx, llm.ModelRequest{
		ProviderID: "researchflow", RequestID: requestID, PurposeCode: p.deps.Purpose,
		Model: p.deps.ModelID, Instructions: "仅依据输入事实生成非权威解释，不得引入新事实。",
		InputText: explanationInput(contextValue, evidence, quantResults),
		MaxOutputTokens: p.deps.MaxOutputTokens,
		DeadlineAt: deadline, CorrelationID: request.RunRef, SystemAsOf: request.SystemAsOf,
	})
	if err != nil {
		return llm.ModelResponse{}, fmt.Errorf("%w: model generate: %v", ErrReportNotAvailable, err)
	}
	if response.Status != llm.ResponseCompleted || strings.TrimSpace(response.OutputText) == "" ||
		strings.TrimSpace(response.ProviderID) == "" || strings.TrimSpace(response.ModelRequested) == "" ||
		strings.TrimSpace(response.ModelActual) == "" || strings.TrimSpace(response.ModelVersion) == "" ||
		strings.TrimSpace(response.ResponseID) == "" || response.Error != nil {
		return llm.ModelResponse{}, fmt.Errorf("%w: model response identity is incomplete", ErrReportNotAvailable)
	}
	return response, nil
}

func explanationInput(
	contextValue researchapp.ResearchContext,
	evidence []researchapp.EvidenceRecord,
	quantResults []resultvalidation.QuantResultEnvelope,
) string {
	var b strings.Builder
	b.WriteString("context: ")
	b.WriteString(contextValue.ContextID)
	b.WriteString("\nevidence_refs:")
	for _, record := range evidence {
		b.WriteString(" ")
		b.WriteString(record.EvidenceID)
	}
	b.WriteString("\nquant_result_refs:")
	for _, result := range quantResults {
		b.WriteString(" ")
		b.WriteString(result.ResultID)
	}
	return b.String()
}

func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sortStrings(out)
	return out
}
