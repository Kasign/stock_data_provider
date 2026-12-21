package application

import (
	"context"
	"errors"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// stagePortAdapter 把业务模块实现的公开 stageport.Executor 适配为 Researchflow
// 内部 StageExecutor。类型转换只在本文件发生，业务模块不接触内部类型。
type stagePortAdapter struct {
	next stageport.Executor
}

// AdaptStagePortExecutor 把公开执行器包装成内部 StageExecutor，
// 供组合根在注册 Dispatcher 前调用。
func AdaptStagePortExecutor(next stageport.Executor) StageExecutor {
	if next == nil {
		return nil
	}
	return stagePortAdapter{next: next}
}

// ExecuteStage 把 Researchflow 内部请求转换成业务模块公开的请求，再把返回值转换回来。
// 适配器（Adapter）就像转换插头：两边接口表达的是同一件事，但字段类型和归属不同，
// 所以转换集中放在这里，避免 News/Quant 为了配合内部实现而依赖 Researchflow 私有类型。
func (a stagePortAdapter) ExecuteStage(ctx context.Context, request StageExecutionRequest) (StageExecutionResult, error) {
	if a.next == nil {
		return StageExecutionResult{}, errors.New("Stage Port executor is unavailable")
	}
	// ResourcePolicy 的权威指纹比对由 Researchflow 在构造 request 前完成
	// （Worker.validateWorkerResourcePolicySnapshot 在 claim 与 execute 前各校验一次），
	// 模块公开 Port 只做结构校验，不持有 Registry 的权威指纹表。
	result, err := a.next.ExecuteStage(ctx, toPortRequest(request))
	if err != nil {
		return StageExecutionResult{}, err
	}
	return toInternalResult(result), nil
}

// toPortRequest 只做字段映射，不重新计算时间、不改写参数，也不创建新的数据引用。
// 切片会复制一份，避免调用方和接收方意外修改同一块底层数组。
func toPortRequest(request StageExecutionRequest) stageport.StageExecutionRequest {
	return stageport.StageExecutionRequest{
		RunRef:                 request.Run.Ref,
		StageRef:               request.Stage.Ref,
		StageCode:              request.Stage.Code,
		AttemptRef:             request.Attempt.Ref,
		AuthenticatedCallerRef: request.AuthenticatedCallerRef,
		Parameters:             request.Parameters,
		InputSnapshotRefs:      append([]string(nil), request.InputSnapshotRefs...),
		SystemAsOf:             request.SystemAsOf,
		DeadlineAt:             request.DeadlineAt,
		CorrelationID:          request.CorrelationID,
		ResourcePolicy: stageport.ResourcePolicySnapshot{
			PolicyRef:                 request.ResourcePolicy.PolicyRef,
			PolicyFingerprint:         request.ResourcePolicy.PolicyFingerprint,
			AllowedProviderCodes:      append([]string(nil), request.ResourcePolicy.AllowedProviderCodes...),
			AllowedSourceEndpointRefs: append([]string(nil), request.ResourcePolicy.AllowedSourceEndpointRefs...),
		},
	}
}

// toInternalResult 把公开 Port 的执行回执转换为 Worker 内部使用的类型。
// 这里不生成 OutputRef；结果身份由 Worker 在验证通过后统一创建。
func toInternalResult(result stageport.StageExecutionResult) StageExecutionResult {
	out := StageExecutionResult{
		AttemptStatus:  domain.AttemptStatus(result.AttemptStatus),
		StageStatus:    domain.StageStatus(result.StageStatus),
		DiagnosticRefs: append([]string(nil), result.DiagnosticRefs...),
		ReasonCodes:    append([]string(nil), result.ReasonCodes...),
		QualityStatus:  result.QualityStatus,
		RiskDecision:   result.RiskDecision,
		FaultRef:       result.FaultRef,
		RetryAt:        result.RetryAt,
	}
	if result.ProviderResult != nil {
		out.ProviderResult = &stageoutput.ProviderResult{
			OutputType:     result.ProviderResult.OutputType,
			SchemaVersion:  result.ProviderResult.SchemaVersion,
			Payload:        result.ProviderResult.Payload,
			QualitySummary: result.ProviderResult.QualitySummary,
			DiagnosticRefs: append([]string(nil), result.ProviderResult.DiagnosticRefs...),
		}
	}
	return out
}

// PortResourcePolicySnapshot 把公开资源策略快照转换为内部 Snapshot，
// 供组合根在适配公开快照时复用，避免在 Server 侧复制类型定义。
func PortResourcePolicySnapshot(snapshot stageport.ResourcePolicySnapshot) resourcepolicy.Snapshot {
	return resourcepolicy.Snapshot{
		PolicyRef:                 snapshot.PolicyRef,
		PolicyFingerprint:         snapshot.PolicyFingerprint,
		AllowedProviderCodes:      append([]string(nil), snapshot.AllowedProviderCodes...),
		AllowedSourceEndpointRefs: append([]string(nil), snapshot.AllowedSourceEndpointRefs...),
	}
}

// ResourcePolicySnapshotToPort 把内部 Snapshot 转换为公开 DTO，
// 供组合根把 Researchflow 快照交给模块公开 Port 时使用。
func ResourcePolicySnapshotToPort(snapshot resourcepolicy.Snapshot) stageport.ResourcePolicySnapshot {
	return stageport.ResourcePolicySnapshot{
		PolicyRef:                 snapshot.PolicyRef,
		PolicyFingerprint:         snapshot.PolicyFingerprint,
		AllowedProviderCodes:      append([]string(nil), snapshot.AllowedProviderCodes...),
		AllowedSourceEndpointRefs: append([]string(nil), snapshot.AllowedSourceEndpointRefs...),
	}
}

// BuildStageOutputRegistry 把模块公开的 OutputRegistryDescriptor 构造为内部 Registry。
// 模块只声明公开契约，Registry 的构造与不可变性由 Researchflow 拥有。
func BuildStageOutputRegistry(descriptor stageport.OutputRegistryDescriptor) (*stageoutput.Registry, error) {
	entries := make([]stageoutput.Entry, 0, len(descriptor.Entries))
	for _, item := range descriptor.Entries {
		entries = append(entries, stageoutput.Entry{
			StageCode:               item.StageCode,
			OutputType:              item.OutputType,
			SchemaVersion:           item.SchemaVersion,
			PayloadSchemaRef:        item.PayloadSchemaRef,
			QualitySummarySchemaRef: item.QualitySummarySchemaRef,
			PayloadValidator:        stageoutput.ValidatorFunc(item.PayloadValidator),
			QualitySummaryValidator: stageoutput.ValidatorFunc(item.QualitySummaryValidator),
		})
	}
	return stageoutput.NewRegistry(descriptor.Version, entries)
}

var _ StageExecutor = stagePortAdapter{}
