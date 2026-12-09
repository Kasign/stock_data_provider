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
	declaration          stageport.ModuleCapabilities
	db                   *sql.DB
	repository           resultRepository
	tradingFactsPreparer quantcontract.TradingFactsPreparer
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
	smaAdapter, err := newSMA20StageAdapter(
		dependencies.DailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		repository, dependencies.Now,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant SMA20 Stage adapter: %w", err)
	}
	factorAdapter, err := newFactorStageAdapter(
		dependencies.DailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		repository, dependencies.Now,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Factor Stage adapter: %w", err)
	}
	trendAdapter, err := newTrendStageAdapter(
		dependencies.DailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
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
		tradingFactsPreparer: dependencies.TradingFactsPreparer,
	}, nil
}

// PrepareRunInputs extracts the Quant-owned Risk input and prepares its Data PIT
// revision before the Researchflow CreateRun service samples SystemAsOf.
// Invalid or incomplete parameter envelopes are left to the template Schema validator.
func (c *ResearchflowCapabilities) PrepareRunInputs(ctx context.Context, parameters json.RawMessage) error {
	if c == nil || c.tradingFactsPreparer == nil {
		return errors.New("Quant trading-facts pre-run preparation is unavailable")
	}
	if ctx == nil {
		return errors.New("Quant trading-facts pre-run preparation context is required")
	}
	var envelope struct {
		Stages map[string]json.RawMessage `json:"stages"`
	}
	if len(parameters) == 0 || json.Unmarshal(parameters, &envelope) != nil {
		return nil
	}
	rawRisk, ok := envelope.Stages[QuantRiskStageCode]
	if !ok {
		return nil
	}
	var input struct {
		Symbol    string `json:"symbol"`
		TradeDate string `json:"trade_date"`
	}
	if json.Unmarshal(rawRisk, &input) != nil ||
		strings.TrimSpace(input.Symbol) == "" || strings.TrimSpace(input.TradeDate) == "" {
		return nil
	}
	if err := c.tradingFactsPreparer.PrepareTradingFacts(ctx, input.Symbol, input.TradeDate); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		// Risk 的预准备失败不能阻止独立 Stage 创建 Run。Risk Stage 随后会
		// 使用固定的 SystemAsOf 自行读取 PIT，并把失败状态/ReasonCode 持久化。
		slog.Warn("Quant Risk pre-run trading-facts preparation failed; continuing Run creation",
			"stage_code", QuantRiskStageCode,
			"symbol", input.Symbol,
			"trade_date", input.TradeDate,
			"error", err,
		)
	}
	return nil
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
