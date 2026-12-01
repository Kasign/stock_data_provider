package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	researchflowexecution "example.com/stock-analysis-flow/internal/researchflow/execution"
	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)


const (
	quantSMA20StageOutputRegistryVersion = "1.1.0"
	quantSMA20PayloadSchemaRef           = "doc/quant/schema/QNT-CTR-005-sma20-stage-output-1.0.0.schema.json"
	quantSMA20QualitySchemaRef           = "doc/quant/schema/QNT-CTR-005-sma20-quality-summary-1.0.0.schema.json"
	quantSMA20WorkflowTemplateRef        = "quant.sma20"
	quantSMA20WorkflowTemplateVersion    = "1.0.0"
	quantSMA20RetryPolicyRef             = "quant.sma20.retry@1.0.0"
)

type quantSMA20StageComposition struct {
	adapter          *quantstage.SMA20Adapter
	repository       quantbootstrap.ResultRepository
	executor         researchflowapplication.StageExecutor
	registry         *stageoutput.Registry
	parameterSchemas *parameterschema.Validator
	applicability    template.ApplicabilityEvaluator
	providerCodes    []string
}

func newQuantSMA20StageComposition(
	dataModule *marketdatabootstrap.Module,
	repository quantbootstrap.ResultRepository,
) (*quantSMA20StageComposition, error) {
	if dataModule == nil {
		return nil, errors.New("Quant SMA20 Stage requires the Data Module")
	}
	allowedProviderCodes := quantDailyBarsProviderCodes(dataModule, quantstage.QuantProviderCode)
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
	registry, err := newQuantSMA20OutputRegistry()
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

// newQuantSMA20OutputRegistry 构建 quant.sma20 的唯一 Output Registry。
// 组合根与契约测试共用本函数，避免测试复制 Entry 掩盖真实注册漂移。
func newQuantSMA20OutputRegistry() (*stageoutput.Registry, error) {
	return stageoutput.NewRegistry(quantSMA20StageOutputRegistryVersion, []stageoutput.Entry{{
		StageCode:               quantstage.SMA20StageCode,
		OutputType:              quantstage.SMA20OutputType,
		SchemaVersion:           quantstage.SMA20SchemaVersion,
		PayloadSchemaRef:        quantSMA20PayloadSchemaRef,
		QualitySummarySchemaRef: quantSMA20QualitySchemaRef,
		PayloadValidator:        stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateSMA20OutputJSON(value) }),
		QualitySummaryValidator: stageoutput.ValidatorFunc(func(value json.RawMessage) error { return quantstage.ValidateSMA20QualitySummaryJSON(value) }),
	}})
}

func buildQuantSMA20WorkflowTemplate(stage *quantSMA20StageComposition, policies *resourcepolicy.Registry) (template.WorkflowTemplate, error) {
	if stage == nil || stage.parameterSchemas == nil || stage.applicability == nil || stage.registry == nil || policies == nil {
		return template.WorkflowTemplate{}, errors.New("Quant SMA20 template prerequisites are incomplete")
	}
	if stage.registry.Version() != quantSMA20StageOutputRegistryVersion {
		return template.WorkflowTemplate{}, fmt.Errorf("Quant SMA20 Output Registry version mismatch: %q", stage.registry.Version())
	}
	if _, err := policies.Resolve(resourcepolicy.QuantDailyBarsProvidersRef, []string{quantstage.SMA20ProviderCode}); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("resolve Quant Data Provider ResourcePolicy: %w", err)
	}
	parameters := json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`)
	schemaSnapshot, err := stage.parameterSchemas.Validate(context.Background(), quantSMA20ParameterSchemaRef, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate Quant SMA20 parameter Schema: %w", err)
	}
	if schemaSnapshot.Ref != quantSMA20ParameterSchemaRef ||
		schemaSnapshot.Version != quantSMA20ParameterSchemaVersion || len(schemaSnapshot.Fingerprint) != 64 {
		return template.WorkflowTemplate{}, errors.New("Quant SMA20 parameter Schema returned an inconsistent immutable snapshot")
	}
	applicable, reason, err := stage.applicability.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: quantSMA20ApplicabilityRuleRef, RuleVersion: quantSMA20ApplicabilityVersion,
	}, parameters)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("evaluate Quant SMA20 applicability rule: %w", err)
	}
	if !applicable || reason != "" {
		return template.WorkflowTemplate{}, errors.New("Quant SMA20 applicability preflight did not accept the validated parameters")
	}
	entry, ok := stage.registry.Entry(quantstage.SMA20StageCode, quantstage.SMA20OutputType, quantstage.SMA20SchemaVersion)
	if !ok || entry.PayloadSchemaRef != quantSMA20PayloadSchemaRef ||
		entry.QualitySummarySchemaRef != quantSMA20QualitySchemaRef ||
		entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
		return template.WorkflowTemplate{}, errors.New("Quant SMA20 Output Registry entry does not match its frozen Stage contract")
	}
	propagation := template.PropagationPolicy{
		OnDegraded: researchflowdomain.PropagateAccept,
		OnSkipped:  researchflowdomain.PropagateFail,
		OnFailed:   researchflowdomain.PropagateFail,
		OnTimedOut: researchflowdomain.PropagateFail,
		OnBlocked:  researchflowdomain.PropagateFail,
	}
	value := template.WorkflowTemplate{
		Ref:                   quantSMA20WorkflowTemplateRef,
		Version:               quantSMA20WorkflowTemplateVersion,
		RequiresHardRiskGate:  false,
		AllowEmptyInputs:      true,
		ParameterSchemaRef:    quantSMA20ParameterSchemaRef,
		OutputRegistryVersion: stage.registry.Version(),
		ResourcePolicyRef:     resourcepolicy.QuantDailyBarsProvidersRef,
		Stages: []template.StageDefinition{{
			Code:         quantstage.SMA20StageCode,
			Required:     true,
			Dependencies: []string{},
			Priority:     0,
			Applicability: template.ApplicabilityRule{
				RuleRef:     quantSMA20ApplicabilityRuleRef,
				RuleVersion: quantSMA20ApplicabilityVersion,
			},
			Retry: template.RetryPolicy{
				Ref:                  quantSMA20RetryPolicyRef,
				MaxAttempts:          1,
				RetryableReasonCodes: []string{},
				Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
				AttemptTimeoutMS:     120000,
			},
			Propagation: propagation,
		}},
	}
	if err := template.Validate(value, nil); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("validate frozen Quant SMA20 workflow template: %w", err)
	}
	return value, nil
}


type quantSMA20StageAdapter = researchflowexecution.SMA20StageAdapter

type quantSMA20StageExecutor struct{ adapter quantSMA20StageAdapter }

func (executor quantSMA20StageExecutor) ExecuteStage(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
	next, err := researchflowexecution.NewQuantSMA20StageExecutor(executor.adapter)
	if err != nil {
		return researchflowapplication.StageExecutionResult{}, err
	}
	return next.ExecuteStage(ctx, request)
}

func resolveQuantDailyBarsProviders(snapshot resourcepolicy.Snapshot) ([]string, error) {
	return researchflowexecution.ResolveQuantDailyBarsProviders(snapshot)
}

func ensureQuantJSONEOF(decoder *json.Decoder) error {
	return researchflowexecution.EnsureQuantJSONEOF(decoder)
}

func containsQuantProviderCode(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
