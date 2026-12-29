package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantregistry "example.com/stock-analysis-flow/internal/quant/registry"
	quantstrategy "example.com/stock-analysis-flow/internal/quant/research/strategy"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	quantstorage "example.com/stock-analysis-flow/internal/quant/storage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

const (
	QuantStrategyEvaluationStageCode        = quantapplication.StrategyEvaluationStageCode
	quantStrategyEvaluationOutputType       = quantstage.StrategyEvaluationOutputType
	quantStrategyEvaluationSchemaVersion    = quantstage.StrategyEvaluationSchemaVersion
	quantStrategyEvaluationRegistryVersion  = "2.1.0"
	quantStrategyEvaluationPayloadSchemaRef = "doc/quant/schema/QNT-QSR-005-strategy-evaluation-stage-output-2.0.0.schema.json"
	quantStrategyEvaluationQualitySchemaRef = "doc/quant/schema/QNT-QSR-005-strategy-evaluation-quality-summary-2.0.0.schema.json"
)

type strategyEvaluationUseCase interface {
	ExecuteForStageWithDefinition(context.Context, string, string, string, uint64, quantstrategy.Definition) (quantapplication.StrategyEvaluationResult, error)
}

type strategyEvaluationStageParameters struct {
	StrategyRef        string          `json:"strategy_ref"`
	StrategyVersion    uint64          `json:"strategy_version"`
	StrategyDefinition json.RawMessage `json:"strategy_definition"`
}

type strategyEvaluationStageExecutor struct {
	evaluator strategyEvaluationUseCase
}

// ExecuteStage 使用 Run 输入中冻结的策略定义；实际指标由 Quant 从当前 Run 已保存的结果中读取。
// 评估结果由 Researchflow 保存为 Stage Output，不会写入 quant_results。
func (executor strategyEvaluationStageExecutor) ExecuteStage(
	ctx context.Context, request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	if executor.evaluator == nil || ctx == nil || request.StageCode != QuantStrategyEvaluationStageCode {
		return stageport.StageExecutionResult{}, errors.New("Quant strategy evaluation Stage is unavailable")
	}
	var parameters strategyEvaluationStageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parameters); err != nil ||
		ensureQuantJSONEOF(decoder) != nil ||
		parameters.StrategyRef == "" || parameters.StrategyVersion == 0 {
		return quantStageFailed(request, "quant_strategy_invalid_parameters", errors.New("strategy_ref and strategy_version are required and unknown fields are rejected")), nil
	}

	// 应用层会检查当前 Stage 属于这个 Run 且正在执行，再读取可信 Quant Result。
	var definition quantstrategy.Definition
	if len(parameters.StrategyDefinition) == 0 || json.Unmarshal(parameters.StrategyDefinition, &definition) != nil {
		return quantStageFailed(request, "quant_strategy_invalid_parameters", errors.New("strategy_definition snapshot is required")), nil
	}
	evaluation, err := executor.evaluator.ExecuteForStageWithDefinition(
		ctx, request.RunRef, request.StageRef, parameters.StrategyRef, parameters.StrategyVersion, definition,
	)
	if err != nil {
		return quantStageFailed(request, "quant_strategy_evaluation_failed", err), nil
	}
	payload, err := json.Marshal(evaluation)
	if err != nil {
		return quantStageFailed(request, "quant_strategy_output_encoding_failed", err), nil
	}
	quality, err := json.Marshal(quantstage.StrategyEvaluationQualitySummary{
		Status: string(evaluation.Status), EntryStatus: string(evaluation.EntryStatus),
		ExitStatus: string(evaluation.ExitStatus), Rules: len(evaluation.RuleResults),
	})
	if err != nil {
		return quantStageFailed(request, "quant_strategy_quality_encoding_failed", err), nil
	}
	output := &stageport.ProviderResult{
		OutputType: quantStrategyEvaluationOutputType, SchemaVersion: quantStrategyEvaluationSchemaVersion,
		Payload: payload, QualitySummary: quality,
	}
	if evaluation.Status == quantapplication.StrategyEvaluationNotEvaluable {
		return stageport.StageExecutionResult{
			AttemptStatus: stageport.AttemptDegraded, StageStatus: stageport.StageDegraded,
			ProviderResult: output, QualityStatus: "degraded",
			ReasonCodes: []string{"quant_strategy_not_evaluable"},
		}, nil
	}
	return stageport.StageExecutionResult{
		AttemptStatus: stageport.AttemptSucceeded, StageStatus: stageport.StageSucceeded,
		ProviderResult: output, QualityStatus: "valid",
	}, nil
}

// ConfigureStrategyEvaluation 在 Run/Stage Reader 和可信 Quant Result Reader 就绪后调用。
// 策略仓库、Evaluator 和 Stage Executor 都由 Quant 自己创建，Server 只提供现有读取端口。
func (c *ResearchflowCapabilities) ConfigureStrategyEvaluation(
	runs quantcontract.RunStageReader,
	results quantcontract.GetResultsForRun,
) error {
	if c == nil || c.db == nil || runs == nil || results == nil {
		return errors.New("Quant strategy evaluation dependencies are incomplete")
	}
	if c.strategyEvaluationConfigured {
		return errors.New("Quant strategy evaluation is already configured")
	}
	repository, err := quantstorage.NewMySQLStrategyRepository(c.db)
	if err != nil {
		return fmt.Errorf("create Quant strategy repository: %w", err)
	}
	definitions, err := quantapplication.NewStrategyDefinitionsService(repository, timeNowUTC)
	if err != nil {
		return fmt.Errorf("create Quant strategy definitions service: %w", err)
	}
	metricRegistry, err := quantregistry.NewProductionRegistry()
	if err != nil {
		return fmt.Errorf("create Quant strategy metric Registry: %w", err)
	}
	evaluator, err := quantapplication.NewStrategyEvaluator(metricRegistry)
	if err != nil {
		return fmt.Errorf("create Quant strategy Evaluator: %w", err)
	}
	useCase, err := quantapplication.NewEvaluateStrategyForRun(definitions, runs, results, evaluator)
	if err != nil {
		return fmt.Errorf("create Quant Run strategy evaluation use case: %w", err)
	}
	backtester, err := quantapplication.NewStrategyBacktester(evaluator)
	if err != nil {
		return fmt.Errorf("create Quant daily backtest application: %w", err)
	}

	c.declaration.Stages = append(c.declaration.Stages, stageport.StageCapability{
		Registration: stageport.Registration{
			StageCode: QuantStrategyEvaluationStageCode,
			Executor:  strategyEvaluationStageExecutor{evaluator: useCase},
		},
		ServiceIdentity: &stageport.ServiceIdentityRequirement{
			PrincipalRef: QuantServicePrincipalRef, RequiredScopes: []string{QuantDataReadScope},
		},
	})
	c.declaration.OutputRegistries = append(c.declaration.OutputRegistries, StrategyEvaluationOutputDescriptor())

	// 日线回测需要完整 OHLC 快照的创建与授权读取能力；缺少任一端口时不发布半成品 Stage。
	if c.dailyBarsBacktestCreator != nil && c.dailyBarsBacktestReader != nil {
		c.declaration.Stages = append(c.declaration.Stages, stageport.StageCapability{
			Registration: stageport.Registration{
				StageCode: QuantDailyBacktestStageCode,
				Executor: dailyBacktestStageExecutor{
					creator: c.dailyBarsBacktestCreator, reader: c.dailyBarsBacktestReader,
					backtester: backtester,
				},
			},
			ServiceIdentity: &stageport.ServiceIdentityRequirement{
				PrincipalRef: QuantServicePrincipalRef, RequiredScopes: []string{QuantDataReadScope},
			},
			ResourcePolicyRefs: []string{stageport.QuantDailyBarsProvidersRef},
		})
		c.declaration.OutputRegistries = append(c.declaration.OutputRegistries, DailyBacktestOutputDescriptor())
	}
	c.strategyDefinitions = definitions
	c.strategyEvaluationConfigured = true
	return nil
}

// StrategyEvaluationOutputDescriptor 返回策略评估 Stage 的公开输出契约，供 Server 授权读取时复用同一份 Schema/校验器定义。
func StrategyEvaluationOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{
		Version: quantStrategyEvaluationRegistryVersion,
		Entries: []stageport.OutputEntry{{
			StageCode:               QuantStrategyEvaluationStageCode,
			OutputType:              quantStrategyEvaluationOutputType,
			SchemaVersion:           quantStrategyEvaluationSchemaVersion,
			PayloadSchemaRef:        quantStrategyEvaluationPayloadSchemaRef,
			QualitySummarySchemaRef: quantStrategyEvaluationQualitySchemaRef,
			PayloadValidator: stageport.PayloadValidator(func(raw json.RawMessage) error {
				return quantstage.ValidateStrategyEvaluationOutputJSON(raw)
			}),
			QualitySummaryValidator: stageport.PayloadValidator(func(raw json.RawMessage) error {
				return quantstage.ValidateStrategyEvaluationQualitySummaryJSON(raw)
			}),
		}},
	}
}

func timeNowUTC() time.Time { return time.Now().UTC() }
