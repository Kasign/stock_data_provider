package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantbacktest "example.com/stock-analysis-flow/internal/quant/backtest"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	"example.com/stock-analysis-flow/internal/quant/registry"
	quantstrategy "example.com/stock-analysis-flow/internal/quant/research/strategy"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// 这些未配置端口仅用于证明失败前不会触发 Data 或策略读取。
type uncalledDailyBacktestCreator struct {
	quantcontract.DailyBarsBacktestSnapshotCreator
}

type uncalledDailyBacktestReader struct {
	quantcontract.DailyBarsBacktestSnapshotReader
}

type uncalledDailyBacktestStrategies struct {
	quantcontract.StrategyDefinitions
}

func newTestDailyBacktestApplication(t *testing.T) *quantapplication.StrategyBacktester {
	t.Helper()
	metricRegistry, err := registry.NewProductionRegistry()
	if err != nil {
		t.Fatalf("NewProductionRegistry() error = %v", err)
	}
	evaluator, err := quantapplication.NewStrategyEvaluator(metricRegistry)
	if err != nil {
		t.Fatalf("NewStrategyEvaluator() error = %v", err)
	}
	backtester, err := quantapplication.NewStrategyBacktester(evaluator)
	if err != nil {
		t.Fatalf("NewStrategyBacktester() error = %v", err)
	}
	return backtester
}

func TestDailyBacktestStageExecutorRejectsMissingResourcePolicyBeforeExternalReads(t *testing.T) {
	executor := dailyBacktestStageExecutor{
		creator:    uncalledDailyBacktestCreator{},
		reader:     uncalledDailyBacktestReader{},
		backtester: newTestDailyBacktestApplication(t),
	}
	result, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		RunRef: "run_test", StageRef: "stage_test", StageCode: QuantDailyBacktestStageCode,
		Parameters: json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-01-01","end_date":"2026-01-31","limit":100,"strategy_ref":"strategy_test","strategy_version":1}`),
	})
	if err != nil {
		t.Fatalf("invalid ResourcePolicy should be retained as a failed Stage result: %v", err)
	}
	if result.AttemptStatus != stageport.AttemptFailed || result.StageStatus != stageport.StageFailed ||
		result.ProviderResult != nil || len(result.ReasonCodes) != 1 ||
		result.ReasonCodes[0] != "quant_backtest_resource_policy_invalid" {
		t.Fatalf("missing ResourcePolicy should fail closed before external reads: %+v", result)
	}
}

func TestValidQuantBacktestSymbolAcceptsSupportedAShareMarkets(t *testing.T) {
	for _, symbol := range []string{"600036.SH", "000001.SZ", "430047.BJ"} {
		if !validQuantBacktestSymbol(symbol) {
			t.Fatalf("supported A-share symbol %q was rejected", symbol)
		}
	}
	for _, symbol := range []string{"600036", "ABCDEF.SH", "600036.HK", "600036.SZ1"} {
		if validQuantBacktestSymbol(symbol) {
			t.Fatalf("invalid A-share symbol %q was accepted", symbol)
		}
	}
}

func TestDailyBacktestStageExecutorStopsBeforeResourcePolicyWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	executor := dailyBacktestStageExecutor{
		creator:    uncalledDailyBacktestCreator{},
		reader:     uncalledDailyBacktestReader{},
		strategies: uncalledDailyBacktestStrategies{},
		backtester: newTestDailyBacktestApplication(t),
	}
	result, err := executor.ExecuteStage(ctx, stageport.StageExecutionRequest{
		RunRef: "run_test", StageRef: "stage_test", StageCode: QuantDailyBacktestStageCode,
	})
	if err != nil {
		t.Fatalf("cancelled Stage should persist a failed result: %v", err)
	}
	if result.AttemptStatus != stageport.AttemptFailed || result.StageStatus != stageport.StageFailed ||
		result.ProviderResult != nil || len(result.ReasonCodes) != 1 ||
		result.ReasonCodes[0] != "quant_backtest_cancelled" {
		t.Fatalf("cancelled Stage was not stopped before external reads: %+v", result)
	}
}

type dailyBacktestStageFixture struct {
	snapshot             quantcontract.DailyBarsBacktestSnapshot
	createCalls          int
	readCalls            int
	createdRequest       quantcontract.SnapshotCreateRequest
	readSnapshotRef      string
	readAuthorizationRef string
}

func (fixture *dailyBacktestStageFixture) CreateDailyBarsBacktestSnapshot(
	ctx context.Context, request quantcontract.SnapshotCreateRequest,
) (quantcontract.SnapshotReferences, error) {
	fixture.createCalls++
	fixture.createdRequest = request
	return quantcontract.SnapshotReferences{SnapshotRef: "snapshot_backtest_test", AuthorizationRef: "authorization_backtest_test"}, nil
}

func (fixture *dailyBacktestStageFixture) ReadAuthorizedDailyBarsBacktestSnapshot(
	_ context.Context, snapshotRef, authorizationRef, purpose string,
) (quantcontract.DailyBarsBacktestSnapshot, error) {
	fixture.readCalls++
	fixture.readSnapshotRef, fixture.readAuthorizationRef = snapshotRef, authorizationRef
	if purpose != quantcontract.QuantPurposeCode {
		return quantcontract.DailyBarsBacktestSnapshot{}, fmt.Errorf("unexpected purpose %q", purpose)
	}
	return fixture.snapshot, nil
}

type dailyBacktestStrategyDefinitionsStub struct {
	version quantcontract.StrategyVersion
	calls   int
}

func (stub *dailyBacktestStrategyDefinitionsStub) Create(context.Context, quantcontract.StrategyDefinition) (quantcontract.StrategyVersion, error) {
	return quantcontract.StrategyVersion{}, errors.New("unexpected Create")
}
func (stub *dailyBacktestStrategyDefinitionsStub) AppendVersion(context.Context, string, uint64, quantcontract.StrategyDefinition) (quantcontract.StrategyVersion, error) {
	return quantcontract.StrategyVersion{}, errors.New("unexpected AppendVersion")
}
func (stub *dailyBacktestStrategyDefinitionsStub) Get(context.Context, string) (quantcontract.StrategySummary, error) {
	return quantcontract.StrategySummary{}, errors.New("unexpected Get")
}
func (stub *dailyBacktestStrategyDefinitionsStub) GetVersion(_ context.Context, ref string, number uint64) (quantcontract.StrategyVersion, error) {
	stub.calls++
	if ref != stub.version.StrategyRef || number != stub.version.Number {
		return quantcontract.StrategyVersion{}, errors.New("unexpected strategy selection")
	}
	return stub.version, nil
}
func (stub *dailyBacktestStrategyDefinitionsStub) List(context.Context, *quantcontract.StrategyCursor, int) ([]quantcontract.StrategySummary, error) {
	return nil, errors.New("unexpected List")
}

func newDailyBacktestStageFixture(t *testing.T, degraded bool) (*dailyBacktestStageFixture, dailyBacktestStageExecutor, stageport.StageExecutionRequest) {
	t.Helper()
	asOf := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	bars := make([]quantcontract.DailyBarsBacktestBar, 0, 9)
	for day := 1; day <= 9; day++ {
		date := fmt.Sprintf("2026-01-%02d", day)
		price := fmt.Sprintf("%d", 10+day)
		quality := "valid"
		if degraded && day == 8 {
			quality = "degraded"
		}
		bars = append(bars, quantcontract.DailyBarsBacktestBar{
			TradeDate: date, Open: price, High: price, Low: price, Close: price,
			QualityStatus: quality, QualityReasons: []string{},
			SourceRef: "source_backtest_test", SourceVersion: "v1", NormalizationVersion: "v1",
		})
	}
	warmupBars := make([]quantcontract.DailyBarsBacktestBar, 0, 20)
	warmupDates := make([]string, 0, 20)
	for day := 1; day <= 20; day++ {
		date := fmt.Sprintf("2025-12-%02d", day)
		price := fmt.Sprintf("%d", 10+day)
		warmupDates = append(warmupDates, date)
		warmupBars = append(warmupBars, quantcontract.DailyBarsBacktestBar{
			TradeDate: date, Open: price, High: price, Low: price, Close: price,
			QualityStatus: "valid", QualityReasons: []string{},
			SourceRef: "source_backtest_test", SourceVersion: "v1", NormalizationVersion: "v1",
		})
	}
	warmupCoverage := quantcontract.DailyBarsBacktestCoverage{
		CalendarQualityStatus: "valid", ExpectedTradingDays: 20, RequestedLimit: 20,
		MinimumRequiredBars: 1, CoverageBasis: "exchange_calendar",
		CoverageSufficient: true, Warnings: []string{},
	}
	qualityStatus := "valid"
	coverageSufficient := true
	warnings := []string{}
	if degraded {
		qualityStatus = "degraded"
		coverageSufficient = false
		warnings = []string{"coverage is partial"}
	}
	coverage := quantcontract.DailyBarsBacktestCoverage{
		CalendarQualityStatus: "valid", ExpectedTradingDays: 9, RequestedLimit: 100,
		MinimumRequiredBars: 5, CoverageBasis: "fixture_expected_trading_days",
		CoverageSufficient: coverageSufficient, Warnings: []string{},
	}
	snapshot := quantcontract.DailyBarsBacktestSnapshot{
		SnapshotRef: "snapshot_backtest_test", ManifestFingerprint: strings.Repeat("a", 64),
		PurposeCode: quantcontract.QuantPurposeCode, Symbol: "600036.SH",
		StartDate: "2026-01-01", EndDate: "2026-01-09", AdjustmentBasis: "none",
		SystemAsOf: formatStageSystemAsOf(asOf),
		Sources: []quantcontract.DailyBarsBacktestSource{{
			SourceRef: "source_backtest_test", SourceVersion: stringPointer("v1"),
			ProviderInterfaceVersion: "1.0.0",
		}},
		PayloadFingerprint: strings.Repeat("b", 64),
		Payload: quantcontract.DailyBarsBacktestPayload{
			SchemaVersion: quantcontract.DailyBarsBacktestPayloadSchemaVersion,
			PayloadKind:   quantcontract.DailyBarsBacktestPayloadKind,
			Symbol:        "600036.SH", Interval: "1d", StartDate: "2026-01-01", EndDate: "2026-01-09",
			AdjustmentBasis: "none", QualityStatus: qualityStatus, Warnings: warnings,
			CoverageEvidence: coverage, Bars: bars,
			ExcludedBars: []quantcontract.DailyBarsBacktestExcludedBar{},
			Warmup: quantcontract.DailyBarsBacktestWarmup{
				Status: "available", StartDate: "2025-12-01", EndDate: "2025-12-20",
				TradingCalendarRef: "calendar_backtest_test", CoverageTradingCalendarRef: "coverage_calendar_backtest_test",
				CalendarQualityStatus:  "valid",
				CalendarQualityReasons: []string{}, TradingDates: warmupDates,
				CoverageEvidence: warmupCoverage,
				Sources: []quantcontract.DailyBarsBacktestSource{{
					SourceRef: "source_backtest_test", SourceVersion: stringPointer("v1"),
					ProviderInterfaceVersion: "1.0.0",
				}},
				Bars: warmupBars, ExcludedBars: []quantcontract.DailyBarsBacktestExcludedBar{}, Warnings: []string{},
			},
		},
	}
	definition := quantcontract.StrategyDefinition{
		Name: "回测链路测试策略", RuleSetVersion: quantstrategy.RuleSetVersionV2,
		AlgorithmVersion: quantstrategy.AlgorithmVersionV2,
		Rules:            json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"entry_momentum","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"-1"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_momentum","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-1"}]}}`),
		ParameterSchema:  json.RawMessage(`{}`), DefaultParameters: json.RawMessage(`{}`),
	}
	version := quantcontract.StrategyVersion{StrategyRef: "strategy_backtest_test", Number: 1, Definition: definition}
	metricRegistry, err := registry.NewProductionRegistry()
	if err != nil {
		t.Fatalf("NewProductionRegistry() error = %v", err)
	}
	evaluator, err := quantapplication.NewStrategyEvaluator(metricRegistry)
	if err != nil {
		t.Fatalf("NewStrategyEvaluator() error = %v", err)
	}
	backtester, err := quantapplication.NewStrategyBacktester(evaluator)
	if err != nil {
		t.Fatalf("NewStrategyBacktester() error = %v", err)
	}
	fixture := &dailyBacktestStageFixture{snapshot: snapshot}
	executor := dailyBacktestStageExecutor{
		creator: fixture, reader: fixture,
		backtester: backtester,
	}
	request := stageport.StageExecutionRequest{
		RunRef: "run_backtest_test", StageRef: "stage_backtest_test",
		StageCode: QuantDailyBacktestStageCode, SystemAsOf: asOf,
		Parameters: func() json.RawMessage {
			encoded, _ := json.Marshal(struct {
				Symbol             string                    `json:"symbol"`
				StartDate          string                    `json:"start_date"`
				EndDate            string                    `json:"end_date"`
				Limit              int                       `json:"limit"`
				StrategyRef        string                    `json:"strategy_ref"`
				StrategyVersion    uint64                    `json:"strategy_version"`
				StrategyDefinition quantstrategy.Definition  `json:"strategy_definition"`
				Config             quantbacktest.Config      `json:"config"`
			}{
				Symbol: "600036.SH", StartDate: "2026-01-01", EndDate: "2026-01-09", Limit: 100,
				StrategyRef: "strategy_backtest_test", StrategyVersion: 1,
				StrategyDefinition: func() quantstrategy.Definition {
					raw, _ := json.Marshal(version.Definition)
					var definition quantstrategy.Definition
					_ = json.Unmarshal(raw, &definition)
					return definition
				}(),
				Config: quantbacktest.Config{
					InitialCash: "100000", TradeUnit: 100, BuyFeeRate: "0.0003",
					SellFeeRate: "0.0003", SellTaxRate: "0.0005", SlippageRate: "0.001", MinimumFee: "5",
				},
			})
			return encoded
		}(),
		ResourcePolicy: stageport.ResourcePolicySnapshot{
			PolicyRef: stageport.ReportResearchCompositeRef, PolicyFingerprint: strings.Repeat("c", 64),
			AllowedProviderCodes:      []string{"eastmoney"},
			AllowedSourceEndpointRefs: []string{"feed/primary@" + strings.Repeat("d", 64)},
		},
	}
	return fixture, executor, request
}

func stringPointer(value string) *string { return &value }

func TestDailyBacktestStageExecutorRunsAuthorizedSnapshotThroughPersistableOutput(t *testing.T) {
	fixture, executor, request := newDailyBacktestStageFixture(t, false)
	result, err := executor.ExecuteStage(context.Background(), request)
	if err != nil {
		t.Fatalf("ExecuteStage() error = %v", err)
	}
	if result.AttemptStatus != stageport.AttemptSucceeded || result.StageStatus != stageport.StageSucceeded ||
		result.QualityStatus != "valid" || result.ProviderResult == nil {
		t.Fatalf("complete daily backtest did not succeed: %+v", result)
	}
	if fixture.createCalls != 1 || fixture.readCalls != 1 ||
		fixture.createdRequest.Symbol != "600036.SH" ||
		fixture.createdRequest.SystemAsOf != request.SystemAsOf ||
		len(fixture.createdRequest.AllowedProviderCodes) != 1 ||
		fixture.readSnapshotRef != "snapshot_backtest_test" ||
		fixture.readAuthorizationRef != "authorization_backtest_test" {
		t.Fatalf("Data snapshot lifecycle did not receive the selected Run inputs: %+v", fixture)
	}
	if err := DailyBacktestOutputDescriptor().Entries[0].PayloadValidator(result.ProviderResult.Payload); err != nil {
		t.Fatalf("produced backtest payload failed its production validator: %v", err)
	}
	if err := DailyBacktestOutputDescriptor().Entries[0].QualitySummaryValidator(result.ProviderResult.QualitySummary); err != nil {
		t.Fatalf("produced quality summary failed its production validator: %v", err)
	}
	var output quantstage.DailyBacktestOutput
	if err := json.Unmarshal(result.ProviderResult.Payload, &output); err != nil {
		t.Fatal(err)
	}
	if output.RunRef != request.RunRef || output.StrategyRef != "strategy_backtest_test" ||
		output.StrategyVersion != 1 || len(output.Result.Daily) != 9 ||
		len(output.Result.Trades) == 0 || output.SnapshotRef != fixture.snapshot.SnapshotRef {
		t.Fatalf("persistable backtest output is incomplete: %+v", output)
	}
}

func TestDailyBacktestStageExecutorRetainsPartialCoverageAsDegradedOutput(t *testing.T) {
	_, executor, request := newDailyBacktestStageFixture(t, true)
	result, err := executor.ExecuteStage(context.Background(), request)
	if err != nil {
		t.Fatalf("ExecuteStage() error = %v", err)
	}
	if result.AttemptStatus != stageport.AttemptDegraded || result.StageStatus != stageport.StageDegraded ||
		result.QualityStatus != "degraded" || result.ProviderResult == nil {
		t.Fatalf("partial coverage should preserve the completed backtest as degraded: %+v", result)
	}
	if err := DailyBacktestOutputDescriptor().Entries[0].PayloadValidator(result.ProviderResult.Payload); err != nil {
		t.Fatalf("degraded backtest payload failed its production validator: %v", err)
	}
	if err := DailyBacktestOutputDescriptor().Entries[0].QualitySummaryValidator(result.ProviderResult.QualitySummary); err != nil {
		t.Fatalf("degraded quality summary failed its production validator: %v", err)
	}
}

func TestDailyBacktestStageExecutorResetsMetricWindowAfterExcludedTradingDay(t *testing.T) {
	fixture, executor, request := newDailyBacktestStageFixture(t, false)
	bars := append([]quantcontract.DailyBarsBacktestBar(nil), fixture.snapshot.Payload.Bars...)
	for day := 10; day <= 12; day++ {
		price := fmt.Sprintf("%d", 10+day)
		bars = append(bars, quantcontract.DailyBarsBacktestBar{
			TradeDate: fmt.Sprintf("2026-01-%02d", day), Open: price, High: price, Low: price, Close: price,
			QualityStatus: "valid", QualityReasons: []string{},
			SourceRef: "source_backtest_test", SourceVersion: "v1", NormalizationVersion: "v1",
		})
	}
	// 模拟 Data 排除 1 月 6 日的坏日线；前后两段不能拼成同一个 6 日动量窗口。
	bars = append(bars[:5], bars[6:]...)
	fixture.snapshot.EndDate = "2026-01-12"
	fixture.snapshot.Payload.EndDate = "2026-01-12"
	fixture.snapshot.Payload.Bars = bars
	fixture.snapshot.Payload.QualityStatus = "degraded"
	fixture.snapshot.Payload.Warnings = []string{"one daily bar was excluded"}
	fixture.snapshot.Payload.ExcludedBars = []quantcontract.DailyBarsBacktestExcludedBar{{
		TradeDate: "2026-01-06", SourceRef: "source_backtest_test", Reason: "invalid_ohlc",
	}}
	fixture.snapshot.Payload.CoverageEvidence.ExpectedTradingDays = 12
	request.Parameters = json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-01-01","end_date":"2026-01-12","limit":100,"strategy_ref":"strategy_backtest_test","strategy_version":1,"config":{"initial_cash":"100000","trade_unit":100,"buy_fee_rate":"0.0003","sell_fee_rate":"0.0003","sell_tax_rate":"0.001","slippage_rate":"0.001","minimum_fee":"5"}}`)

	result, err := executor.ExecuteStage(context.Background(), request)
	if err != nil {
		t.Fatalf("ExecuteStage() error = %v", err)
	}
	if result.StageStatus != stageport.StageDegraded || result.ProviderResult == nil {
		t.Fatalf("excluded input should retain a degraded backtest output: %+v", result)
	}
	var output quantstage.DailyBacktestOutput
	if err := json.Unmarshal(result.ProviderResult.Payload, &output); err != nil {
		t.Fatal(err)
	}
	if output.QualityStatus != "degraded" || len(output.ExcludedBars) != 1 {
		t.Fatalf("excluded-bar evidence was not retained: %+v", output)
	}
	for _, trade := range output.Result.Trades {
		if trade.DecisionDate >= "2026-01-07" {
			t.Fatalf("a signal must not bridge the excluded trading day; unexpected post-gap trade: %+v", trade)
		}
	}
	foundWarmup := false
	for _, outcome := range output.Result.DecisionOutcomes {
		if outcome.DecisionDate == "2026-01-11" && outcome.Status == "not_evaluable" {
			foundWarmup = true
			break
		}
	}
	if !foundWarmup {
		t.Fatalf("post-exclusion metric warm-up was not preserved: %+v", output.Result.DecisionOutcomes)
	}
}

func TestDailyBacktestStageExecutorDegradesButContinuesWithoutWarmup(t *testing.T) {
	fixture, executor, request := newDailyBacktestStageFixture(t, false)
	fixture.snapshot.Payload.Warmup = quantcontract.DailyBarsBacktestWarmup{
		Status: "unavailable", CalendarQualityStatus: "unknown",
		CalendarQualityReasons: []string{}, TradingDates: []string{},
		CoverageEvidence: quantcontract.DailyBarsBacktestCoverage{
			CalendarQualityStatus: "unknown", Warnings: []string{},
		},
		Sources:      []quantcontract.DailyBarsBacktestSource{},
		Bars:         []quantcontract.DailyBarsBacktestBar{},
		ExcludedBars: []quantcontract.DailyBarsBacktestExcludedBar{},
		Warnings:     []string{"warmup_trading_calendar_unavailable"},
	}
	result, err := executor.ExecuteStage(context.Background(), request)
	if err != nil {
		t.Fatalf("ExecuteStage() should preserve the formal backtest: %v", err)
	}
	if result.AttemptStatus != stageport.AttemptDegraded || result.StageStatus != stageport.StageDegraded ||
		result.ProviderResult == nil {
		t.Fatalf("missing warm-up should degrade, not block, the formal backtest: %+v", result)
	}
	var output quantstage.DailyBacktestOutput
	if err := json.Unmarshal(result.ProviderResult.Payload, &output); err != nil {
		t.Fatal(err)
	}
	if output.Warmup.Status != "unavailable" || output.QualityStatus != "degraded" ||
		len(output.Result.Daily) != len(fixture.snapshot.Payload.Bars) {
		t.Fatalf("formal ledger must survive unavailable warm-up: %+v", output)
	}
	for _, outcome := range output.Result.DecisionOutcomes {
		if outcome.DecisionDate == "2026-01-01" && outcome.Status != "not_evaluable" {
			t.Fatalf("first formal day should remain not_evaluable without history: %+v", outcome)
		}
	}
}

func TestDailyBacktestStageExecutorCutsWarmupWindowAtMissingTradingDay(t *testing.T) {
	fixture, executor, request := newDailyBacktestStageFixture(t, false)
	warmup := &fixture.snapshot.Payload.Warmup
	warmup.Bars = warmup.Bars[:len(warmup.Bars)-1]
	warmup.Status = "degraded"
	warmup.CoverageEvidence.CoverageSufficient = false
	warmup.ExcludedBars = []quantcontract.DailyBarsBacktestExcludedBar{{
		TradeDate: warmup.TradingDates[len(warmup.TradingDates)-1],
		SourceRef: "source_backtest_test", Reason: "missing_daily_bar",
	}}
	warmup.Warnings = []string{"one warm-up trading day is missing"}

	result, err := executor.ExecuteStage(context.Background(), request)
	if err != nil {
		t.Fatalf("ExecuteStage() error = %v", err)
	}
	if result.StageStatus != stageport.StageDegraded || result.ProviderResult == nil {
		t.Fatalf("partial warm-up should preserve a degraded formal backtest: %+v", result)
	}
	var output quantstage.DailyBacktestOutput
	if err := json.Unmarshal(result.ProviderResult.Payload, &output); err != nil {
		t.Fatal(err)
	}
	if output.Warmup.Status != "degraded" || len(output.Result.Daily) != len(fixture.snapshot.Payload.Bars) {
		t.Fatalf("warm-up gap must not change the formal ledger range: %+v", output)
	}
	for _, outcome := range output.Result.DecisionOutcomes {
		if outcome.DecisionDate == "2026-01-01" && outcome.Status != "not_evaluable" {
			t.Fatalf("indicator history must reset after the missing warm-up trading day: %+v", outcome)
		}
	}
}
