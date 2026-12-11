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

// ResearchflowDependencies are the stable cross-module ports and shared resources
// needed to assemble Quant's Researchflow-facing capabilities. Data adapters remain
// Root-owned bridges; Quant owns all four Stage adapters and their Executors.
type ResearchflowDependencies struct {
	DB                          *sql.DB
	resultRepository            resultRepository
	DailyBarsSnapshotCreator    quantcontract.DailyBarsCloseSeriesSnapshotCreator
	CloseSeriesSnapshotReader   quantcontract.CloseSeriesSnapshotReader
	TradingFactsSnapshotCreator quantcontract.TradingFactsSnapshotCreator
	TradingFactsReader          quantcontract.TradingFactsReader
	TradingFactsPreparer        quantcontract.TradingFactsPreparer
	DailyBarsPreparer           marketdataapp.DailyBarsV2Reader
	OrderBookSnapshotCreator    quantcontract.OrderBookSnapshotCreator
	OrderBookFactsReader        quantcontract.OrderBookFactsReader
	LimitPoolSnapshotCreator    quantcontract.LimitPoolSnapshotCreator
	LimitPoolFactsReader        quantcontract.LimitPoolFactsReader
	RiskDecisionIDs             quantcontract.RiskDecisionIDGenerator
	Now                         func() time.Time
	DailyBarsProviderCodes      []string
}

// ResearchflowCapabilities is the complete Quant-owned Stage capability declaration.
type ResearchflowCapabilities struct {
	declaration              stageport.ModuleCapabilities
	db                       *sql.DB
	repository               resultRepository
	tradingFactsPreparer     quantcontract.TradingFactsPreparer
	dailyBarsPreparer        marketdataapp.DailyBarsV2Reader
	dailyBarsSnapshotCreator quantcontract.DailyBarsCloseSeriesSnapshotCreator
}

// RunSnapshotStage is the Quant-owned projection of one resolved Researchflow Stage.
type RunSnapshotStage struct {
	StageCode  string
	Parameters json.RawMessage
}

// RunSnapshotPreparation contains the fixed PIT identity and all executable Stage inputs.
type RunSnapshotPreparation struct {
	RunRef               string
	SystemAsOf           time.Time
	AllowedProviderCodes []string
	Stages               []RunSnapshotStage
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
		repository, dependencies.Now,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant SMA20 Stage adapter: %w", err)
	}
	factorAdapter, err := newFactorStageAdapter(
		dailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		repository, dependencies.Now,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Factor Stage adapter: %w", err)
	}
	trendAdapter, err := newTrendStageAdapter(
		dailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		repository, dependencies.Now,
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
	if err := declaration.Validate(); err != nil {
		return nil, fmt.Errorf("validate Quant Researchflow capabilities: %w", err)
	}
	return &ResearchflowCapabilities{
		declaration: declaration, db: dependencies.DB, repository: repository,
		tradingFactsPreparer:     dependencies.TradingFactsPreparer,
		dailyBarsPreparer:        dependencies.DailyBarsPreparer,
		dailyBarsSnapshotCreator: dailyBarsSnapshotCreator,
	}, nil
}

// dailyBarsPreparationWindow 合并同一证券多个独立 Stage 的当前视图预准备区间。
type dailyBarsPreparationWindow struct {
	symbol string
	start  string
	end    string
	stages []string
	limit  int
}

// PrepareRunInputs 在 CreateRun 采样 SystemAsOf 前，先通过 Data 当前视图读取准备
// Quant 日线。Data 自己负责缓存命中、数据库缺口识别和 Provider fallback；
// Worker 后续仍使用固定 SystemAsOf 执行 PIT 读取，不会把当前视图当作 PIT 结果。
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

	if len(windows) > 0 {
		if c.dailyBarsPreparer == nil {
			slog.Warn("Quant DailyBars pre-run preparation is unavailable; continuing Run creation",
				"stage_codes", []string{QuantSMA20StageCode, QuantFactorStageCode, QuantTrendStageCode})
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
						"symbol", symbol, "start_date", window.start, "end_date", window.end,
						"stage_codes", window.stages, "adjustment_basis", marketdataapp.AdjustmentNone, "error", err)
				} else if len(snapshot.Bars) == 0 {
					slog.Warn("Quant DailyBars pre-run preparation returned no bars",
						"symbol", symbol, "start_date", window.start, "end_date", window.end,
						"stage_codes", window.stages, "quality_status", snapshot.QualityStatus,
						"warnings", snapshot.Warnings)
				} else {
					slog.Info("Quant DailyBars pre-run preparation completed",
						"symbol", symbol, "start_date", window.start, "end_date", window.end,
						"stage_codes", window.stages, "bar_count", len(snapshot.Bars),
						"quality_status", snapshot.QualityStatus, "warnings", snapshot.Warnings,
						"adjustment_basis", marketdataapp.AdjustmentNone)
				}
			}
		}
	}

	// Risk 交易事实独立准备；失败只影响 Risk 自身后续 PIT Stage，不阻断其他 Stage。
	if c.tradingFactsPreparer != nil {
		var riskInput struct {
			Symbol    string `json:"symbol"`
			TradeDate string `json:"trade_date"`
		}
		if rawRisk := envelope.Stages[QuantRiskStageCode]; len(rawRisk) > 0 &&
			json.Unmarshal(rawRisk, &riskInput) == nil &&
			strings.TrimSpace(riskInput.Symbol) != "" && strings.TrimSpace(riskInput.TradeDate) != "" {
			if err := c.tradingFactsPreparer.PrepareTradingFacts(ctx, riskInput.Symbol, riskInput.TradeDate); err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				slog.Warn("Quant Risk pre-run trading-facts preparation failed; continuing Run creation",
					"stage_code", QuantRiskStageCode, "symbol", riskInput.Symbol,
					"trade_date", riskInput.TradeDate, "error", err)
			}
		}
	}
	return nil
}

// PrepareRunSnapshots creates one maximum-window PIT Close Series snapshot per
// symbol before the Run is persisted. The same Run-scoped Creator is used later
// by Stage adapters, so narrower Stage requests reuse the pre-created references.
func (c *ResearchflowCapabilities) PrepareRunSnapshots(
	ctx context.Context,
	request RunSnapshotPreparation,
) error {
	if c == nil || c.dailyBarsSnapshotCreator == nil {
		return errors.New("Quant Run PIT snapshot preparation is unavailable")
	}
	if ctx == nil {
		return errors.New("Quant Run PIT snapshot preparation context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(request.RunRef) == "" || request.RunRef != strings.TrimSpace(request.RunRef) ||
		request.SystemAsOf.IsZero() || request.SystemAsOf.Location() != time.UTC {
		return errors.New("Quant Run PIT snapshot preparation identity is invalid")
	}

	windows := make(map[string]*dailyBarsPreparationWindow)
	addWindow := func(stageCode string, raw json.RawMessage) {
		switch stageCode {
		case QuantSMA20StageCode, QuantFactorStageCode, QuantTrendStageCode:
		default:
			return
		}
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
		if input.Symbol == "" || !validPreparationDateRange(input.StartDate, input.EndDate) || input.Limit <= 0 {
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
		window.limit += input.Limit
	}
	for _, stage := range request.Stages {
		addWindow(stage.StageCode, stage.Parameters)
	}
	if len(windows) == 0 {
		return nil
	}
	if len(request.AllowedProviderCodes) == 0 {
		return errors.New("Quant Run PIT snapshot preparation requires the Run's DailyBars Provider inventory")
	}
	for index, code := range request.AllowedProviderCodes {
		if strings.TrimSpace(code) == "" || code != strings.TrimSpace(code) ||
			(index > 0 && request.AllowedProviderCodes[index-1] >= code) {
			return errors.New("Quant Run PIT snapshot preparation Provider inventory is not canonical")
		}
	}

	ctx = withQuantRunRef(ctx, request.RunRef)
	symbols := make([]string, 0, len(windows))
	for symbol := range windows {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)
	for _, symbol := range symbols {
		window := windows[symbol]
		refs, err := c.dailyBarsSnapshotCreator.CreateDailyBarsCloseSeriesSnapshot(ctx, quantcontract.SnapshotCreateRequest{
			Symbol: symbol, StartDate: window.start, EndDate: window.end,
			Limit: window.limit, SystemAsOf: request.SystemAsOf.UTC(),
			AllowedProviderCodes: append([]string(nil), request.AllowedProviderCodes...),
		})
		if err != nil {
			if contextErr := ctx.Err(); contextErr != nil {
				return contextErr
			}
			slog.Warn("Quant Run PIT snapshot pre-creation failed; Stage will use its normal Creator",
				"run_ref", request.RunRef, "symbol", symbol, "start_date", window.start,
				"end_date", window.end, "limit", window.limit, "stage_codes", window.stages, "error", err)
			continue
		}
		if refs.SnapshotRef == "" || refs.AuthorizationRef == "" {
			slog.Warn("Quant Run PIT snapshot pre-creation returned incomplete references; Stage will use its normal Creator",
				"run_ref", request.RunRef, "symbol", symbol, "start_date", window.start,
				"end_date", window.end, "stage_codes", window.stages)
			continue
		}
		slog.Info("Quant Run PIT snapshot pre-created",
			"run_ref", request.RunRef, "symbol", symbol, "start_date", window.start,
			"end_date", window.end, "limit", window.limit, "stage_codes", window.stages)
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
		quantstage.SMA20StageCode:  "indicator",
		quantstage.FactorStageCode: "factor",
		quantstage.TrendStageCode:  "trend",
		quantstage.RiskStageCode:   "risk",
	}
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
