package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	StrategyVersion   uint64               `json:"strategy_version"`
	StrategyDefinition json.RawMessage    `json:"strategy_definition"`
	Config            quantbacktest.Config `json:"config"`
}

type dailyBacktestApplication interface {
	RunDailyBacktest(context.Context, quantapplication.StrategyDailyBacktestInput) (quantbacktest.Result, error)
}

type dailyBacktestStageExecutor struct {
	creator    quantcontract.DailyBarsBacktestSnapshotCreator
	reader     quantcontract.DailyBarsBacktestSnapshotReader
	strategies quantcontract.StrategyDefinitions
	backtester dailyBacktestApplication
}

type dailyBacktestQualitySummary struct {
	Status             string   `json:"status"`
	TradingDays        int      `json:"trading_days"`
	TradeCount         int      `json:"trade_count"`
	ExcludedBarCount   int      `json:"excluded_bar_count"`
	CoverageSufficient bool     `json:"coverage_sufficient"`
	Warnings           []string `json:"warnings"`
}

// ExecuteStage 从 Data 授权快照读取真实日线，再调用 Quant Application 完成逐日策略求值和模拟。
// 不读取浏览器传入的指标数值，也不把策略 matched 状态直接当成交易动作。
func (executor dailyBacktestStageExecutor) ExecuteStage(
	ctx context.Context, request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	if ctx == nil || executor.creator == nil || executor.reader == nil ||
		executor.strategies == nil || executor.backtester == nil ||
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
		parameters.StrategyRef == "" || parameters.StrategyVersion == 0 || len(parameters.StrategyDefinition) == 0 {
		return quantStageFailed(request, "quant_backtest_invalid_parameters", errors.New("symbol, date range, limit and frozen strategy definition are required")), nil
	}
	if request.SystemAsOf.IsZero() {
		return quantStageFailed(request, "quant_backtest_run_pit_missing", errors.New("Run SystemAsOf is required")), nil
	}

	var definition quantstrategy.Definition
	if err := json.Unmarshal(parameters.StrategyDefinition, &definition); err != nil {
		return quantStageFailed(request, "quant_backtest_strategy_invalid", err), nil
	}
	version := quantstrategy.Version{
		StrategyRef: parameters.StrategyRef, Number: parameters.StrategyVersion, Definition: definition,
	}
	if err := definition.Validate(); err != nil {
		return quantStageFailed(request, "quant_backtest_strategy_invalid", err), nil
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

	hasDegradedBar := false
	excludedDates := make([]string, 0, len(snapshot.Payload.ExcludedBars)+len(snapshot.Payload.Warmup.ExcludedBars))
	metricHistory := make([]quantapplication.StrategyDailyBar, len(snapshot.Payload.Bars))
	for index, bar := range snapshot.Payload.Bars {
		metricHistory[index] = quantapplication.StrategyDailyBar{
			TradeDate: bar.TradeDate, Open: bar.Open, Close: bar.Close, QualityStatus: bar.QualityStatus,
		}
		if bar.QualityStatus == "degraded" {
			hasDegradedBar = true
		}
	}
	warmupHistory := make([]quantapplication.StrategyDailyBar, len(snapshot.Payload.Warmup.Bars))
	warmupDatesWithBars := make(map[string]bool, len(snapshot.Payload.Warmup.Bars))
	for index, bar := range snapshot.Payload.Warmup.Bars {
		warmupHistory[index] = quantapplication.StrategyDailyBar{
			TradeDate: bar.TradeDate, Open: bar.Open, Close: bar.Close, QualityStatus: bar.QualityStatus,
		}
		warmupDatesWithBars[bar.TradeDate] = true
	}
	// 日历中存在但没有可用 OHLC 的日期同样会切断指标窗口，避免跨缺失交易日拼接。
	for _, date := range snapshot.Payload.Warmup.TradingDates {
		if !warmupDatesWithBars[date] {
			excludedDates = append(excludedDates, date)
		}
	}
	for _, excluded := range snapshot.Payload.Warmup.ExcludedBars {
		if excluded.TradeDate != "" {
			excludedDates = append(excludedDates, excluded.TradeDate)
		}
	}
	for _, excluded := range snapshot.Payload.ExcludedBars {
		if excluded.TradeDate != "" {
			excludedDates = append(excludedDates, excluded.TradeDate)
		}
	}
	result, err := executor.backtester.RunDailyBacktest(ctx, quantapplication.StrategyDailyBacktestInput{
		Version: version, SecurityID: parameters.Symbol,
		StartDate: parameters.StartDate, EndDate: parameters.EndDate,
		SystemAsOf: snapshot.SystemAsOf, WarmupBars: warmupHistory, Bars: metricHistory,
		ExcludedDates: excludedDates, Config: parameters.Config,
	})
	if err != nil {
		reasonCode := "quant_backtest_execution_failed"
		switch {
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			reasonCode = "quant_backtest_cancelled"
		case errors.Is(err, quantapplication.ErrStrategyEvaluationInput):
			reasonCode = "quant_backtest_strategy_evaluation_failed"
		case errors.Is(err, quantbacktest.ErrInvalidInput):
			reasonCode = "quant_backtest_engine_failed"
		}
		return quantStageFailed(request, reasonCode, err), nil
	}
	// 当前日线快照只冻结 Run SystemAsOf，不能伪称已还原每个历史日的首次可见版本。
	result.Limitations = append(result.Limitations,
		"历史日线使用本次 Run 的统一 SystemAsOf 快照，未还原每个历史交易日的首次可见版本；事后修订可能影响历史信号。",
		"指标预热使用独立保存的区间前 PIT 日线；预热行情只参与指标计算，不生成区间外决策、成交或权益账本。预热不足时相关指标保持不可评估。",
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
	warmupInput := snapshot.Payload.Warmup
	warmupCoverage := quantstage.DailyBacktestCoverage{
		CalendarQualityStatus: warmupInput.CoverageEvidence.CalendarQualityStatus,
		ExpectedTradingDays:   warmupInput.CoverageEvidence.ExpectedTradingDays,
		RequestedLimit:        warmupInput.CoverageEvidence.RequestedLimit,
		MinimumRequiredBars:   warmupInput.CoverageEvidence.MinimumRequiredBars,
		CoverageBasis:         warmupInput.CoverageEvidence.CoverageBasis,
		CoverageSufficient:    warmupInput.CoverageEvidence.CoverageSufficient,
		Warnings:              append([]string{}, warmupInput.CoverageEvidence.Warnings...),
	}
	warmupSummary := quantstage.DailyBacktestWarmupSummary{
		Status: warmupInput.Status, StartDate: warmupInput.StartDate, EndDate: warmupInput.EndDate,
		TradingCalendarRef:         warmupInput.TradingCalendarRef,
		CoverageTradingCalendarRef: warmupInput.CoverageTradingCalendarRef,
		CalendarQualityStatus:      string(warmupInput.CalendarQualityStatus),
		TradingDayCount:            len(warmupInput.TradingDates), UsableBarCount: len(warmupInput.Bars),
		ExcludedBarCount: len(warmupInput.ExcludedBars), CoverageEvidence: warmupCoverage,
		Warnings: append([]string{}, warmupInput.Warnings...),
	}
	warnings = append(warnings, warmupSummary.Warnings...)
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
	if !coverage.CoverageSufficient || len(excludedBars) > 0 || hasDegradedBar || missingSourceVersion ||
		warmupSummary.Status != "available" {
		qualityStatus = "degraded"
	}
	output := quantstage.DailyBacktestOutput{
		SchemaVersion: quantstage.DailyBacktestSchemaVersion,
		RunRef:        request.RunRef, StrategyRef: version.StrategyRef, StrategyVersion: version.Number,
		Symbol: snapshot.Symbol, StartDate: snapshot.StartDate, EndDate: snapshot.EndDate,
		SystemAsOf: snapshot.SystemAsOf, SnapshotRef: snapshot.SnapshotRef,
		ManifestFingerprint: snapshot.ManifestFingerprint, PayloadFingerprint: snapshot.PayloadFingerprint,
		Sources: sources, AdjustmentBasis: snapshot.AdjustmentBasis, QualityStatus: qualityStatus,
		CoverageEvidence: coverage, Warmup: warmupSummary,
		ExcludedBars: excludedBars, Warnings: warnings,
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
