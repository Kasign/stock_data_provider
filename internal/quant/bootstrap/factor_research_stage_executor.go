package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type factorResearchStageAdapter interface {
	Execute(context.Context, quantstage.FactorResearchStageRequest) (quantstage.FactorResearchStageOutput, quantstage.FactorResearchQualitySummary, error)
}
type factorResearchSeriesStageAdapter interface {
	Execute(context.Context, quantstage.FactorResearchSeriesStageRequest) (quantstage.FactorResearchSeriesStageOutput, quantstage.FactorResearchSeriesQualitySummary, error)
}
type quantFactorResearchStageExecutor struct {
	adapter factorResearchStageAdapter
}
type quantFactorResearchSeriesStageExecutor struct {
	adapter factorResearchSeriesStageAdapter
}

func (e quantFactorResearchStageExecutor) ExecuteStage(ctx context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	if e.adapter == nil || ctx == nil || request.StageCode != quantstage.FactorResearchStageCode {
		return stageport.StageExecutionResult{}, errors.New("Quant FactorResearch Stage Executor is unavailable")
	}
	providers, err := resolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil {
		return quantStageFailed(request, "quant_resource_policy_invalid", err), nil
	}
	var parameters quantstage.FactorResearchStageRequest
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&parameters); err == nil {
		err = ensureQuantJSONEOF(decoder)
	}
	if err != nil {
		return quantStageFailed(request, "quant_factor_research_invalid_parameters", err), nil
	}
	parameters.SnapshotRequest.AllowedProviderCodes = providers
	parameters.SnapshotRequest.ResearchSystemAsOf = request.SystemAsOf.UTC()
	output, quality, err := e.adapter.Execute(withQuantRunRef(ctx, request.RunRef), parameters)
	if err != nil {
		return quantFactorResearchError(request, err), nil
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return quantStageFailed(request, "quant_factor_research_output_encoding_failed", err), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return quantStageFailed(request, "quant_factor_research_quality_encoding_failed", err), nil
	}
	if err := quantstage.ValidateFactorResearchStageOutputJSON(payload); err != nil {
		return quantStageFailed(request, "quant_factor_research_output_invalid", err), nil
	}
	if err := quantstage.ValidateFactorResearchQualitySummaryJSON(qualityJSON); err != nil {
		return quantStageFailed(request, "quant_factor_research_quality_invalid", err), nil
	}
	providerResult := &stageport.ProviderResult{OutputType: quantstage.FactorResearchOutputType, SchemaVersion: quantstage.FactorResearchSchemaVersion, Payload: payload, QualitySummary: qualityJSON, DiagnosticRefs: []string{}}
	if quality.ResultStatus != "completed" || quality.QualityStatus != "valid" || output.Payload.RankICStatus != "completed" || output.Payload.GroupReturnStatus != "completed" || output.Payload.SampleCount == 0 {
		return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptDegraded, StageStatus: stageport.StageDegraded, ProviderResult: providerResult, ReasonCodes: []string{"quant_factor_research_insufficient_data"}}, nil
	}
	return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptSucceeded, StageStatus: stageport.StageSucceeded, ProviderResult: providerResult}, nil
}

func (e quantFactorResearchSeriesStageExecutor) ExecuteStage(ctx context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	if e.adapter == nil || ctx == nil || request.StageCode != quantstage.FactorResearchSeriesStageCode {
		return stageport.StageExecutionResult{}, errors.New("Quant FactorResearchSeries Stage Executor is unavailable")
	}
	providers, err := resolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil {
		return quantStageFailed(request, "quant_resource_policy_invalid", err), nil
	}
	var parameters quantstage.FactorResearchSeriesStageRequest
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&parameters); err == nil {
		err = ensureQuantJSONEOF(decoder)
	}
	if err != nil {
		return quantStageFailed(request, "quant_factor_research_series_invalid_parameters", err), nil
	}
	for i := range parameters.SnapshotBatchRequest.Requests {
		parameters.SnapshotBatchRequest.Requests[i].AllowedProviderCodes = providers
		parameters.SnapshotBatchRequest.Requests[i].ResearchSystemAsOf = request.SystemAsOf.UTC()
	}
	output, quality, err := e.adapter.Execute(withQuantRunRef(ctx, request.RunRef), parameters)
	if err != nil {
		return quantFactorResearchError(request, err), nil
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return quantStageFailed(request, "quant_factor_research_series_output_encoding_failed", err), nil
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return quantStageFailed(request, "quant_factor_research_series_quality_encoding_failed", err), nil
	}
	if err := quantstage.ValidateFactorResearchSeriesStageOutputJSON(payload); err != nil {
		return quantStageFailed(request, "quant_factor_research_series_output_invalid", err), nil
	}
	if err := quantstage.ValidateFactorResearchSeriesQualitySummaryJSON(qualityJSON); err != nil {
		return quantStageFailed(request, "quant_factor_research_series_quality_invalid", err), nil
	}
	providerResult := &stageport.ProviderResult{OutputType: quantstage.FactorResearchSeriesOutputType, SchemaVersion: quantstage.FactorResearchSeriesSchemaVersion, Payload: payload, QualitySummary: qualityJSON, DiagnosticRefs: []string{}}
	if quality.ResultStatus != "completed" || quality.QualityStatus != "valid" || output.Payload.DecisionCount == 0 || output.Payload.ICSeries == nil || output.Payload.ICSeries.SampleCount < 2 {
		return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptDegraded, StageStatus: stageport.StageDegraded, ProviderResult: providerResult, ReasonCodes: []string{"quant_factor_research_series_insufficient_data"}}, nil
	}
	return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptSucceeded, StageStatus: stageport.StageSucceeded, ProviderResult: providerResult}, nil
}

func quantFactorResearchError(request stageport.StageExecutionRequest, err error) stageport.StageExecutionResult {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptTimedOut, StageStatus: stageport.StageTimedOut, ReasonCodes: []string{"quant_factor_research_deadline_exceeded"}}
	case errors.Is(err, context.Canceled):
		return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptCancelled, StageStatus: stageport.StageCancelled, ReasonCodes: []string{"quant_factor_research_cancelled"}}
	default:
		return quantStageFailed(request, "quant_factor_research_execution_failed", fmt.Errorf("factor research: %w", err))
	}
}

func newQuantFactorResearchStageExecutor(adapter factorResearchStageAdapter) (stageport.Executor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow FactorResearch executor requires the Quant Stage adapter")
	}
	return quantFactorResearchStageExecutor{adapter: adapter}, nil
}
func newQuantFactorResearchSeriesStageExecutor(adapter factorResearchSeriesStageAdapter) (stageport.Executor, error) {
	if adapter == nil {
		return nil, errors.New("Researchflow FactorResearchSeries executor requires the Quant Stage adapter")
	}
	return quantFactorResearchSeriesStageExecutor{adapter: adapter}, nil
}

var _ stageport.Executor = quantFactorResearchStageExecutor{}
var _ stageport.Executor = quantFactorResearchSeriesStageExecutor{}
