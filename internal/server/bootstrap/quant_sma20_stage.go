package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

// 模板身份常量指向 researchflow/bootstrap 的权威定义。
const (
	quantSMA20WorkflowTemplateRef     = researchflowbootstrap.QuantSMA20WorkflowTemplateRef
	quantSMA20WorkflowTemplateVersion = researchflowbootstrap.QuantSMA20WorkflowTemplateVersion
	quantSMA20RetryPolicyRef          = researchflowbootstrap.QuantSMA20RetryPolicyRef
)

type quantSMA20StageComposition struct {
	adapter          *quantstagecontract.SMA20Adapter
	repository       quantbootstrap.ResultRepository
	executor         researchflowapplication.StageExecutor
	registry         *researchflowbootstrap.StageOutputRegistry
	parameterSchemas *researchflowbootstrap.ParameterSchemaStore
	applicability    researchflowbootstrap.ApplicabilityEvaluator
	providerCodes    []string
}

func newQuantSMA20StageComposition(
	dataModule *marketdatabootstrap.Module,
	repository quantbootstrap.ResultRepository,
) (*quantSMA20StageComposition, error) {
	if dataModule == nil {
		return nil, errors.New("Quant SMA20 Stage requires the Data Module")
	}
	allowedProviderCodes := quantDailyBarsProviderCodes(dataModule, quantbootstrap.QuantProviderCode)
	if len(allowedProviderCodes) == 0 {
		return nil, nil
	}
	dataAdapter, err := newQuantDataSnapshotAdapter(dataModule)
	if err != nil {
		return nil, fmt.Errorf("create Quant Data Snapshot adapter: %w", err)
	}
	adapter, err := quantbootstrap.NewSMA20StageAdapter(
		dataAdapter, dataAdapter, repository, func() time.Time { return time.Now().UTC() },
	)
	if err != nil {
		return nil, fmt.Errorf("create Quant SMA20 Stage through Quant Bootstrap: %w", err)
	}
	registry, err := researchflowapplication.BuildStageOutputRegistry(quantbootstrap.SMA20StageOutputDescriptor())
	if err != nil {
		return nil, fmt.Errorf("create Quant SMA20 Output Registry: %w", err)
	}

	return &quantSMA20StageComposition{
		adapter:       adapter,
		repository:    repository,
		executor:      quantSMA20StageExecutor{adapter: adapter},
		registry:      registry,
		providerCodes: append([]string(nil), allowedProviderCodes...),
	}, nil
}

// Server 侧只保留薄转发：模板规则与 fail-closed preflight 归 Researchflow 模块所有。
func buildQuantSMA20WorkflowTemplate(stage *quantSMA20StageComposition, policies *researchflowbootstrap.ResourcePolicyStore) (researchflowbootstrap.WorkflowTemplate, error) {
	return researchflowbootstrap.BuildQuantSMA20WorkflowTemplate(
		stage.registry, policies, stage.parameterSchemas, stage.applicability,
		researchflowbootstrap.QuantStageTemplateIdentity{
			RegistryVersion:         quantbootstrap.SMA20StageOutputRegistryVersion,
			StageCode:               quantbootstrap.QuantSMA20StageCode,
			OutputType:              quantbootstrap.SMA20OutputType,
			SchemaVersion:           quantbootstrap.SMA20SchemaVersion,
			PayloadSchemaRef:        quantbootstrap.SMA20PayloadSchemaRef,
			QualitySummarySchemaRef: quantbootstrap.SMA20QualitySchemaRef,
			ProviderCode:            quantbootstrap.SMA20ProviderCode,
		},
	)
}

type quantSMA20StageAdapter = quantbootstrap.SMA20StageAdapter

type quantSMA20StageExecutor struct{ adapter quantSMA20StageAdapter }

func (executor quantSMA20StageExecutor) ExecuteStage(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
	next, err := quantbootstrap.NewQuantSMA20StageExecutor(executor.adapter)
	if err != nil {
		return researchflowapplication.StageExecutionResult{}, err
	}
	return researchflowapplication.AdaptStagePortExecutor(next).ExecuteStage(ctx, request)
}

func resolveQuantDailyBarsProviders(snapshot researchflowbootstrap.ResourcePolicySnapshot) ([]string, error) {
	return quantbootstrap.ResolveQuantDailyBarsProviders(researchflowapplication.ResourcePolicySnapshotToPort(snapshot))
}

func ensureQuantJSONEOF(decoder *json.Decoder) error {
	return quantbootstrap.EnsureQuantJSONEOF(decoder)
}

func containsQuantProviderCode(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
