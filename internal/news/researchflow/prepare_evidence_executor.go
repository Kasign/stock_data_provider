package researchflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// prepareEvidenceStageExecutor 汇总 Feed 和 Search 两条 News 输入的执行结果。
// 它只整理已有 News ID、Provider 结果和诊断，不负责采集新闻，也不建立新闻与股票的关联。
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

// ExecuteStage 把冻结在 Stage Parameters 中的汇总数据转换成标准 Stage Output。
// Prepare Evidence 本身不访问外部 Provider，因此执行过程应当是确定性的。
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
	// ProviderResult 保存本 Stage 的正式输出；即使结果是 partial/failed，
	// 也保留已经形成的汇总信息，便于报告解释哪些输入成功、哪些输入缺失。
	providerResult := &stageport.ProviderResult{
		OutputType: output.OutputType, SchemaVersion: output.SchemaVersion,
		Payload: output.Payload, QualitySummary: output.QualitySummary, DiagnosticRefs: []string{},
	}
	// 汇总状态不重新计算业务事实，只按上游 News Stage 已给出的状态映射执行结果。
	// empty 是成功但没有可用新闻；partial 保留可用结果并降低质量。
	// failed/skipped 都表示本次汇总没有形成可用的完整输入，因此映射为 StageFailed；
	// 当前 News 模板对 skipped 和 failed 都配置为 PropagateFail，Run 传播结果一致。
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
