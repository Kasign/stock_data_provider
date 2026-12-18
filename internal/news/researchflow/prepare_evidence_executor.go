package researchflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type prepareEvidenceStageExecutor struct {
	adapter *newsstage.PrepareEvidenceAdapter
}

func NewPrepareEvidenceStageExecutor() (stageport.Executor, error) {
	adapter := newsstage.NewPrepareEvidenceAdapter()
	if adapter == nil {
		return nil, errors.New("Researchflow News Prepare Evidence adapter is unavailable")
	}
	return prepareEvidenceStageExecutor{adapter: adapter}, nil
}

func (e prepareEvidenceStageExecutor) ExecuteStage(ctx context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	if request.StageCode != newsstage.PrepareEvidenceStageCode {
		return stageport.StageExecutionResult{}, fmt.Errorf("News Prepare Evidence executor does not support stage code %q", request.StageCode)
	}
	if e.adapter == nil {
		return failedNewsStage("news_prepare_evidence_adapter_unavailable"), nil
	}
	output, err := e.adapter.ExecuteParameters(ctx, request.Parameters)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return stageport.StageExecutionResult{}, ctxErr
	}
	if err != nil {
		return failedNewsStage("news_prepare_evidence_parameters_invalid"), nil
	}
	var payload newsstage.PreparedEvidenceOutput
	if err := json.Unmarshal(output.Payload, &payload); err != nil {
		return failedNewsStage("news_prepare_evidence_output_invalid"), nil
	}
	providerResult := &stageport.ProviderResult{
		OutputType: output.OutputType, SchemaVersion: output.SchemaVersion,
		Payload: output.Payload, QualitySummary: output.QualitySummary, DiagnosticRefs: []string{},
	}
	switch payload.Status {
	case "success", "empty":
		return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptSucceeded, StageStatus: stageport.StageSucceeded, ProviderResult: providerResult}, nil
	case "partial":
		return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptDegraded, StageStatus: stageport.StageDegraded, ProviderResult: providerResult, ReasonCodes: payload.Diagnostics}, nil
	case "failed", "skipped":
		return stageport.StageExecutionResult{AttemptStatus: stageport.AttemptFailed, StageStatus: stageport.StageFailed, ProviderResult: providerResult, ReasonCodes: payload.Diagnostics}, nil
	default:
		return failedNewsStage("news_prepare_evidence_status_invalid"), nil
	}
}
