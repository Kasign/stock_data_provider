package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
)

type quantCapabilityDailyBarsPorts struct {
	quantcontract.DailyBarsCloseSeriesSnapshotCreator
	quantcontract.CloseSeriesSnapshotReader
}

type quantCapabilityRiskPorts struct {
	quantcontract.TradingFactsSnapshotCreator
	quantcontract.TradingFactsReader
	quantcontract.TradingFactsPreparer
	quantcontract.OrderBookSnapshotCreator
	quantcontract.OrderBookFactsReader
	quantcontract.LimitPoolSnapshotCreator
	quantcontract.LimitPoolFactsReader
}

type quantCapabilityRepository struct{}

func (quantCapabilityRepository) Save(context.Context, quantresult.Record) error { return nil }

func (quantCapabilityRepository) GetRecord(context.Context, string) (quantresult.Record, error) {
	return quantresult.Record{}, nil
}

type quantCapabilityDecisionIDs struct {
	quantcontract.RiskDecisionIDGenerator
}

func TestNewResearchflowCapabilitiesReturnsNoCapabilitiesWithoutSupportedProvider(t *testing.T) {
	capabilities, err := NewResearchflowCapabilities(ResearchflowDependencies{})
	if err != nil {
		t.Fatal(err)
	}
	if capabilities != nil {
		t.Fatal("Quant capabilities must remain absent when no supported DailyBars provider is configured")
	}
}

func TestNewResearchflowCapabilitiesDeclaresAllStagesAndServiceIdentity(t *testing.T) {
	dailyBars := quantCapabilityDailyBarsPorts{}
	riskPorts := quantCapabilityRiskPorts{}
	capabilities, err := NewResearchflowCapabilities(ResearchflowDependencies{
		DailyBarsSnapshotCreator:    dailyBars,
		CloseSeriesSnapshotReader:   dailyBars,
		TradingFactsSnapshotCreator: riskPorts,
		TradingFactsReader:          riskPorts,
		TradingFactsPreparer:        riskPorts,
		OrderBookSnapshotCreator:    riskPorts,
		OrderBookFactsReader:        riskPorts,
		LimitPoolSnapshotCreator:    riskPorts,
		LimitPoolFactsReader:        riskPorts,
		RiskDecisionIDs:             quantCapabilityDecisionIDs{},
		resultRepository:            quantCapabilityRepository{},
		Now:                         func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) },
		DailyBarsProviderCodes:      []string{"eastmoney", "pytdx"},
	})
	if err != nil {
		t.Fatal(err)
	}
	declaration := capabilities.Declaration()
	if declaration.ModuleCode != "quant" || len(declaration.Stages) != 4 {
		t.Fatalf("Quant capability declaration = %+v", declaration)
	}
	wantStages := []string{QuantSMA20StageCode, QuantFactorStageCode, QuantTrendStageCode, QuantRiskStageCode}
	for index, capability := range declaration.Stages {
		if capability.Registration.StageCode != wantStages[index] || capability.Registration.Executor == nil {
			t.Fatalf("Stage capability[%d] = %+v, want %q with Executor", index, capability, wantStages[index])
		}
		if len(capability.ResourcePolicyRefs) != 1 || capability.ResourcePolicyRefs[0] != QuantDailyBarsProvidersRef {
			t.Fatalf("Stage %q ResourcePolicy refs = %v", wantStages[index], capability.ResourcePolicyRefs)
		}
		if capability.ServiceIdentity == nil ||
			capability.ServiceIdentity.PrincipalRef != QuantServicePrincipalRef ||
			len(capability.ServiceIdentity.RequiredScopes) != 1 ||
			capability.ServiceIdentity.RequiredScopes[0] != QuantDataReadScope {
			t.Fatalf("Stage %q service identity requirement = %+v", wantStages[index], capability.ServiceIdentity)
		}
	}
	if len(declaration.OutputRegistries) != 4 || len(declaration.ResourceInventories) != 1 ||
		declaration.ResourceInventories[0].PolicyRef != QuantDailyBarsProvidersRef ||
		len(declaration.ResourceInventories[0].Values) != 2 ||
		declaration.ResourceInventories[0].Values[0] != "eastmoney" ||
		declaration.ResourceInventories[0].Values[1] != "pytdx" {
		t.Fatalf("Quant output/resource declarations are incomplete: %+v", declaration)
	}

	declaration.Stages[0].ServiceIdentity.RequiredScopes[0] = "mutated"
	declaration.OutputRegistries[0].Entries[0].StageCode = "mutated"
	declaration.ResourceInventories[0].Values[0] = "mutated"
	fresh := capabilities.Declaration()
	if fresh.Stages[0].ServiceIdentity.RequiredScopes[0] != QuantDataReadScope ||
		fresh.OutputRegistries[0].Entries[0].StageCode == "mutated" ||
		fresh.ResourceInventories[0].Values[0] != "eastmoney" {
		t.Fatalf("mutating a returned declaration changed Quant capability state: %+v", fresh)
	}
}

func TestNewResearchflowCapabilitiesRejectsInvalidProviderAndMissingPorts(t *testing.T) {
	if _, err := NewResearchflowCapabilities(ResearchflowDependencies{
		DailyBarsProviderCodes: []string{"eastmoney", "eastmoney"},
	}); err == nil {
		t.Fatal("duplicate supported Quant provider code was accepted")
	}
	if _, err := NewResearchflowCapabilities(ResearchflowDependencies{
		DailyBarsProviderCodes: []string{"eastmoney"},
	}); err == nil {
		t.Fatal("missing Stage ports and repository were accepted")
	}
}

// TestNewResearchflowCapabilitiesFollowsTheDataInventory 约束 Quant 不再固定来源：
// Data inventory 只声明非默认 Provider 时，Quant 仍然必须声明能力并原样暴露该清单。
func TestNewResearchflowCapabilitiesFollowsTheDataInventory(t *testing.T) {
	dailyBars := quantCapabilityDailyBarsPorts{}
	riskPorts := quantCapabilityRiskPorts{}
	capabilities, err := NewResearchflowCapabilities(ResearchflowDependencies{
		DailyBarsSnapshotCreator:    dailyBars,
		CloseSeriesSnapshotReader:   dailyBars,
		TradingFactsSnapshotCreator: riskPorts,
		TradingFactsReader:          riskPorts,
		TradingFactsPreparer:        riskPorts,
		OrderBookSnapshotCreator:    riskPorts,
		OrderBookFactsReader:        riskPorts,
		LimitPoolSnapshotCreator:    riskPorts,
		LimitPoolFactsReader:        riskPorts,
		RiskDecisionIDs:             quantCapabilityDecisionIDs{},
		resultRepository:            quantCapabilityRepository{},
		Now:                         func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) },
		DailyBarsProviderCodes:      []string{"pytdx"},
	})
	if err != nil {
		t.Fatalf("NewResearchflowCapabilities() error = %v, want a non-default inventory declared", err)
	}
	if capabilities == nil {
		t.Fatal("Quant declared no Researchflow capabilities for a supported non-default provider")
	}
	declaration := capabilities.Declaration()
	if len(declaration.ResourceInventories) != 1 ||
		len(declaration.ResourceInventories[0].Values) != 1 ||
		declaration.ResourceInventories[0].Values[0] != "pytdx" {
		t.Fatalf("Quant provider inventory = %+v, want the Data inventory verbatim", declaration.ResourceInventories)
	}
}

type quantCapabilityTradingFactsPreparer struct {
	calls     int
	symbol    string
	tradeDate string
	err       error
}

func (p *quantCapabilityTradingFactsPreparer) PrepareTradingFacts(_ context.Context, symbol, tradeDate string) error {
	p.calls++
	p.symbol = symbol
	p.tradeDate = tradeDate
	return p.err
}

func TestPrepareRunInputsDoesNotBlockRunWhenRiskPreparationFails(t *testing.T) {
	preparer := &quantCapabilityTradingFactsPreparer{err: errors.New("source temporarily unavailable")}
	capabilities := &ResearchflowCapabilities{tradingFactsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("Risk pre-run preparation failure must not block independent Stages: %v", err)
	}
	if preparer.calls != 1 {
		t.Fatalf("Risk preparation calls = %d, want 1", preparer.calls)
	}
}

func TestPrepareRunInputsPreparesQuantRiskFactsBeforeCreateRun(t *testing.T) {
	preparer := &quantCapabilityTradingFactsPreparer{}
	capabilities := &ResearchflowCapabilities{tradingFactsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("PrepareRunInputs: %v", err)
	}
	if preparer.calls != 1 || preparer.symbol != "600519.SH" || preparer.tradeDate != "2026-12-04" {
		t.Fatalf("Risk facts were not prepared from the Quant-owned Stage parameters: %+v", preparer)
	}
	if err := capabilities.PrepareRunInputs(context.Background(), json.RawMessage(`{"stages":{"quant.sma20":{}}}`)); err != nil {
		t.Fatalf("non-Risk template parameters should not require trading facts: %v", err)
	}
	if preparer.calls != 1 {
		t.Fatalf("non-Risk template unexpectedly prepared trading facts: calls=%d", preparer.calls)
	}
}
