package bootstrap

import (
	"errors"
	"fmt"
	"sort"
	"time"

	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

const (
	QuantDailyBarsProvidersRef = stageport.QuantDailyBarsProvidersRef
	QuantServicePrincipalRef   = "quant"
	QuantDataReadScope         = "data:read"
	QuantRiskDecisionPurpose   = "risk_decision"
)

// ResearchflowDependencies are the stable cross-module ports and shared resources
// needed to assemble Quant's Researchflow-facing capabilities. Data adapters remain
// Root-owned bridges; Quant owns all four Stage adapters and their Executors.
type ResearchflowDependencies struct {
	DailyBarsSnapshotCreator   quantstagecontract.DailyBarsCloseSeriesSnapshotCreator
	CloseSeriesSnapshotReader  quantcontract.CloseSeriesSnapshotReader
	TradingFactsSnapshotCreator quantstagecontract.TradingFactsSnapshotCreator
	TradingFactsReader          quantcontract.TradingFactsReader
	OrderBookSnapshotCreator    quantstagecontract.OrderBookSnapshotCreator
	OrderBookFactsReader        quantcontract.OrderBookFactsReader
	LimitPoolSnapshotCreator    quantstagecontract.LimitPoolSnapshotCreator
	LimitPoolFactsReader        quantcontract.LimitPoolFactsReader
	RiskDecisionIDs             quantcontract.RiskDecisionIDGenerator
	Repository                  ResultRepository
	Now                         func() time.Time
	DailyBarsProviderCodes      []string
}

// ResearchflowCapabilities is the complete Quant-owned Stage capability declaration.
type ResearchflowCapabilities struct {
	declaration stageport.ModuleCapabilities
}

// NewResearchflowCapabilities assembles SMA20, Factor, Trend and Risk when the
// supported Quant DailyBars provider is present. With no supported provider,
// Quant declares no Researchflow capabilities and no partial Risk-only setup.
func NewResearchflowCapabilities(dependencies ResearchflowDependencies) (*ResearchflowCapabilities, error) {
	providerCodes := make([]string, 0, len(dependencies.DailyBarsProviderCodes))
	for _, code := range dependencies.DailyBarsProviderCodes {
		if code == QuantProviderCode {
			providerCodes = append(providerCodes, code)
		}
	}
	if len(providerCodes) == 0 {
		return nil, nil
	}
	if len(providerCodes) != 1 {
		return nil, fmt.Errorf("Quant DailyBars provider inventory contains duplicate supported Provider Code %q", QuantProviderCode)
	}
	if dependencies.DailyBarsSnapshotCreator == nil || dependencies.CloseSeriesSnapshotReader == nil ||
		dependencies.TradingFactsSnapshotCreator == nil || dependencies.TradingFactsReader == nil ||
		dependencies.OrderBookSnapshotCreator == nil || dependencies.OrderBookFactsReader == nil ||
		dependencies.LimitPoolSnapshotCreator == nil || dependencies.LimitPoolFactsReader == nil ||
		dependencies.RiskDecisionIDs == nil || dependencies.Repository == nil || dependencies.Now == nil {
		return nil, errors.New("Quant Researchflow Bootstrap dependencies are incomplete")
	}
	sort.Strings(providerCodes)

	smaAdapter, err := newSMA20StageAdapter(
		dependencies.DailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		dependencies.Repository, dependencies.Now,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant SMA20 Stage adapter: %w", err)
	}
	factorAdapter, err := newFactorStageAdapter(
		dependencies.DailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		dependencies.Repository, dependencies.Now,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Factor Stage adapter: %w", err)
	}
	trendAdapter, err := newTrendStageAdapter(
		dependencies.DailyBarsSnapshotCreator, dependencies.CloseSeriesSnapshotReader,
		dependencies.Repository, dependencies.Now,
	)
	if err != nil {
		return nil, fmt.Errorf("assemble Quant Trend Stage adapter: %w", err)
	}
	riskAdapter, err := newRiskStageAdapter(
		dependencies.TradingFactsSnapshotCreator, dependencies.TradingFactsReader,
		dependencies.OrderBookSnapshotCreator, dependencies.OrderBookFactsReader,
		dependencies.LimitPoolSnapshotCreator, dependencies.LimitPoolFactsReader,
		dependencies.RiskDecisionIDs, dependencies.Repository, dependencies.Now,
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
	return &ResearchflowCapabilities{declaration: declaration}, nil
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
