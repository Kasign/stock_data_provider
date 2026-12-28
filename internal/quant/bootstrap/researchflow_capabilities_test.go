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
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
)

type quantCapabilityDailyBarsPorts struct {
	quantcontract.DailyBarsCloseSeriesSnapshotCreator
	quantcontract.CloseSeriesSnapshotReader
}

type quantCapabilityResearchDataPorts struct {
	quantcontract.ResearchDataSnapshotCreator
	quantcontract.ResearchDataSnapshotReader
	quantcontract.ResearchDataSnapshotBatchCreator
	quantcontract.ResearchDataSnapshotBatchReader
}

type quantCapabilityRiskPorts struct {
	quantcontract.TradingFactsSnapshotCreator
	quantcontract.TradingFactsReader
	quantcontract.TradingFactsPreparer
	quantcontract.OrderBookFactsPreparer
	quantcontract.LimitPoolFactsPreparer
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

func TestNewResearchflowCapabilitiesRequiresResearchDataPortsAsPair(t *testing.T) {
	ports := quantCapabilityResearchDataPorts{}
	if _, err := NewResearchflowCapabilities(ResearchflowDependencies{
		ResearchDataSnapshotCreator: ports,
	}); err == nil {
		t.Fatal("ResearchData Snapshot Creator without Reader was accepted")
	}
}

func TestNewResearchflowCapabilitiesRequiresResearchDataBatchPortsAsPair(t *testing.T) {
	ports := quantCapabilityResearchDataPorts{}
	if _, err := NewResearchflowCapabilities(ResearchflowDependencies{
		ResearchDataSnapshotBatchCreator: ports,
	}); err == nil {
		t.Fatal("ResearchData Snapshot Batch Creator without Reader was accepted")
	}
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
		DailyBarsSnapshotCreator:         dailyBars,
		CloseSeriesSnapshotReader:        dailyBars,
		TradingFactsSnapshotCreator:      riskPorts,
		TradingFactsReader:               riskPorts,
		TradingFactsPreparer:             riskPorts,
		OrderBookSnapshotCreator:         riskPorts,
		OrderBookFactsReader:             riskPorts,
		LimitPoolSnapshotCreator:         riskPorts,
		LimitPoolFactsReader:             riskPorts,
		RiskDecisionIDs:                  quantCapabilityDecisionIDs{},
		resultRepository:                 quantCapabilityRepository{},
		Now:                              func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) },
		DailyBarsProviderCodes:           []string{"eastmoney", "pytdx"},
		ResearchDataSnapshotCreator:      quantCapabilityResearchDataPorts{},
		ResearchDataSnapshotReader:       quantCapabilityResearchDataPorts{},
		ResearchDataSnapshotBatchCreator: quantCapabilityResearchDataPorts{},
		ResearchDataSnapshotBatchReader:  quantCapabilityResearchDataPorts{},
	})
	if err != nil {
		t.Fatal(err)
	}
	creator, reader := capabilities.ResearchDataSnapshotPorts()
	if creator == nil || reader == nil {
		t.Fatal("ResearchData Snapshot ports were not retained by Quant capabilities")
	}
	batchCreator, batchReader := capabilities.ResearchDataSnapshotBatchPorts()
	if batchCreator == nil || batchReader == nil {
		t.Fatal("ResearchData Snapshot Batch ports were not retained by Quant capabilities")
	}
	declaration := capabilities.Declaration()
	if declaration.ModuleCode != "quant" || len(declaration.Stages) != 6 {
		t.Fatalf("Quant capability declaration = %+v", declaration)
	}
	wantStages := []string{QuantSMA20StageCode, QuantFactorStageCode, QuantTrendStageCode, QuantRiskStageCode, quantstage.FactorResearchStageCode, quantstage.FactorResearchSeriesStageCode}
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
	if len(declaration.OutputRegistries) != 6 || len(declaration.ResourceInventories) != 1 ||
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

type quantCapabilityOrderBookFactsPreparer struct {
	calls  int
	symbol string
	err    error
}

func (p *quantCapabilityOrderBookFactsPreparer) PrepareOrderBookFacts(_ context.Context, symbol string) error {
	p.calls++
	p.symbol = symbol
	return p.err
}

type quantCapabilityLimitPoolFactsPreparer struct {
	calls     int
	symbol    string
	tradeDate string
	err       error
}

func (p *quantCapabilityLimitPoolFactsPreparer) PrepareLimitPoolFacts(_ context.Context, symbol, tradeDate string) error {
	p.calls++
	p.symbol = symbol
	p.tradeDate = tradeDate
	return p.err
}

func TestPrepareRunInputsPreparesRecoverableHistoricalRiskFactsAndSkipsLiveOrderBook(t *testing.T) {
	trading := &quantCapabilityTradingFactsPreparer{}
	orderBook := &quantCapabilityOrderBookFactsPreparer{}
	limitPool := &quantCapabilityLimitPoolFactsPreparer{}
	capabilities := &ResearchflowCapabilities{
		tradingFactsPreparer: trading, orderBookFactsPreparer: orderBook, limitPoolFactsPreparer: limitPool,
		now: func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) },
	}
	parameters := json.RawMessage(`{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("PrepareRunInputs: %v", err)
	}
	if trading.calls != 1 || trading.symbol != "600519.SH" || trading.tradeDate != "2026-12-04" {
		t.Fatalf("historical trading-status facts were not prepared for the requested date: %+v", trading)
	}
	if limitPool.calls != 1 || limitPool.symbol != "600519.SH" || limitPool.tradeDate != "2026-12-04" {
		t.Fatalf("historical limit-pool facts were not prepared for the requested date: %+v", limitPool)
	}
	if orderBook.calls != 0 {
		t.Fatalf("historical Run must not substitute current OrderBook data: %+v", orderBook)
	}
}

func TestPrepareRunInputsPreparesOrderBookForCurrentShanghaiTradeDate(t *testing.T) {
	trading := &quantCapabilityTradingFactsPreparer{}
	orderBook := &quantCapabilityOrderBookFactsPreparer{}
	limitPool := &quantCapabilityLimitPoolFactsPreparer{}
	capabilities := &ResearchflowCapabilities{
		tradingFactsPreparer: trading, orderBookFactsPreparer: orderBook, limitPoolFactsPreparer: limitPool,
		// UTC 的前一日 16:00 已是上海次日 00:00，验证日期判断使用上海时区。
		now: func() time.Time { return time.Date(2026, 12, 3, 16, 0, 0, 0, time.UTC) },
	}
	parameters := json.RawMessage(`{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("PrepareRunInputs: %v", err)
	}
	if trading.calls != 1 || limitPool.calls != 1 || orderBook.calls != 1 || orderBook.symbol != "600519.SH" {
		t.Fatalf("current-day Risk facts were not all prepared: trading=%+v order_book=%+v limit_pool=%+v", trading, orderBook, limitPool)
	}
}

func TestPrepareRunInputsPreparesHistoricalDailyBarsAlongsideRiskFacts(t *testing.T) {
	dailyBars := &quantCapabilityDailyBarsPreparer{}
	trading := &quantCapabilityTradingFactsPreparer{}
	orderBook := &quantCapabilityOrderBookFactsPreparer{}
	limitPool := &quantCapabilityLimitPoolFactsPreparer{}
	capabilities := &ResearchflowCapabilities{
		dailyBarsPreparer: dailyBars, tradingFactsPreparer: trading,
		orderBookFactsPreparer: orderBook, limitPoolFactsPreparer: limitPool,
		now: func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) },
	}
	parameters := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-04","limit":20},
		"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}
	}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("PrepareRunInputs: %v", err)
	}
	if len(dailyBars.queries) != 1 || dailyBars.queries[0].EndDate != "2026-12-04" {
		t.Fatalf("historical DailyBars were not prepared: %+v", dailyBars.queries)
	}
	if trading.calls != 1 || limitPool.calls != 1 || orderBook.calls != 0 {
		t.Fatalf("unexpected historical Risk preparation: trading=%+v limit_pool=%+v order_book=%+v", trading, limitPool, orderBook)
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

func TestPrepareRunInputsPreparesHistoricalFactsButSkipsCurrentOrderBook(t *testing.T) {
	trading := &quantCapabilityTradingFactsPreparer{}
	orderBook := &quantCapabilityOrderBookFactsPreparer{err: errors.New("order-book source temporarily unavailable")}
	limitPool := &quantCapabilityLimitPoolFactsPreparer{}
	capabilities := &ResearchflowCapabilities{
		tradingFactsPreparer: trading, orderBookFactsPreparer: orderBook, limitPoolFactsPreparer: limitPool,
		now: func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) },
	}
	parameters := json.RawMessage(`{"stages":{"quant.risk":{"symbol":"600519.SH","trade_date":"2026-12-04"}}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("historical Run preparation: %v", err)
	}
	if trading.calls != 1 || limitPool.calls != 1 || orderBook.calls != 0 {
		t.Fatalf("historical Run must prepare date-addressable facts but never current-only OrderBook: trading=%+v order_book=%+v limit_pool=%+v", trading, orderBook, limitPool)
	}
}

func TestPrepareRunInputsMergesDailyBarsWindowsForOneRunTarget(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage("{\"stages\":{\"quant.sma20\":{\"symbol\":\"600519.SH\",\"start_date\":\"2026-10-10\",\"end_date\":\"2026-12-08\",\"limit\":20},\"quant.factor\":{\"symbol\":\"600519.SH\",\"start_date\":\"2026-10-15\",\"end_date\":\"2026-12-08\",\"limit\":40},\"quant.trend\":{\"symbol\":\"600519.SH\",\"start_date\":\"2026-08-11\",\"end_date\":\"2026-12-08\",\"limit\":61},\"quant.backtest\":{\"symbol\":\"600519.SH\",\"start_date\":\"2026-07-01\",\"end_date\":\"2026-12-08\",\"limit\":80}}}")
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); err != nil {
		t.Fatalf("PrepareRunInputs() error = %v", err)
	}
	if len(preparer.queries) != 1 {
		t.Fatalf("daily-bars preparation calls = %d, want one query for the Run target", len(preparer.queries))
	}
	query := preparer.queries[0]
	if query.Symbol != "600519.SH" || query.StartDate != "2026-07-01" || query.EndDate != "2026-12-08" || query.Limit != 201 {
		t.Fatalf("merged Run target query = %+v", query)
	}
	if query.AdjustmentBasis != marketdataapp.AdjustmentNone || query.SystemObservedAtCutoff != nil {
		t.Fatalf("preparation must use unadjusted current view, got %+v", query)
	}
}

func TestPrepareRunInputsRejectsMixedRunTargetSecurities(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage("{\"stages\":{\"quant.sma20\":{\"symbol\":\"600519.SH\",\"start_date\":\"2026-10-10\",\"end_date\":\"2026-12-08\",\"limit\":20},\"quant.factor\":{\"symbol\":\"600519.SH\",\"start_date\":\"2026-10-15\",\"end_date\":\"2026-12-08\",\"limit\":40},\"quant.trend\":{\"symbol\":\"000158.SZ\",\"start_date\":\"2026-08-11\",\"end_date\":\"2026-12-08\",\"limit\":61},\"quant.risk\":{\"symbol\":\"600519.SH\",\"trade_date\":\"2026-12-08\"}}}")
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); !errors.Is(err, ErrMixedRunTargetSecurity) {
		t.Fatalf("mixed Run securities must be rejected, got %v", err)
	}
	if len(preparer.queries) != 0 {
		t.Fatalf("mixed-security Run must not prepare ambiguous market data: %+v", preparer.queries)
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

func TestPrepareRunInputsRejectsMixedRunTargetSecurity(t *testing.T) {
	preparer := &quantCapabilityDailyBarsPreparer{
		errorsBySymbol: map[string]error{"600519.SH": errors.New("provider unavailable")},
	}
	capabilities := &ResearchflowCapabilities{dailyBarsPreparer: preparer}
	parameters := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"600519.SH","start_date":"2026-10-10","end_date":"2026-12-08","limit":20},
		"quant.trend":{"symbol":"000158.SZ","start_date":"2026-08-11","end_date":"2026-12-08","limit":61}
	}}`)
	if err := capabilities.PrepareRunInputs(context.Background(), parameters); !errors.Is(err, ErrMixedRunTargetSecurity) {
		t.Fatalf("mixed-symbol Run must be rejected before preparing data, got %v", err)
	}
	if len(preparer.queries) != 0 {
		t.Fatalf("mixed-symbol Run unexpectedly triggered daily-bars preparation: %+v", preparer.queries)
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

func TestResearchflowStageResultTypesIncludesCrossSectionalFactorResearch(t *testing.T) {
	capabilities := &ResearchflowCapabilities{}
	reportTypes := capabilities.ResearchflowStageResultTypes()
	if len(reportTypes) != 4 || reportTypes[quantstage.FactorResearchStageCode] != "" {
		t.Fatalf("report projector ResultType map must remain limited to four report stages: %v", reportTypes)
	}
	got := capabilities.ResearchflowExtendedStageResultTypes()
	for stageCode, resultType := range map[string]string{
		quantstage.FactorResearchStageCode:       "factor_research",
		quantstage.FactorResearchSeriesStageCode: "factor_research_series",
	} {
		if got[stageCode] != resultType {
			t.Fatalf("Researchflow result type for %q = %q, want %q", stageCode, got[stageCode], resultType)
		}
	}
	got[quantstage.FactorResearchStageCode] = "mutated"
	if capabilities.ResearchflowExtendedStageResultTypes()[quantstage.FactorResearchStageCode] != "factor_research" {
		t.Fatal("mutating returned result type map changed Quant capability state")
	}
}
