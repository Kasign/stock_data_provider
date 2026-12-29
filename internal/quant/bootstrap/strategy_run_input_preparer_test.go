package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	quantstrategy "example.com/stock-analysis-flow/internal/quant/research/strategy"
)

type strategyVersionReaderFake struct {
	version    quantstrategy.Version
	err        error
	gotRef     string
	gotVersion uint64
}

func (fake *strategyVersionReaderFake) Get(_ context.Context, ref string) (quantstrategy.Strategy, error) {
	fake.gotRef = ref
	return quantstrategy.Strategy{
		Ref: fake.version.StrategyRef, CurrentVersion: fake.version.Number, Definition: fake.version.Definition,
	}, fake.err
}

func TestStrategyRunInputPreparerDerivesFactorCodesFromFixedStrategyVersion(t *testing.T) {
	reader := &strategyVersionReaderFake{version: quantstrategy.Version{
		StrategyRef: "strategy-1",
		Number:      7,
		Definition: quantstrategy.Definition{Rules: json.RawMessage(`{
 "entry":{"combination":"all","rules":[
  {"rule_id":"r1","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0"},
  {"rule_id":"r2","metric_code":"ma20_distance","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gte","threshold":"0"}]},
 "exit":{"combination":"any","rules":[
  {"rule_id":"r3","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gte","threshold":"0"},
  {"rule_id":"r4","metric_code":"sma","schema_version":"1.0.0","algorithm_version":"sma20-decimal-exact-v1","operator":"lt","threshold":"10"}]}
}`)},
	}}
	preparer, err := NewStrategyRunInputPreparer(reader)
	if err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"stages":{
		"quant.factor":{"factor_codes":["momentum_5d"],"symbol":"600000.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":6},
		"quant.strategy.evaluate":{"strategy_ref":"strategy-1","strategy_version":7}
	}}`)
	prepared, err := preparer.PrepareCreateRunParameters(
		context.Background(), time.Time{}, "idem-1", "quant.research", "1.3.0", input,
	)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Stages map[string]json.RawMessage `json:"stages"`
	}
	if err := json.Unmarshal(prepared, &envelope); err != nil {
		t.Fatal(err)
	}
	var strategySnapshot struct {
		Definition quantstrategy.Definition `json:"strategy_definition"`
	}
	if err := json.Unmarshal(envelope.Stages["quant.strategy.evaluate"], &strategySnapshot); err != nil {
		t.Fatal(err)
	}
	if strategySnapshot.Definition.Name != reader.version.Definition.Name ||
		string(strategySnapshot.Definition.Rules) != string(reader.version.Definition.Rules) {
		t.Fatalf("Run did not freeze the strategy definition: %+v", strategySnapshot.Definition)
	}
	var factor struct {
		FactorCodes []string `json:"factor_codes"`
		Symbol      string   `json:"symbol"`
		StartDate   string   `json:"start_date"`
		EndDate     string   `json:"end_date"`
		Limit       int      `json:"limit"`
	}
	if err := json.Unmarshal(envelope.Stages["quant.factor"], &factor); err != nil {
		t.Fatal(err)
	}
	if reader.gotRef != "strategy-1" {
		t.Fatalf("preparer did not load the current strategy: %+v", reader)
	}
	if len(factor.FactorCodes) != 3 ||
		factor.FactorCodes[0] != "ma20_distance" ||
		factor.FactorCodes[1] != "momentum_20d" ||
		factor.FactorCodes[2] != "momentum_5d" {
		t.Fatalf("Factor codes were not derived from immutable rules: %v", factor.FactorCodes)
	}
	if factor.Symbol != "600000.SH" || factor.StartDate != "2026-10-01" ||
		factor.EndDate != "2026-10-30" || factor.Limit != 21 {
		t.Fatalf("minimum Factor sample count or user window was not preserved: %+v", factor)
	}
}

func TestStrategyRunInputPreparerFreezesStandaloneBacktestDefinition(t *testing.T) {
	definition := quantstrategy.Definition{
		Name: "backtest snapshot", RuleSetVersion: quantstrategy.RuleSetVersionV2,
		AlgorithmVersion: quantstrategy.AlgorithmVersionV2,
		Rules:            json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"entry","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`),
		ParameterSchema:  json.RawMessage(`{}`), DefaultParameters: json.RawMessage(`{}`),
	}
	reader := &strategyVersionReaderFake{version: quantstrategy.Version{
		StrategyRef: "strategy-backtest", Number: 3, Definition: definition,
	}}
	preparer, err := NewStrategyRunInputPreparer(reader)
	if err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"symbol":"600000.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":100,"strategy_ref":"strategy-backtest","strategy_version":3,"config":{"initial_cash":"100000"}}`)
	prepared, err := preparer.PrepareCreateRunParameters(context.Background(), time.Time{}, "", "quant.backtest", "", input)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		StrategyDefinition quantstrategy.Definition `json:"strategy_definition"`
	}
	if err := json.Unmarshal(prepared, &got); err != nil {
		t.Fatal(err)
	}
	if got.StrategyDefinition.Name != definition.Name ||
		string(got.StrategyDefinition.Rules) != string(definition.Rules) {
		t.Fatalf("standalone backtest did not freeze its strategy definition: %+v", got.StrategyDefinition)
	}
	if reader.gotRef != "strategy-backtest" {
		t.Fatalf("backtest preparer did not load the current strategy: %+v", reader)
	}
}

func TestStrategyRunInputPreparerAllowsSMAOnlyStrategy(t *testing.T) {
	reader := &strategyVersionReaderFake{version: quantstrategy.Version{
		StrategyRef: "strategy-2",
		Number:      1,
		Definition: quantstrategy.Definition{Rules: json.RawMessage(`{
 "entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"sma","schema_version":"1.0.0","algorithm_version":"sma20-decimal-exact-v1","operator":"gt","threshold":"0"}]},
 "exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"sma","schema_version":"1.0.0","algorithm_version":"sma20-decimal-exact-v1","operator":"lt","threshold":"0"}]}
}`)},
	}}
	preparer, err := NewStrategyRunInputPreparer(reader)
	if err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"stages":{
		"quant.factor":{"factor_codes":["momentum_5d"],"symbol":"600000.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20},
		"quant.strategy.evaluate":{"strategy_ref":"strategy-2","strategy_version":1}
	}}`)
	prepared, err := preparer.PrepareCreateRunParameters(context.Background(), time.Time{}, "", "quant.research", "1.3.0", input)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Stages map[string]json.RawMessage `json:"stages"`
	}
	if err := json.Unmarshal(prepared, &envelope); err != nil {
		t.Fatal(err)
	}
	var factor struct {
		FactorCodes []string `json:"factor_codes"`
	}
	if err := json.Unmarshal(envelope.Stages["quant.factor"], &factor); err != nil {
		t.Fatal(err)
	}
	if factor.FactorCodes == nil || len(factor.FactorCodes) != 0 {
		t.Fatalf("SMA-only strategy should not request Factor production: %v", factor.FactorCodes)
	}
}

func TestStrategyRunInputPreparerRejectsMetricsWithoutProducer(t *testing.T) {
	reader := &strategyVersionReaderFake{version: quantstrategy.Version{
		StrategyRef: "strategy-3",
		Number:      1,
		Definition: quantstrategy.Definition{Rules: json.RawMessage(`{
 "entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_60d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0"}]},
 "exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"sma","schema_version":"1.0.0","algorithm_version":"sma20-decimal-exact-v1","operator":"lt","threshold":"0"}]}
}`)},
	}}
	preparer, err := NewStrategyRunInputPreparer(reader)
	if err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"stages":{
		"quant.factor":{"factor_codes":["momentum_5d"],"symbol":"600000.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20},
		"quant.strategy.evaluate":{"strategy_ref":"strategy-3","strategy_version":1}
	}}`)
	if _, err := preparer.PrepareCreateRunParameters(context.Background(), time.Time{}, "", "quant.research", "1.3.0", input); err == nil {
		t.Fatal("metric without a published producer must not be silently omitted")
	}
}

func TestStrategyRunInputPreparerPropagatesVersionReadError(t *testing.T) {
	reader := &strategyVersionReaderFake{err: errors.New("repository unavailable")}
	preparer, err := NewStrategyRunInputPreparer(reader)
	if err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"stages":{
		"quant.factor":{"factor_codes":[],"symbol":"600000.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20},
		"quant.strategy.evaluate":{"strategy_ref":"strategy-4","strategy_version":2}
	}}`)
	if _, err := preparer.PrepareCreateRunParameters(context.Background(), time.Time{}, "", "quant.research", "1.3.0", input); err == nil {
		t.Fatal("strategy version lookup error was ignored")
	}
}

func TestStrategyRunInputPreparerRejectsNilContext(t *testing.T) {
	preparer, err := NewStrategyRunInputPreparer(&strategyVersionReaderFake{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := preparer.PrepareCreateRunParameters(nil, time.Time{}, "", "quant.research", "1.3.0", json.RawMessage(`{}`)); err == nil {
		t.Fatal("nil context must not silently bypass strategy input preparation")
	}
}

func TestStrategyRunInputPreparerRejectsMismatchedVersionIdentity(t *testing.T) {
	cases := []struct {
		name    string
		version quantstrategy.Version
	}{
		{
			name:    "different strategy",
			version: quantstrategy.Version{StrategyRef: "another-strategy", Number: 7},
		},
		{
			name:    "different version",
			version: quantstrategy.Version{StrategyRef: "strategy-1", Number: 8},
		},
	}
	input := json.RawMessage(`{"stages":{
		"quant.factor":{"factor_codes":[],"symbol":"600000.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20},
		"quant.strategy.evaluate":{"strategy_ref":"strategy-1","strategy_version":7}
	}}`)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			preparer, err := NewStrategyRunInputPreparer(&strategyVersionReaderFake{version: testCase.version})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := preparer.PrepareCreateRunParameters(
				context.Background(), time.Time{}, "", "quant.research", "", input,
			); err == nil {
				t.Fatal("mismatched strategy version identity must be rejected")
			}
		})
	}
}
