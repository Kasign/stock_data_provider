package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	application "example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/reportprojector"
	"example.com/stock-analysis-flow/internal/researchflow/resultvalidation"
)

// ReportQuantResult is the neutral Quant projection the composition root fills.
// It deliberately carries no Researchflow-internal type so Server never imports
// validation or projection packages.
type ReportQuantResult struct {
	SchemaVersion        string
	PayloadSchemaVersion string
	ResultID             string
	ResultType           string
	Scope                string
	SecurityID           string
	SystemAsOf           time.Time
	TradeDate            string
	Period               string
	AlgorithmVersion     string
	ParameterFingerprint string
	InputSnapshotRefs    []string
	QualityStatus        string
	ResultStatus         string
	AuthorizationRef     string
	Payload              json.RawMessage
}

// ReportProjectionInputs are the Run-bound, already-authorized inputs the
// composition root provides. Implementations must never widen the Run's own
// Stage outputs.
type ReportEvidenceContent struct {
	EvidenceID             string
	NewsID                 string
	VersionID              string
	DiscoveryProvider      string
	SourceRef              string
	CanonicalURL           string
	Title                  string
	PublisherName          string
	PublisherDomain        string
	NewsContentFingerprint string
	ContentLevel           string
	ContentExcerpt         string
	PublishedAt            *time.Time
	AvailableAt            *time.Time
	SystemObservedAt       time.Time
	SystemAsOf             time.Time
	QualityStatus          string
	AvailabilityStatus     string
}

type ReportEvidenceInput struct {
	Records        []researchapp.EvidenceRecord
	Contents       []ReportEvidenceContent
	DegradeReasons []string
}

type ReportProjectionInputs interface {
	ReadQuantResults(context.Context, string) ([]ReportQuantResult, error)
	ReadEvidence(context.Context, string) (ReportEvidenceInput, error)
}

// ReportResearchService is the Research-owned conclusion surface used at Run
// terminal. Research remains the sole owner of conclusion semantics and storage.
type ReportResearchService interface {
	CreateContext(context.Context, researchapp.CreateContextCommand) (researchapp.ResearchContext, error)
	GetContext(context.Context, researchapp.ContextReadRequest) (researchapp.ResearchContext, error)
	BuildNewsConclusion(context.Context, researchapp.BuildNewsConclusionCommand) (researchapp.NewsConclusion, error)
	BuildReportConclusion(context.Context, researchapp.BuildReportConclusionCommand) (researchapp.ReportConclusion, error)
}

// ReportProjectionConfig carries the trusted composition constants. Model is
// optional: a nil provider produces explanation_status=unconfigured.
type ReportProjectionConfig struct {
	CallerRef       string
	Purpose         string
	Model           llm.Provider
	ModelProviderID string
	ModelID         string
	MaxOutputTokens int
	ModelTimeout    time.Duration
	IDs             IDGenerator
	// NowUTC 必须来自 Researchflow 的数据库时钟，不能用历史 SystemAsOf 伪造组装时间。
	NowUTC                func(context.Context) (time.Time, error)
	QuantStageResultTypes map[string]string
}

// ReportProjector is the opaque complete-report producer handed to the Runtime.
type ReportProjector interface {
	ProjectRunResult(context.Context, application.RunResultProjectionRequest) (*application.RunResultProjection, error)
}

// NewReportProjector assembles the single complete-report producer from neutral
// Run-bound inputs. Every required input is validated here so a misconfigured
// composition fails at startup rather than after a Run executes.
func NewReportProjector(
	inputs ReportProjectionInputs,
	research ReportResearchService,
	config ReportProjectionConfig,
) (ReportProjector, error) {
	if inputs == nil || research == nil || strings.TrimSpace(config.CallerRef) == "" ||
		strings.TrimSpace(config.Purpose) == "" || config.IDs == nil {
		return nil, errors.New("report projector composition requires inputs, Research service and trusted identity")
	}
	rules, err := resultvalidation.NewQuantOwnerPayloadRegistry()
	if err != nil {
		return nil, fmt.Errorf("assemble Quant result registry: %w", err)
	}
	var model reportprojector.ModelProvider
	if config.Model != nil {
		model = reportProjectionModel{provider: config.Model}
	}
	projector, err := reportprojector.NewProjector(reportprojector.Dependencies{
		QuantResults:          reportQuantResults{inputs: inputs},
		Evidence:              reportEvidence{inputs: inputs},
		Context:               research,
		NewsConclusions:       research,
		ReportConclusion:      research,
		Model:                 model,
		ModelProviderID:       config.ModelProviderID,
		IDs:                   config.IDs,
		ModelID:               config.ModelID,
		MaxOutputTokens:       config.MaxOutputTokens,
		ModelTimeout:          config.ModelTimeout,
		QuantRules:            rules,
		// 当前 report.research 冻结模板明确允许空输入数组；nil 仍会被校验器拒绝。
		QuantPolicy:           resultvalidation.ValidationPolicy{AllowEmptyInputs: true},
		QuantStageResultTypes: config.QuantStageResultTypes,
		NewsStageCode:         newsstagecontract.PrepareEvidenceStageCode,
		TemplateRef:           reportResearchWorkflowTemplateRef,
		TemplateVersion:       reportResearchWorkflowTemplateVersion,
		CallerRef:             config.CallerRef,
		Purpose:               config.Purpose,
		NowUTC:                config.NowUTC,
	})
	if err != nil {
		return nil, err
	}
	return projector, nil
}

type reportProjectionModel struct {
	provider llm.Provider
}

func (m reportProjectionModel) Generate(ctx context.Context, request llm.ModelRequest) (llm.ModelResponse, error) {
	if m.provider == nil {
		return llm.ModelResponse{}, errors.New("report explanation model is not configured")
	}
	return m.provider.Generate(ctx, request)
}

type reportQuantResults struct {
	inputs ReportProjectionInputs
}

func (s reportQuantResults) ReadResultsForRun(ctx context.Context, runRef string) ([]resultvalidation.QuantResultEnvelope, error) {
	values, err := s.inputs.ReadQuantResults(ctx, runRef)
	if err != nil {
		return nil, err
	}
	mapped := make([]resultvalidation.QuantResultEnvelope, 0, len(values))
	for _, value := range values {
		if !value.SystemAsOf.Equal(value.SystemAsOf.UTC()) || value.SystemAsOf.IsZero() {
			return nil, errors.New("report Quant result system_as_of must be a non-zero UTC instant")
		}
		if len(value.Payload) == 0 || !json.Valid(value.Payload) {
			return nil, errors.New("report Quant result payload must be valid JSON")
		}
		// 保留 nil 与空数组的区别：nil 表示字段缺失，空数组表示上游明确声明没有快照引用。
		var inputSnapshotRefs []string
		if value.InputSnapshotRefs != nil {
			inputSnapshotRefs = append([]string{}, value.InputSnapshotRefs...)
		}
		mapped = append(mapped, resultvalidation.QuantResultEnvelope{
			SchemaVersion: value.SchemaVersion, PayloadSchemaVersion: value.PayloadSchemaVersion,
			ResultID: value.ResultID, ResultType: value.ResultType, Scope: value.Scope,
			SecurityID: value.SecurityID, SystemAsOf: value.SystemAsOf, TradeDate: value.TradeDate,
			Period: value.Period, AlgorithmVersion: value.AlgorithmVersion,
			ParameterFingerprint: value.ParameterFingerprint,
			InputSnapshotRefs:    inputSnapshotRefs,
			QualityStatus:        value.QualityStatus, ResultStatus: value.ResultStatus,
			AuthorizationRef: value.AuthorizationRef, Payload: value.Payload,
		})
	}
	return mapped, nil
}

func cloneReportEvidenceTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}

type reportEvidence struct {
	inputs ReportProjectionInputs
}

func (s reportEvidence) ReadEvidenceForRun(ctx context.Context, runRef string) (reportprojector.EvidenceReadResult, error) {
	input, err := s.inputs.ReadEvidence(ctx, runRef)
	if err != nil {
		return reportprojector.EvidenceReadResult{}, err
	}
	contents := make([]reportprojector.EvidenceContent, 0, len(input.Contents))
	for _, item := range input.Contents {
		contents = append(contents, reportprojector.EvidenceContent{
			EvidenceID: item.EvidenceID, NewsID: item.NewsID, VersionID: item.VersionID,
			DiscoveryProvider: item.DiscoveryProvider, SourceRef: item.SourceRef, CanonicalURL: item.CanonicalURL, Title: item.Title, PublisherName: item.PublisherName,
			PublisherDomain: item.PublisherDomain, NewsContentFingerprint: item.NewsContentFingerprint,
			ContentLevel: item.ContentLevel, ContentExcerpt: item.ContentExcerpt,
			PublishedAt: cloneReportEvidenceTime(item.PublishedAt), AvailableAt: cloneReportEvidenceTime(item.AvailableAt),
			SystemObservedAt: item.SystemObservedAt, SystemAsOf: item.SystemAsOf,
			QualityStatus: item.QualityStatus, AvailabilityStatus: item.AvailabilityStatus,
		})
	}
	return reportprojector.EvidenceReadResult{
		Records:  append([]researchapp.EvidenceRecord(nil), input.Records...),
		Contents: contents, DegradeReasons: append([]string(nil), input.DegradeReasons...),
	}, nil
}
