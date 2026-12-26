package bootstrap

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestQuantBacktestParameterSchemaIsStrictAndDocumented(t *testing.T) {
	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/quant-backtest-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := validator.Validate(context.Background(), quantBacktestParameterSchemaRef, golden)
	if err != nil {
		t.Fatalf("valid Quant backtest parameters rejected: %v", err)
	}
	if snapshot.Ref != quantBacktestParameterSchemaRef ||
		snapshot.Version != quantBacktestParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected Quant backtest parameter Schema snapshot: %+v", snapshot)
	}
	assertParameterSchemaDocMatchesEmbedded(t, quantBacktestParameterSchemaRef)

	invalid := []string{
		`{"symbol":"600036","start_date":"2026-10-01","end_date":"2026-10-30","limit":100,"strategy_ref":"strategy_0123456789abcdef","strategy_version":1,"config":{"initial_cash":"100000","trade_unit":100,"buy_fee_rate":"0.0003","sell_fee_rate":"0.0003","sell_tax_rate":"0.0005","slippage_rate":"0.001","minimum_fee":"5"}}`,
		`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":1001,"strategy_ref":"strategy_0123456789abcdef","strategy_version":1,"config":{"initial_cash":"100000","trade_unit":100,"buy_fee_rate":"0.0003","sell_fee_rate":"0.0003","sell_tax_rate":"0.0005","slippage_rate":"0.001","minimum_fee":"5"}}`,
		`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":100,"strategy_ref":"strategy_0123456789abcdef","strategy_version":1,"config":{"initial_cash":"0","trade_unit":100,"buy_fee_rate":"0.0003","sell_fee_rate":"0.0003","sell_tax_rate":"0.0005","slippage_rate":"0.001","minimum_fee":"5"}}`,
		`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":100,"strategy_ref":"strategy_0123456789abcdef","strategy_version":1,"config":{"initial_cash":"100000","trade_unit":0,"buy_fee_rate":"0.0003","sell_fee_rate":"0.0003","sell_tax_rate":"0.0005","slippage_rate":"0.001","minimum_fee":"5"}}`,
		`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":100,"strategy_ref":"strategy_0123456789abcdef","strategy_version":1,"config":{"initial_cash":"100000","trade_unit":100,"buy_fee_rate":"0.0003","sell_fee_rate":"0.0003","sell_tax_rate":"0.0005","slippage_rate":"0.001","minimum_fee":"5"},"extra":true}`,
	}
	for _, raw := range invalid {
		if _, err := validator.Validate(context.Background(), quantBacktestParameterSchemaRef, json.RawMessage(raw)); err == nil {
			t.Errorf("invalid Quant backtest parameters accepted: %s", raw)
		}
	}
	rule := template.ApplicabilityRule{RuleRef: quantBacktestApplicabilityRuleRef, RuleVersion: quantBacktestApplicabilityVersion}
	evaluator := researchflowApplicabilityEvaluator{}
	if applicable, reason, err := evaluator.Evaluate(context.Background(), rule, golden); err != nil || !applicable || reason != "" {
		t.Fatalf("Quant backtest applicability rejected valid strategy selection: applicable=%v reason=%q err=%v", applicable, reason, err)
	}
	var reversed map[string]any
	if err := json.Unmarshal(golden, &reversed); err != nil {
		t.Fatal(err)
	}
	reversed["start_date"] = "2026-12-20"
	reversed["end_date"] = "2026-10-01"
	reversedJSON, err := json.Marshal(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if applicable, reason, err := evaluator.Evaluate(context.Background(), rule, reversedJSON); err != nil ||
		applicable || reason != "quant_backtest_parameters_invalid" {
		t.Fatalf("reversed date range applicability = %v, %q, %v", applicable, reason, err)
	}
}
