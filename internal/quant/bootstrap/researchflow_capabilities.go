package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/quant/storage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

const (
	QuantDailyBarsProvidersRef = stageport.QuantDailyBarsProvidersRef
	QuantServicePrincipalRef   = "quant"
	QuantDataReadScope         = "data:read"
)

var ErrMixedRunTargetSecurity = errors.New("quant.researchflow.mixed_run_target_security")

// ResearchflowDependencies are the stable cross-module ports and shared resources
// needed to assemble Quant's Researchflow-facing capabilities. Data adapters remain
// Root-owned bridges; Quant owns all four Stage adapters and their Executors.
type ResearchflowDependencies struct {
	DB                               *sql.DB
	resultRepository                 resultRepository
	DailyBarsSnapshotCreator         quantcontract.DailyBarsCloseSeriesSnapshotCreator
	DailyBarsBacktestSnapshotCreator quantcontract.DailyBarsBacktestSnapshotCreator
	DailyBarsBacktestSnapshotReader  quantcontract.DailyBarsBacktestSnapshotReader
	CloseSeriesSnapshotReader        quantcontract.CloseSeriesSnapshotReader
	TradingFactsSnapshotCreator      quantcontract.TradingFactsSnapshotCreator
	TradingFactsReader               quantcontract.TradingFactsReader
	TradingFactsPreparer             quantcontract.TradingFactsPreparer
	OrderBookFactsPreparer           quantcontract.OrderBookFactsPreparer
	LimitPoolFactsPreparer           quantcontract.LimitPoolFactsPreparer
	DailyBarsPreparer                marketdataapp.DailyBarsV2Reader
	OrderBookSnapshotCreator         quantcontract.OrderBookSnapshotCreator
	OrderBookFactsReader             quantcontract.OrderBookFactsReader
	LimitPoolSnapshotCreator         quantcontract.LimitPoolSnapshotCreator
	LimitPoolFactsReader             quantcontract.LimitPoolFactsReader
	RiskDecisionIDs                  quantcontract.RiskDecisionIDGenerator
	Now                              func() time.Time
	DailyBarsProviderCodes           []string
	ResearchDataSnapshotCreator      quantcontract.ResearchDataSnapshotCreator
	ResearchDataSnapshotReader       quantcontract.ResearchDataSnapshotReader
	ResearchDataSnapshotBatchCreator quantcontract.ResearchDataSnapshotBatchCreator
	ResearchDataSnapshotBatchReader  quantcontract.ResearchDataSnapshotBatchReader
}

// ResearchflowCapabilities is the complete Quant-owned Stage capability declaration.
type ResearchflowCapabilities struct {
	declaration                      stageport.ModuleCapabilities
	now                              func() time.Time // 用于判断目标交易日是否为当前上海日期。
	db                               *sql.DB
	repository                       resultRepository
	tradingFactsPreparer             quantcontract.TradingFactsPreparer
	orderBookFactsPreparer           quantcontract.OrderBookFactsPreparer
	limitPoolFactsPreparer           quantcontract.LimitPoolFactsPreparer
	dailyBarsPreparer                marketdataapp.DailyBarsV2Reader
	dailyBarsBacktestCreator         quantcontract.DailyBarsBacktestSnapshotCreator
	dailyBarsBacktestReader          quantcontract.DailyBarsBacktestSnapshotReader
	researchDataSnapshotCreator      quantcontract.ResearchDataSnapshotCreator
	researchDataSnapshotReader       quantcontract.ResearchDataSnapshotReader
	researchDataSnapshotBatchCreator quantcontract.ResearchDataSnapshotBatchCreator
	researchDataSnapshotBatchReader  quantcontract.ResearchDataSnapshotBatchReader
	strategyEvaluationConfigured     bool                              // 防止同一 Quant 能力集合重复注册策略 Stage。
	strategyDefinitions              quantcontract.StrategyDefinitions // Server Owner API 复用同一个 Quant 策略定义服务.
}

// NewResearchflowCapabilities assembles SMA20, Factor, Trend and Risk when Data
// announces at least one DailyBars provider. Quant does not keep its own provider
// allowlist: the Data inventory is exposed verbatim, so a provider enabled in Data
// is consumable without a Quant-side code change. With no announced provider,
// Quant declares no Researchflow capabilities and no partial Risk-only setup.
func NewResearchflowCapabilities(dependencies ResearchflowDependencies) (*ResearchflowCapabilities, error) {
	providerCodes := make([]string, 0, len(dependencies.DailyBarsProviderCodes))
	seenProviders := make(map[string]struct{}, len(dependencies.DailyBarsProviderCodes))
	for _, code := range dependencies.DailyBarsProviderCodes {
		if strings.TrimSpace(code) == "" || code != strings.TrimSpace(code) {
			return nil, fmt.Errorf("Quant DailyBars provider inventory contains an invalid Provider Code %q", code)
		}
		if _, duplicate := seenProviders[code]; duplicate {
			return nil, fmt.Errorf("Quant DailyBars provider inventory contains duplicate Provider Code %q", code)
		}
		seenProviders[code] = struct{}{}
		providerCodes = append(providerCodes, code)
	}
	if (dependencies.ResearchDataSnapshotCreator == nil) != (dependencies.ResearchDataSnapshotReader == nil) {
		return nil, errors.New("Quant ResearchData Snapshot Creator and Reader must be supplied together")
	}
	if (dependencies.ResearchDataSnapshotBatchCreator == nil) != (dependencies.ResearchDataSnapshotBatchReader == nil) {
		return nil, errors.New("Quant ResearchData Snapshot Batch Creator and Reader must be supplied together")
	}
	if len(providerCodes) == 0 {
		return nil, nil
	}
	if dependencies.DailyBarsSnapshotCreator == nil || dependencies.CloseSeriesSnapshotReader == nil ||
		dependencies.TradingFactsSnapshotCreator == nil || dependencies.TradingFactsReader == nil ||
		dependencies.TradingFactsPreparer == nil || dependencies.OrderBookSnapshotCreator == nil || dependencies.OrderBookFactsReader == nil ||
		dependencies.LimitPoolSnapshotCreator == nil || dependencies.LimitPoolFactsReader == nil ||
		dependencies.RiskDecisionIDs == nil || dependencies.Now == nil ||
		(dependencies.DB == nil && dependencies.resultRepository == nil) {
		return nil, errors.New("Quant Researchflow Bootstrap dependencies are incomplete")
	}
	sort.Strings(providerCodes)

	repository := dependencies.resultRepository
	if repository == nil {
		var err error
		repository, err = storage.NewMySQLRepository(dependencies.DB)
		if err != nil {
			return nil, fmt.Errorf("create Quant-owned Result Repository: %w", err)
		}
	}
	// 三个日线 Stage 共享同一个 Run-scoped Creator；只复用请求覆盖范围足够的真实 PIT 快照。
	dailyBarsSnapshotCreator := newRunScopedDailyBarsSnapshotCreator(dependencies.DailyBarsSnapshotCreator, time.Now)
	smaAdapter, err := newSMA20StageAdapter(
		dailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		repository,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant SMA20 Stage adapter: %w", err)
	}
	factorAdapter, err := newFactorStageAdapter(
		dailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		repository,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Factor Stage adapter: %w", err)
	}
	trendAdapter, err := newTrendStageAdapter(
		dailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		repository,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Trend Stage adapter: %w", err)
	}
	riskAdapter, err := newRiskStageAdapter(
		dependencies.TradingFactsSnapshotCreator, dependencies.TradingFactsReader,
		dependencies.OrderBookSnapshotCreator, dependencies.OrderBookFactsReader,
		dependencies.LimitPoolSnapshotCreator, dependencies.LimitPoolFactsReader,
		dependencies.RiskDecisionIDs, repository, dependencies.Now,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Risk Stage adapter: %w", err)
	}

	smaExecutor, err := newQuantSMA20StageExecutor(smaAdapter)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant SMA20 Stage executor: %w", err)
	}
	factorExecutor, err := newQuantFactorStageExecutor(factorAdapter)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Factor Stage executor: %w", err)
	}
	trendExecutor, err := newQuantTrendStageExecutor(trendAdapter)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Trend Stage executor: %w", err)
	}
	riskExecutor, err := newQuantRiskStageExecutor(riskAdapter)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Risk Stage executor: %w", err)
	}

	identity := func() *stageport.ServiceIdentityRequirement {
		return &stageport.ServiceIdentityRequirement{
			PrincipalRef:   QuantServicePrincipalRef,
			RequiredScopes: []string{QuantDataReadScope},
		}
	}
	declaration := stageport.ModuleCapabilities{
		ModuleCode: "quant",
		Stages: []stageport.StageCapability{
			{Registration: stageport.Registration{StageCode: QuantSMA20StageCode, Executor: smaExecutor}, ResourcePolicyRefs: []string{QuantDailyBarsProvidersRef}, ServiceIdentity: identity()},
			{Registration: stageport.Registration{StageCode: QuantFactorStageCode, Executor: factorExecutor}, ResourcePolicyRefs: []string{QuantDailyBarsProvidersRef}, ServiceIdentity: identity()},
			{Registration: stageport.Registration{StageCode: QuantTrendStageCode, Executor: trendExecutor}, ResourcePolicyRefs: []string{QuantDailyBarsProvidersRef}, ServiceIdentity: identity()},
			{Registration: stageport.Registration{StageCode: QuantRiskStageCode, Executor: riskExecutor}, ResourcePolicyRefs: []string{QuantDailyBarsProvidersRef}, ServiceIdentity: identity()},
		},
		OutputRegistries: []stageport.OutputRegistryDescriptor{
			sma20StageOutputDescriptor(), factorStageOutputDescriptor(),
			trendStageOutputDescriptor(), riskStageOutputDescriptor(),
		},
		ResourceInventories: []stageport.ResourceInventory{{
			PolicyRef: QuantDailyBarsProvidersRef,
			Kind:      stageport.ResourceInventoryProviderCodes,
			Values:    append([]string(nil), providerCodes...),
		}},
	}
	// 横截面因子研究仅在对应 Data Snapshot Creator/Reader 完整装配时发布；
	// 不影响只部署单证券 Quant Stage 的既有环境。
	if dependencies.ResearchDataSnapshotCreator != nil {
		adapter, adapterErr := newFactorResearchStageAdapter(
			dependencies.ResearchDataSnapshotCreator, dependencies.ResearchDataSnapshotReader, repository,
		)
		if adapterErr != nil {
			return nil, fmt.Errorf("assemble Quant FactorResearch Stage adapter: %w", adapterErr)
		}
		executor, executorErr := newQuantFactorResearchStageExecutor(adapter)
		if executorErr != nil {
			return nil, fmt.Errorf("assemble Quant FactorResearch Stage executor: %w", executorErr)
		}
		declaration.Stages = append(declaration.Stages, stageport.StageCapability{
			Registration:       stageport.Registration{StageCode: quantstage.FactorResearchStageCode, Executor: executor},
			ResourcePolicyRefs: []string{QuantDailyBarsProvidersRef}, ServiceIdentity: identity(),
		})
		declaration.OutputRegistries = append(declaration.OutputRegistries, factorResearchStageOutputDescriptor())
	}
	if dependencies.ResearchDataSnapshotBatchCreator != nil {
		adapter, adapterErr := newFactorResearchSeriesStageAdapter(
			dependencies.ResearchDataSnapshotBatchCreator, dependencies.ResearchDataSnapshotBatchReader, repository,
		)
		if adapterErr != nil {
			return nil, fmt.Errorf("assemble Quant FactorResearchSeries Stage adapter: %w", adapterErr)
		}
		executor, executorErr := newQuantFactorResearchSeriesStageExecutor(adapter)
		if executorErr != nil {
			return nil, fmt.Errorf("assemble Quant FactorResearchSeries Stage executor: %w", executorErr)
		}
		declaration.Stages = append(declaration.Stages, stageport.StageCapability{
			Registration:       stageport.Registration{StageCode: quantstage.FactorResearchSeriesStageCode, Executor: executor},
			ResourcePolicyRefs: []string{QuantDailyBarsProvidersRef}, ServiceIdentity: identity(),
		})
		declaration.OutputRegistries = append(declaration.OutputRegistries, factorResearchSeriesStageOutputDescriptor())
	}
	if err := declaration.Validate(); err != nil {
		return nil, fmt.Errorf("validate Quant Researchflow capabilities: %w", err)
	}
	return &ResearchflowCapabilities{
		declaration: declaration, db: dependencies.DB, repository: repository, now: dependencies.Now,
		tradingFactsPreparer:             dependencies.TradingFactsPreparer,
		orderBookFactsPreparer:           dependencies.OrderBookFactsPreparer,
		limitPoolFactsPreparer:           dependencies.LimitPoolFactsPreparer,
		dailyBarsPreparer:                dependencies.DailyBarsPreparer,
		dailyBarsBacktestCreator:         dependencies.DailyBarsBacktestSnapshotCreator,
		dailyBarsBacktestReader:          dependencies.DailyBarsBacktestSnapshotReader,
		researchDataSnapshotCreator:      dependencies.ResearchDataSnapshotCreator,
		researchDataSnapshotReader:       dependencies.ResearchDataSnapshotReader,
		researchDataSnapshotBatchCreator: dependencies.ResearchDataSnapshotBatchCreator,
		researchDataSnapshotBatchReader:  dependencies.ResearchDataSnapshotBatchReader,
	}, nil
}

// ResearchDataSnapshotPorts 返回 Data-owned 横截面快照的 Quant 端口。
func (c *ResearchflowCapabilities) ResearchDataSnapshotPorts() (quantcontract.ResearchDataSnapshotCreator, quantcontract.ResearchDataSnapshotReader) {
	if c == nil {
		return nil, nil
	}
	return c.researchDataSnapshotCreator, c.researchDataSnapshotReader
}

// ResearchDataSnapshotBatchPorts 返回 Data-owned 多决策日快照的 Quant 端口。
func (c *ResearchflowCapabilities) ResearchDataSnapshotBatchPorts() (quantcontract.ResearchDataSnapshotBatchCreator, quantcontract.ResearchDataSnapshotBatchReader) {
	if c == nil {
		return nil, nil
	}
	return c.researchDataSnapshotBatchCreator, c.researchDataSnapshotBatchReader
}

// dailyBarsPreparationWindow 合并同一证券多个独立 Stage 的当前视图预准备区间。
type dailyBarsPreparationWindow struct {
	symbol string
	start  string
	end    string
	stages []string
	limit  int
}

// PrepareRunInputs 在 Server 调用 Researchflow CreateRun Application 之前准备 Quant 输入。
// 此时 Run.SystemAsOf 尚未冻结：先让 Data 补齐日线并预采集可用的 Risk 事实，随后 Application
// 才采样数据库时间作为研究截止点。预准备只是改善后续读取的命中率，不代表数据自动通过 PIT；
// Worker 执行 Stage 时仍会按最终 SystemAsOf 校验来源业务时间和快照质量。
func (c *ResearchflowCapabilities) PrepareRunInputs(ctx context.Context, parameters json.RawMessage) error {
	if c == nil {
		return errors.New("Quant pre-run preparation is unavailable")
	}
	if ctx == nil {
		return errors.New("Quant pre-run preparation context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var envelope struct {
		Stages map[string]json.RawMessage `json:"stages"`
	}
	if len(parameters) == 0 || json.Unmarshal(parameters, &envelope) != nil {
		return nil
	}
	if err := validateRunTargetSecurity(envelope.Stages); err != nil {
		return err
	}
	// 历史 Run 仍需按目标业务日期补齐可恢复的历史事实。
	// 预准备/入库时间只用于审计，不决定历史事实能否参与目标日期研究。
	// OrderBook 当前只有实时接口，没有历史日期参数，因此历史 Run 必须跳过它。
	var historicalRisk struct {
		TradeDate string `json:"trade_date"`
	}
	if rawRisk := envelope.Stages[QuantRiskStageCode]; len(rawRisk) > 0 {
		_ = json.Unmarshal(rawRisk, &historicalRisk)
		historicalRisk.TradeDate = strings.TrimSpace(historicalRisk.TradeDate)
	}
	// 实时盘口接口没有历史日期参数：只有目标交易日等于当前上海日期时才能预采集。
	// 不能仅凭 Risk 参数存在 trade_date 就认定为历史 Run，因为正常 Risk 请求也必须带日期。
	riskDateIsNotCurrent := false
	if historicalRisk.TradeDate != "" {
		if c.now == nil {
			return errors.New("Quant Risk preparation clock is unavailable")
		}
		shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
		currentTradeDate := c.now().In(shanghai).Format("2006-01-02")
		riskDateIsNotCurrent = historicalRisk.TradeDate != currentTradeDate
	}

	windows := make(map[string]*dailyBarsPreparationWindow)
	addWindow := func(stageCode string, raw json.RawMessage) {
		var input struct {
			Symbol    string `json:"symbol"`
			StartDate string `json:"start_date"`
			EndDate   string `json:"end_date"`
			Limit     int    `json:"limit"`
		}
		if len(raw) == 0 || json.Unmarshal(raw, &input) != nil {
			return
		}
		input.Symbol = strings.TrimSpace(input.Symbol)
		input.StartDate = strings.TrimSpace(input.StartDate)
		input.EndDate = strings.TrimSpace(input.EndDate)
		if input.Symbol == "" || !validPreparationDateRange(input.StartDate, input.EndDate) {
			return
		}
		window := windows[input.Symbol]
		if window == nil {
			window = &dailyBarsPreparationWindow{symbol: input.Symbol, start: input.StartDate, end: input.EndDate}
			windows[input.Symbol] = window
		} else {
			if input.StartDate < window.start {
				window.start = input.StartDate
			}
			if input.EndDate > window.end {
				window.end = input.EndDate
			}
		}
		window.stages = append(window.stages, stageCode)
		if input.Limit > 0 {
			window.limit += input.Limit
		}
	}
	addWindow(QuantSMA20StageCode, envelope.Stages[QuantSMA20StageCode])
	addWindow(QuantFactorStageCode, envelope.Stages[QuantFactorStageCode])
	addWindow(QuantTrendStageCode, envelope.Stages[QuantTrendStageCode])
	// 回测也需要在 Run 创建前预热同一证券的历史日线，减少 Worker 执行时的重复拉取。
	addWindow(QuantDailyBacktestStageCode, envelope.Stages[QuantDailyBacktestStageCode])

	if len(windows) > 0 {
		if c.dailyBarsPreparer == nil {
			slog.Warn("Quant DailyBars pre-run preparation is unavailable; continuing Run creation",
				"stage_codes", []string{QuantSMA20StageCode, QuantFactorStageCode, QuantTrendStageCode, QuantDailyBacktestStageCode})
		} else {
			symbols := make([]string, 0, len(windows))
			for symbol := range windows {
				symbols = append(symbols, symbol)
			}
			sort.Strings(symbols)
			for _, symbol := range symbols {
				window := windows[symbol]
				snapshot, err := c.dailyBarsPreparer.GetDailyBarsV2(ctx, marketdataapp.DailyBarsQuery{
					Symbol: symbol, StartDate: window.start, EndDate: window.end, Limit: window.limit,
					AdjustmentBasis:        marketdataapp.AdjustmentNone,
					SystemObservedAtCutoff: nil,
				})
				if err != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return ctxErr
					}
					slog.Warn("Quant DailyBars pre-run preparation failed; continuing Run creation",
						"symbol", symbol, "start_date", window.start, "end_date", window.end, "limit", window.limit,
						"stage_codes", window.stages, "adjustment_basis", marketdataapp.AdjustmentNone, "error", err)
				} else if len(snapshot.Bars) == 0 {
					slog.Warn("Quant DailyBars pre-run preparation returned no bars",
						"symbol", symbol, "start_date", window.start, "end_date", window.end, "limit", window.limit,
						"stage_codes", window.stages, "quality_status", snapshot.QualityStatus,
						"warnings", snapshot.Warnings)
				} else {
					slog.Info("Quant DailyBars pre-run preparation completed",
						"symbol", symbol, "start_date", window.start, "end_date", window.end, "limit", window.limit,
						"stage_codes", window.stages, "bar_count", len(snapshot.Bars),
						"quality_status", snapshot.QualityStatus, "warnings", snapshot.Warnings,
						"adjustment_basis", marketdataapp.AdjustmentNone)
				}
			}
		}
	}

	// 本方法在 Application 冻结 Run.SystemAsOf 之前执行，因此 Risk 事实预采集发生在研究截止点采样之前。
	// 后续 Stage 仍必须按最终 cutoff 重新核对来源业务时间；预采集失败只记录诊断，不替代 Stage 结果。
	var riskInput struct {
		Symbol    string `json:"symbol"`
		TradeDate string `json:"trade_date"`
	}
	if rawRisk := envelope.Stages[QuantRiskStageCode]; len(rawRisk) > 0 &&
		json.Unmarshal(rawRisk, &riskInput) == nil {
		riskInput.Symbol = strings.TrimSpace(riskInput.Symbol)
		riskInput.TradeDate = strings.TrimSpace(riskInput.TradeDate)
		if riskInput.Symbol != "" && validPreparationDateRange(riskInput.TradeDate, riskInput.TradeDate) {
			prepareRiskFact := func(kind string, prepare func() error) error {
				if prepare == nil {
					return nil
				}
				if err := prepare(); err != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return ctxErr
					}
					slog.Warn("Quant Risk pre-run fact preparation failed; continuing Run creation",
						"stage_code", QuantRiskStageCode, "fact_kind", kind,
						"symbol", riskInput.Symbol, "trade_date", riskInput.TradeDate, "error", err)
					return nil
				}
				slog.Info("Quant Risk pre-run fact preparation completed",
					"stage_code", QuantRiskStageCode, "fact_kind", kind,
					"symbol", riskInput.Symbol, "trade_date", riskInput.TradeDate)
				return nil
			}
			if c.tradingFactsPreparer != nil {
				if err := prepareRiskFact("trading_status", func() error {
					return c.tradingFactsPreparer.PrepareTradingFacts(ctx, riskInput.Symbol, riskInput.TradeDate)
				}); err != nil {
					return err
				}
			}
			if !riskDateIsNotCurrent && c.orderBookFactsPreparer != nil {
				if err := prepareRiskFact("order_book", func() error {
					return c.orderBookFactsPreparer.PrepareOrderBookFacts(ctx, riskInput.Symbol)
				}); err != nil {
					return err
				}
			} else if riskDateIsNotCurrent {
				slog.Info("Quant Run skips current-only OrderBook preparation because trade_date is not the current Shanghai date",
					"stage_code", QuantRiskStageCode, "symbol", riskInput.Symbol, "trade_date", riskInput.TradeDate)
			}
			if c.limitPoolFactsPreparer != nil {
				if err := prepareRiskFact("limit_pool", func() error {
					return c.limitPoolFactsPreparer.PrepareLimitPoolFacts(ctx, riskInput.Symbol, riskInput.TradeDate)
				}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// validateRunTargetSecurity prevents one Run from combining facts for different securities.
// Stage parameters remain the source of the symbol; this check only enforces their shared target.
func validateRunTargetSecurity(stages map[string]json.RawMessage) error {
	stageCodes := []string{QuantSMA20StageCode, QuantFactorStageCode, QuantTrendStageCode, QuantRiskStageCode, QuantDailyBacktestStageCode}
	target, targetStage := "", ""
	for _, stageCode := range stageCodes {
		raw := stages[stageCode]
		if len(raw) == 0 {
			continue
		}
		var input struct {
			Symbol string `json:"symbol"`
		}
		if json.Unmarshal(raw, &input) != nil {
			continue // The owning Stage reports malformed parameters during execution.
		}
		symbol := strings.TrimSpace(input.Symbol)
		if symbol == "" {
			continue
		}
		if target == "" {
			target, targetStage = symbol, stageCode
			continue
		}
		if symbol != target {
			return fmt.Errorf("%w: %s=%s, %s=%s", ErrMixedRunTargetSecurity, targetStage, target, stageCode, symbol)
		}
	}
	return nil
}

func validPreparationDateRange(start, end string) bool {
	startDate, startErr := time.Parse("2006-01-02", start)
	endDate, endErr := time.Parse("2006-01-02", end)
	return startErr == nil && endErr == nil && !startDate.After(endDate)
}

// ResearchflowStageResultTypes exposes the Quant-owned StageCode -> Envelope ResultType
// binding consumed by the Researchflow consumers. The mapping is derived from
// Quant's Stage constants and is returned as a defensive copy.
func (c *ResearchflowCapabilities) ResearchflowStageResultTypes() map[string]string {
	if c == nil {
		return map[string]string{}
	}
	return map[string]string{
		quantstage.SMA20StageCode:                "indicator",
		quantstage.FactorStageCode:               "factor",
		quantstage.TrendStageCode:                "trend",
		quantstage.RiskStageCode:   "risk",
	}
}

// ResearchflowExtendedStageResultTypes 返回 Quant 已接入 Researchflow 的完整 StageCode → ResultType 映射。
// 完整报告投影器使用更窄的 ResearchflowStageResultTypes，避免把独立研究结果误当成报告输入。
func (c *ResearchflowCapabilities) ResearchflowExtendedStageResultTypes() map[string]string {
	if c == nil {
		return map[string]string{}
	}
	values := c.ResearchflowStageResultTypes()
	values[quantstage.FactorResearchStageCode] = "factor_research"
	values[quantstage.FactorResearchSeriesStageCode] = "factor_research_series"
	return values
}

// Declaration returns a defensive copy of the module-owned capability contract.
func (c *ResearchflowCapabilities) Declaration() stageport.ModuleCapabilities {
	if c == nil {
		return stageport.ModuleCapabilities{}
	}
	declaration := c.declaration
	declaration.Stages = append([]stageport.StageCapability(nil), c.declaration.Stages...)
	for i := range declaration.Stages {
		declaration.Stages[i].ResourcePolicyRefs = append([]string(nil), c.declaration.Stages[i].ResourcePolicyRefs...)
		if identity := c.declaration.Stages[i].ServiceIdentity; identity != nil {
			copyIdentity := *identity
			copyIdentity.RequiredScopes = append([]string(nil), identity.RequiredScopes...)
			declaration.Stages[i].ServiceIdentity = &copyIdentity
		}
	}
	declaration.OutputRegistries = append([]stageport.OutputRegistryDescriptor(nil), c.declaration.OutputRegistries...)
	for i := range declaration.OutputRegistries {
		declaration.OutputRegistries[i].Entries = append([]stageport.OutputEntry(nil), c.declaration.OutputRegistries[i].Entries...)
	}
	declaration.ResourceInventories = append([]stageport.ResourceInventory(nil), c.declaration.ResourceInventories...)
	for i := range declaration.ResourceInventories {
		declaration.ResourceInventories[i].Values = append([]string(nil), c.declaration.ResourceInventories[i].Values...)
	}
	return declaration
}

// StrategyDefinitions 返回 Quant 自己创建的策略定义应用端口，供 Server Owner API 调用。
// 未完成策略评估能力装配时返回 nil，避免 Server 暴露无法实际用于 Run 的策略配置入口。
func (c *ResearchflowCapabilities) StrategyDefinitions() quantcontract.StrategyDefinitions {
	if c == nil || !c.strategyEvaluationConfigured {
		return nil
	}
	return c.strategyDefinitions
}

// CreateDailyBarsBacktestSnapshot 为后续回测用例提供完整未复权日线快照。
// 这里仅转发 Data 已实现的创建能力，不绕过 Data 的 PIT、精度和授权门禁。
func (c *ResearchflowCapabilities) CreateDailyBarsBacktestSnapshot(ctx context.Context, request quantcontract.SnapshotCreateRequest) (quantcontract.SnapshotReferences, error) {
	if c == nil || c.dailyBarsBacktestCreator == nil {
		return quantcontract.SnapshotReferences{}, errors.New("Quant daily-bars backtest Snapshot creator is unavailable")
	}
	return c.dailyBarsBacktestCreator.CreateDailyBarsBacktestSnapshot(ctx, request)
}

// ReadAuthorizedDailyBarsBacktestSnapshot 通过 Data 授权读取完整 OHLCV 输入。
func (c *ResearchflowCapabilities) ReadAuthorizedDailyBarsBacktestSnapshot(ctx context.Context, snapshotRef, authorizationRef, purpose string) (quantcontract.DailyBarsBacktestSnapshot, error) {
	if c == nil || c.dailyBarsBacktestReader == nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, errors.New("Quant daily-bars backtest Snapshot reader is unavailable")
	}
	return c.dailyBarsBacktestReader.ReadAuthorizedDailyBarsBacktestSnapshot(ctx, snapshotRef, authorizationRef, purpose)
}
