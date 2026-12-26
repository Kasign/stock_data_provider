package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantbacktest "example.com/stock-analysis-flow/internal/quant/backtest"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantstrategy "example.com/stock-analysis-flow/internal/quant/research/strategy"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

const QuantDailyBacktestStageCode = quantstage.DailyBacktestStageCode

type dailyBacktestStageParameters struct {
	Symbol          string               `json:"symbol"`
	StartDate       string               `json:"start_date"`
	EndDate         string               `json:"end_date"`
	Limit           int                  `json:"limit"`
	StrategyRef     string               `json:"strategy_ref"`
	StrategyVersion uint64               `json:"strategy_version"`
	Config          quantbacktest.Config `json:"config"`
}

type dailyBacktestStageExecutor struct {
	creator    quantcontract.DailyBarsBacktestSnapshotCreator
	reader     quantcontract.DailyBarsBacktestSnapshotReader
	strategies quantcontract.StrategyDefinitions
	evaluator  *quantapplication.StrategyEvaluator
}

type dailyBacktestQualitySummary struct {
	Status             string   `json:"status"`
	TradingDays        int      `json:"trading_days"`
	TradeCount         int      `json:"trade_count"`
	ExcludedBarCount   int      `json:"excluded_bar_count"`
	CoverageSufficient bool     `json:"coverage_sufficient"`
	Warnings           []string `json:"warnings"`
}

// ExecuteStage 从 Data 授权快照读取真实日线，逐日重算策略，再交给纯模拟引擎。
// 不读取浏览器传入的指标数值，也不把策略 matched 状态直接当成交易动作。
func (executor dailyBacktestStageExecutor) ExecuteStage(
	ctx context.Context, request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	if ctx == nil || executor.creator == nil || executor.reader == nil ||
		executor.strategies == nil || executor.evaluator == nil ||
		request.StageCode != QuantDailyBacktestStageCode {
		return stageport.StageExecutionResult{}, errors.New("Quant daily backtest Stage is unavailable")
	}
	if err := ctx.Err(); err != nil {
		return quantStageFailed(request, "quant_backtest_cancelled", err), nil
	}
	providers, err := resolveQuantDailyBarsProviders(request.ResourcePolicy)
	if err != nil {
		return quantStageFailed(request, "quant_backtest_resource_policy_invalid", err), nil
	}
	var parameters dailyBacktestStageParameters
	decoder := json.NewDecoder(bytes.NewReader(request.Parameters))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&parameters); err != nil {
		return quantStageFailed(request, "quant_backtest_invalid_parameters", err), nil
	}
	if err := ensureQuantJSONEOF(decoder); err != nil {
		return quantStageFailed(request, "quant_backtest_invalid_parameters", err), nil
	}
	parameters.Symbol = strings.TrimSpace(parameters.Symbol)
	parameters.StrategyRef = strings.TrimSpace(parameters.StrategyRef)
	if !validPreparationDateRange(parameters.StartDate, parameters.EndDate) ||
		parameters.Limit < 1 || parameters.Limit > 1000 ||
		!validQuantBacktestSymbol(parameters.Symbol) ||
		parameters.StrategyRef == "" || parameters.StrategyVersion == 0 {
		return quantStageFailed(request, "quant_backtest_invalid_parameters", errors.New("symbol, date range, limit and fixed strategy version are required")), nil
	}
	if request.SystemAsOf.IsZero() {
		return quantStageFailed(request, "quant_backtest_run_pit_missing", errors.New("Run SystemAsOf is required")), nil
	}

	version, err := executor.strategies.GetVersion(ctx, parameters.StrategyRef, parameters.StrategyVersion)
	if err != nil {
		return quantStageFailed(request, "quant_backtest_strategy_read_failed", err), nil
	}
	if version.StrategyRef != parameters.StrategyRef || version.Number != parameters.StrategyVersion {
		return quantStageFailed(request, "quant_backtest_strategy_version_mismatch", errors.New("strategy repository returned another version")), nil
	}
	if _, err := quantstrategy.ParseRuleSet(version.Definition.Rules); err != nil {
		return quantStageFailed(request, "quant_backtest_strategy_invalid", err), nil
	}

	// 将 Run 身份传给 Data Adapter，授权快照只属于当前研究 Run。
	ctx = withQuantRunRef(ctx, request.RunRef)
	references, err := executor.creator.CreateDailyBarsBacktestSnapshot(ctx, quantcontract.SnapshotCreateRequest{
		Symbol: parameters.Symbol, StartDate: parameters.StartDate, EndDate: parameters.EndDate,
		Limit: parameters.Limit, SystemAsOf: request.SystemAsOf,
		AllowedProviderCodes: providers,
	})
	if err != nil {
		return quantStageFailed(request, "quant_backtest_snapshot_create_failed", err), nil
	}
	if references.SnapshotRef == "" || references.AuthorizationRef == "" {
		return quantStageFailed(request, "quant_backtest_snapshot_reference_missing", errors.New("Data did not return snapshot and authorization references")), nil
	}
	snapshot, err := executor.reader.ReadAuthorizedDailyBarsBacktestSnapshot(
		ctx, references.SnapshotRef, references.AuthorizationRef, quantcontract.QuantPurposeCode,
	)
	if err != nil {
		return quantStageFailed(request, "quant_backtest_snapshot_read_failed", err), nil
	}
	if snapshot.SnapshotRef != references.SnapshotRef ||
		snapshot.PurposeCode != quantcontract.QuantPurposeCode ||
		snapshot.Symbol != parameters.Symbol ||
		snapshot.StartDate != parameters.StartDate || snapshot.EndDate != parameters.EndDate ||
		snapshot.SystemAsOf != formatStageSystemAsOf(request.SystemAsOf) ||
		snapshot.AdjustmentBasis != "none" ||
		snapshot.Payload.SchemaVersion != quantcontract.DailyBarsBacktestPayloadSchemaVersion ||
		snapshot.Payload.PayloadKind != quantcontract.DailyBarsBacktestPayloadKind ||
		snapshot.Payload.Symbol != parameters.Symbol ||
		snapshot.Payload.StartDate != parameters.StartDate || snapshot.Payload.EndDate != parameters.EndDate ||
		snapshot.Payload.Interval != "1d" || snapshot.Payload.AdjustmentBasis != "none" ||
		(snapshot.Payload.QualityStatus != "valid" && snapshot.Payload.QualityStatus != "degraded") ||
		len(snapshot.Payload.Bars) == 0 || len(snapshot.Sources) == 0 ||
		strings.TrimSpace(snapshot.Payload.CoverageEvidence.CoverageBasis) == "" {
		return quantStageBlocked(request, "quant_backtest_snapshot_not_applicable", errors.New("authorized snapshot identity, quality or coverage is not usable")), nil
	}
	missingSourceVersion := false
	for _, source := range snapshot.Sources {
		if strings.TrimSpace(source.SourceRef) == "" {
			return quantStageBlocked(request, "quant_backtest_snapshot_source_invalid", errors.New("authorized daily-bars snapshot source reference is incomplete")), nil
		}
		if strings.TrimSpace(source.ProviderInterfaceVersion) == "" {
			missingSourceVersion = true
		}
	}

	bars := make([]quantbacktest.Bar, 0, len(snapshot.Payload.Bars))
	evaluations := make([]quantbacktest.RuleGroupEvaluation, 0, len(snapshot.Payload.Bars))
	historyStart := 0
	lastExcludedDate := ""
	hasDegradedBar := false
	excludedDates := make([]string, 0, len(snapshot.Payload.ExcludedBars))
	metricHistory := make([]quantapplication.StrategyDailyBar, len(snapshot.Payload.Bars))
	for index, bar := range snapshot.Payload.Bars {
		metricHistory[index] = quantapplication.StrategyDailyBar{
			TradeDate: bar.TradeDate, Close: bar.Close, QualityStatus: bar.QualityStatus,
		}
	}
	for _, excluded := range snapshot.Payload.ExcludedBars {
		if excluded.TradeDate != "" {
			excludedDates = append(excludedDates, excluded.TradeDate)
		}
	}
	sort.Strings(excludedDates)
	for index, bar := range snapshot.Payload.Bars {
		if err := ctx.Err(); err != nil {
			return quantStageFailed(request, "quant_backtest_cancelled", err), nil
		}
		if bar.TradeDate < parameters.StartDate || bar.TradeDate > parameters.EndDate ||
			(index > 0 && snapshot.Payload.Bars[index-1].TradeDate >= bar.TradeDate) {
			return quantStageFailed(request, "quant_backtest_snapshot_bars_invalid", errors.New("snapshot bars are outside the requested range or not ascending")), nil
		}
		if bar.QualityStatus != "valid" && bar.QualityStatus != "degraded" {
			return quantStageFailed(request, "quant_backtest_snapshot_bar_quality_invalid", fmt.Errorf("bar %s has unsupported quality %q", bar.TradeDate, bar.QualityStatus)), nil
		}
		if bar.QualityStatus == "degraded" {
			hasDegradedBar = true
		}
		// 已知被 Data 排除的交易日会切断指标窗口，避免跨越坏 OHLC 日线拼出连续样本。
		for _, excludedDate := range excludedDates {
			if excludedDate > lastExcludedDate && excludedDate > previousBacktestDate(snapshot.Payload.Bars, index) && excludedDate < bar.TradeDate {
				historyStart = index
				lastExcludedDate = excludedDate
			}
		}
		bars = append(bars, quantbacktest.Bar{TradeDate: bar.TradeDate, Open: bar.Open, Close: bar.Close})
		evaluation, evalErr := executor.evaluator.EvaluateDailyBars(
			version, parameters.Symbol, bar.TradeDate, snapshot.SystemAsOf,
			metricHistory[historyStart:index+1],
		)
		if evalErr != nil {
			return quantStageFailed(request, "quant_backtest_strategy_evaluation_failed", evalErr), nil
		}
		evaluations = append(evaluations, quantbacktest.RuleGroupEvaluation{
			TradeDate:   bar.TradeDate,
			EntryStatus: quantbacktest.EvaluationStatus(evaluation.EntryStatus),
			ExitStatus:  quantbacktest.EvaluationStatus(evaluation.ExitStatus),
			EntryReason: dailyBacktestGroupReason(evaluation.RuleResults, "entry"),
			ExitReason:  dailyBacktestGroupReason(evaluation.RuleResults, "exit"),
		})
	}
	result, err := quantbacktest.RunWithRuleGroups(bars, evaluations, parameters.Config)
	if err != nil {
		return quantStageFailed(request, "quant_backtest_engine_failed", err), nil
	}
	// 当前日线快照只冻结 Run SystemAsOf，不能伪称已还原每个历史日的首次可见版本。
	result.Limitations = append(result.Limitations,
		"历史日线使用本次 Run 的统一 SystemAsOf 快照，未还原每个历史交易日的首次可见版本；事后修订可能影响历史信号。",
		"指标预热仅使用请求区间内的日线；区间开始时不足指标窗口的交易日会保持不可评估，不会自动补取区间之前的行情。",
		"回测只模拟策略规则，不生成 RiskDecision 或真实交易授权；风险门槛不能被策略评分或回测收益替代。")

	qualityStatus := snapshot.Payload.QualityStatus
	warnings := append([]string{}, snapshot.Payload.Warnings...)
	if missingSourceVersion {
		warnings = append(warnings, "部分行情来源未提供 Provider 接口版本，结果已降级标记。")
	}
	coverageInput := snapshot.Payload.CoverageEvidence
	coverage := quantstage.DailyBacktestCoverage{
		CalendarQualityStatus: coverageInput.CalendarQualityStatus,
		ExpectedTradingDays:   coverageInput.ExpectedTradingDays, RequestedLimit: coverageInput.RequestedLimit,
		MinimumRequiredBars: coverageInput.MinimumRequiredBars, CoverageBasis: coverageInput.CoverageBasis,
		CoverageSufficient: coverageInput.CoverageSufficient,
		Warnings:           append([]string{}, coverageInput.Warnings...),
	}
	warnings = append(warnings, coverage.Warnings...)
	excludedBars := make([]quantstage.DailyBacktestExcludedBar, 0, len(snapshot.Payload.ExcludedBars))
	for _, excluded := range snapshot.Payload.ExcludedBars {
		excludedBars = append(excludedBars, quantstage.DailyBacktestExcludedBar{
			TradeDate: excluded.TradeDate, SourceRef: excluded.SourceRef, Reason: excluded.Reason,
		})
	}
	sources := make([]quantstage.DailyBacktestSource, 0, len(snapshot.Sources))
	for _, source := range snapshot.Sources {
		sources = append(sources, quantstage.DailyBacktestSource{
			SourceRef: source.SourceRef, SourceVersion: source.SourceVersion,
			ProviderInterfaceVersion: source.ProviderInterfaceVersion,
		})
	}
	if !coverage.CoverageSufficient || len(excludedBars) > 0 || hasDegradedBar || missingSourceVersion {
		qualityStatus = "degraded"
	}
	output := quantstage.DailyBacktestOutput{
		SchemaVersion: quantstage.DailyBacktestSchemaVersion,
		RunRef:        request.RunRef, StrategyRef: version.StrategyRef, StrategyVersion: version.Number,
		Symbol: snapshot.Symbol, StartDate: snapshot.StartDate, EndDate: snapshot.EndDate,
		SystemAsOf: snapshot.SystemAsOf, SnapshotRef: snapshot.SnapshotRef,
		ManifestFingerprint: snapshot.ManifestFingerprint, PayloadFingerprint: snapshot.PayloadFingerprint,
		Sources: sources, AdjustmentBasis: snapshot.AdjustmentBasis, QualityStatus: qualityStatus,
		CoverageEvidence: coverage,
		ExcludedBars:     excludedBars, Warnings: warnings,
		Config: parameters.Config, Result: result,
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return quantStageFailed(request, "quant_backtest_output_encoding_failed", err), nil
	}
	qualityJSON, err := json.Marshal(dailyBacktestQualitySummary{
		Status: qualityStatus, TradingDays: len(result.Daily), TradeCount: len(result.Trades),
		ExcludedBarCount:   len(excludedBars),
		CoverageSufficient: coverage.CoverageSufficient,
		Warnings:           warnings,
	})
	if err != nil {
		return quantStageFailed(request, "quant_backtest_quality_encoding_failed", err), nil
	}
	providerResult := &stageport.ProviderResult{
		OutputType:    quantstage.DailyBacktestOutputType,
		SchemaVersion: quantstage.DailyBacktestSchemaVersion,
		Payload:       payload, QualitySummary: qualityJSON,
	}
	if qualityStatus == "degraded" {
		return stageport.StageExecutionResult{
			AttemptStatus: stageport.AttemptDegraded, StageStatus: stageport.StageDegraded,
			ProviderResult: providerResult, QualityStatus: qualityStatus,
			ReasonCodes: []string{"quant_backtest_input_degraded"},
		}, nil
	}
	return stageport.StageExecutionResult{
		AttemptStatus: stageport.AttemptSucceeded, StageStatus: stageport.StageSucceeded,
		ProviderResult: providerResult, QualityStatus: qualityStatus,
	}, nil
}

func dailyBacktestGroupReason(results []quantapplication.StrategyRuleResult, group string) string {
	reasons := make([]string, 0, len(results))
	for _, result := range results {
		if result.Group != group || result.Reason == "" {
			continue
		}
		reasons = append(reasons, result.RuleID+":"+result.Reason)
	}
	return strings.Join(reasons, ",")
}

func previousBacktestDate(bars []quantcontract.DailyBarsBacktestBar, index int) string {
	if index == 0 {
		return ""
	}
	return bars[index-1].TradeDate
}

// validQuantBacktestSymbol 校验 A 股证券代码格式，避免把任意字符串传入 Data 查询。
func validQuantBacktestSymbol(value string) bool {
	if len(value) != 9 || value[6] != '.' {
		return false
	}
	for _, digit := range value[:6] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	suffix := value[7:]
	return suffix == "SH" || suffix == "SZ" || suffix == "BJ"
}
