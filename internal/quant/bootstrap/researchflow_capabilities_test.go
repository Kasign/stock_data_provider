package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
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

type quantCapabilityDailyBarsPreparer struct {
	queries        []marketdataapp.DailyBarsQuery
	err            error
	errorsBySymbol map[string]error
}

func (p *quantCapabilityDailyBarsPreparer) GetDailyBarsV2(_ context.Context, query marketdataapp.DailyBarsQuery) (marketdataapp.DailyBarsV2Snapshot, error) {
	p.queries = append(p.queries, query)
	if err := p.errorsBySymbol[query.Symbol]; err != nil {
		return marketdataapp.DailyBarsV2Snapshot{}, err
	}
	return marketdataapp.DailyBarsV2Snapshot{}, p.err
}

func TestPrepareRunInputsMergesDailyBarsWindowsBySymbol(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-08","limit":20},
		"quant.factor":{"factor_code":"momentum_5d","symbol":"600519.SH","start_date":"2026-10-15","end_date":"2026-12-08","limit":40},
		"quant.trend":{"symbol":"000158.SZ","start_date":"2026-08-11","end_date":"2026-12-08","limit":61}
	}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("PrepareRunInputs() error = %v", err)
	}
	if len(preparer.queries) != 2 {
		t.Fatalf("daily-bars preparation calls = %d, want 2 (one per symbol)", len(preparer.queries))
	}
	got := map[string]marketdataapp.DailyBarsQuery{}
	for _, query := range preparer.queries {
		got[query.Symbol] = query
	}
	first, ok := got["600519.SH"]
	if !ok || first.StartDate != "2026-10-10" || first.EndDate != "2026-12-08" || first.Limit != 60 {
		t.Fatalf("merged 600519.SH query = %+v", first)
	}
	second, ok := got["000158.SZ"]
	if !ok || second.StartDate != "2026-08-11" || second.EndDate != "2026-12-08" || second.Limit != 61 {
		t.Fatalf("000158.SZ query = %+v", second)
	}
	for _, query := range preparer.queries {
		if query.AdjustmentBasis != marketdataapp.AdjustmentNone || query.SystemObservedAtCutoff != nil {
			t.Fatalf("preparation must use unadjusted current view, got %+v", query)
		}
	}
}

func TestPrepareRunInputsDailyBarsFailureDoesNotBlockRun(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{err: errors.New("provider unavailable")}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{"quant.sma20":{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-08","limit":20}}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("ordinary Data preparation failure must not block Run creation: %v", err)
	}
	if len(preparer.queries) != 1 {
		t.Fatalf("daily-bars preparation calls = %d, want 1", len(preparer.queries))
	}
}

func TestPrepareRunInputsContinuesOtherSymbolsAfterOnePreparationFailure(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{
		errorsBySymbol: map[string]error{"600519.SH": errors.New("provider unavailable")},
	}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-08","limit":20},
		"quant.trend":{"symbol":"000158.SZ","start_date":"2026-08-11","end_date":"2026-12-08","limit":61}
	}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("one symbol preparation failure must not block other symbols or Run creation: %v", err)
	}
	if len(preparer.queries) != 2 {
		t.Fatalf("daily-bars preparation calls = %d, want both symbols attempted", len(preparer.queries))
	}
	if preparer.queries[0].Symbol != "000158.SZ" || preparer.queries[1].Symbol != "600519.SH" {
		t.Fatalf("daily-bars preparation order/results = %+v", preparer.queries)
	}
}

func TestPrepareRunInputsTreatsProviderDeadlineAsStageLocalFailure(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{err: context.DeadlineExceeded}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{"quant.sma20":{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-08","limit":20}}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("provider-local deadline must not block Run creation: %v", err)
	}
	if len(preparer.queries) != 1 {
		t.Fatalf("daily-bars preparation calls = %d, want 1", len(preparer.queries))
	}
}

func TestPrepareRunInputsPropagatesRunContextCancellation(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{"quant.sma20":{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-08","limit":20}}}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := capabilities.PrepareRunInputs(ctx, parameters); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run context error = %v, want context canceled", err)
	}
	if len(preparer.queries) != 0 {
		t.Fatalf("cancelled Run context unexpectedly prepared data: %+v", preparer.queries)
	}
}

func TestPrepareRunInputsSkipsInvalidOrAbsentDailyBarsParameters(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{"quant.sma20":{"symbol":"600519.SH","start_date":"bad","end_date":"2026-12-08","limit":20}}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("invalid stage parameters are validated by the Stage executor, not Run preparation: %v", err)
	}
	if len(preparer.queries) != 0 {
		t.Fatalf("invalid date range triggered preparation: %+v", preparer.queries)
	}
	if err := capabilities.PrepareRunInputs(context.Background(), json.RawMessage(`{"stages":{}}`)); err != nil {
		t.Fatal(err)
	}
	if len(preparer.queries) != 0 {
		t.Fatalf("empty Stage set triggered preparation: %+v", preparer.queries)
	}
}

type quantCapabilityDailyBarsSnapshotCreator struct {
	requests []quantcontract.SnapshotCreateRequest
	err      error
}

func (c *quantCapabilityDailyBarsSnapshotCreator) CreateDailyBarsCloseSeriesSnapshot(
	_ context.Context,
	request quantcontract.SnapshotCreateRequest,
) (quantcontract.SnapshotReferences, error) {
	c.requests = append(c.requests, request)
	if c.err != nil {
		return quantcontract.SnapshotReferences{}, c.err
	}
	return quantcontract.SnapshotReferences{SnapshotRef: "snapshot_ref", AuthorizationRef: "authorization_ref"}, nil
}

func TestPrepareRunSnapshotsCreatesOneMaximumWindowAndStageRequestsReuseIt(t *testing.T) {
	now := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	base := &quantCapabilityDailyBarsSnapshotCreator{}
	creator := newRunScopedDailyBarsSnapshotCreator(base, func() time.Time { return now })
	capabilities := &ResearchflowCapabilities{dailyBarsSnapshotCreator: creator}
	request := RunSnapshotPreparation{
		RunRef: "run_1", SystemAsOf: now,
		AllowedProviderCodes: []string{"baostock", "tushare"},
		Stages: []RunSnapshotStage{
			{StageCode: QuantSMA20StageCode, Parameters: json.RawMessage(`{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-08","limit":20}`)},
			{StageCode: QuantFactorStageCode, Parameters: json.RawMessage(`{"symbol":"600519.SH","start_date":"2026-10-15","end_date":"2026-12-08","limit":40,"factor_code":"momentum_5d"}`)},
			{StageCode: QuantTrendStageCode, Parameters: json.RawMessage(`{"symbol":"600519.SH","start_date":"2026-08-11","end_date":"2026-12-08","limit":61}`)},
			{StageCode: QuantRiskStageCode, Parameters: json.RawMessage(`{"symbol":"600519.SH","trade_date":"2026-12-08"}`)},
		},
	}
	if err := capabilities.PrepareRunSnapshots(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if len(base.requests) != 1 {
		t.Fatalf("pre-created PIT snapshots = %d, want one per symbol", len(base.requests))
	}
	got := base.requests[0]
	if got.Symbol != "600519.SH" || got.StartDate != "2026-08-11" || got.EndDate != "2026-12-08" ||
		got.Limit != 121 || !got.SystemAsOf.Equal(now) ||
		len(got.AllowedProviderCodes) != 2 || got.AllowedProviderCodes[0] != "baostock" || got.AllowedProviderCodes[1] != "tushare" {
		t.Fatalf("pre-created maximum-window request = %+v", got)
	}
	_, err := creator.CreateDailyBarsCloseSeriesSnapshot(withQuantRunRef(context.Background(), request.RunRef),
		quantcontract.SnapshotCreateRequest{
			Symbol: "600519.SH", StartDate: "2026-10-10", EndDate: "2026-12-08", Limit: 20,
			SystemAsOf: now, AllowedProviderCodes: []string{"baostock", "tushare"},
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(base.requests) != 1 {
		t.Fatalf("Stage request did not reuse pre-created PIT snapshot: base calls=%d", len(base.requests))
	}
}

func TestPrepareRunSnapshotsContinuesAfterOneSymbolFails(t *testing.T) {
	base := &quantCapabilityDailyBarsSnapshotCreator{err: errors.New("provider unavailable")}
	capabilities := &ResearchflowCapabilities{
		dailyBarsSnapshotCreator: newRunScopedDailyBarsSnapshotCreator(base, time.Now),
	}
	request := RunSnapshotPreparation{
		RunRef: "run_2", SystemAsOf: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC),
		AllowedProviderCodes: []string{"baostock"},
		Stages: []RunSnapshotStage{
			{StageCode: QuantSMA20StageCode, Parameters: json.RawMessage(`{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-08","limit":20}`)},
			{StageCode: QuantTrendStageCode, Parameters: json.RawMessage(`{"symbol":"000158.SZ","start_date":"2026-08-11","end_date":"2026-12-08","limit":61}`)},
		},
	}
	if err := capabilities.PrepareRunSnapshots(context.Background(), request); err != nil {
		t.Fatalf("one symbol failure must not block other Stage preparation or Run creation: %v", err)
	}
	if len(base.requests) != 2 {
		t.Fatalf("preparation calls = %d, want both symbols attempted", len(base.requests))
	}
}
