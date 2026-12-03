package bootstrap

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestQuantFactorParameterSchemaIsStrictImmutableAndDocumented(t *testing.T) {
	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	valid := json.RawMessage(`{"factor_code":"ma20_distance","symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`)
	snapshot, err := validator.Validate(context.Background(), quantFactorParameterSchemaRef, valid)
	if err != nil {
		t.Fatalf("valid Quant Factor parameters rejected: %v", err)
	}
	if snapshot.Ref != quantFactorParameterSchemaRef || snapshot.Version != quantFactorParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected Quant Factor parameter Schema snapshot: %+v", snapshot)
	}
	for _, raw := range []string{
		`{"factor_code":"volatility_20d","symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`,
		`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`,
		`{"factor_code":"ma20_distance","symbol":"600036","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`,
		`{"factor_code":"ma20_distance","symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":5}`,
		`{"factor_code":"ma20_distance","symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":1001}`,
		`{"factor_code":"ma20_distance","symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20,"extra":true}`,
	} {
		if _, err := validator.Validate(context.Background(), quantFactorParameterSchemaRef, json.RawMessage(raw)); err == nil {
			t.Errorf("invalid Quant Factor parameters accepted: %s", raw)
		}
	}
	documented, err := os.ReadFile("../../../doc/researchflow/schema/quant-factor-parameters-1.0.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != quantFactorParameterSchemaDocument+"\n" {
		t.Fatal("documented Quant Factor Schema drifted from Researchflow registry")
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/quant-factor-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), quantFactorParameterSchemaRef, golden); err != nil {
		t.Fatalf("Quant Factor Golden rejected: %v", err)
	}
	evaluator := researchflowApplicabilityEvaluator{}
	rule := template.ApplicabilityRule{RuleRef: quantFactorApplicabilityRuleRef, RuleVersion: quantFactorApplicabilityVersion}
	if applicable, reason, err := evaluator.Evaluate(context.Background(), rule, valid); err != nil || !applicable || reason != "" {
		t.Fatalf("Quant Factor applicability rejected valid parameters: applicable=%v reason=%q err=%v", applicable, reason, err)
	}
	rule.RuleVersion = "9.9.9"
	if _, _, err := evaluator.Evaluate(context.Background(), rule, valid); err == nil {
		t.Fatal("unknown Quant Factor applicability version accepted")
	}
}

func TestQuantTrendParameterSchemaIsStrictImmutableAndDocumented(t *testing.T) {
	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	valid := json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-05-01","end_date":"2026-10-30","limit":61}`)
	snapshot, err := validator.Validate(context.Background(), quantTrendParameterSchemaRef, valid)
	if err != nil {
		t.Fatalf("valid Quant Trend parameters rejected: %v", err)
	}
	if snapshot.Ref != quantTrendParameterSchemaRef || snapshot.Version != quantTrendParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected Quant Trend Schema snapshot: %+v", snapshot)
	}
	for _, raw := range []string{
		`{"symbol":"600036.SH","start_date":"2026-05-01","end_date":"2026-10-30"}`,
		`{"symbol":"600036","start_date":"2026-05-01","end_date":"2026-10-30","limit":61}`,
		`{"symbol":"600036.SH","start_date":"2026-05-01","end_date":"2026-10-30","limit":60}`,
		`{"symbol":"600036.SH","start_date":"2026-05-01","end_date":"2026-10-30","limit":1001}`,
		`{"symbol":"600036.SH","start_date":"2026-05-01","end_date":"2026-10-30","limit":61,"window":60}`,
	} {
		if _, err := validator.Validate(context.Background(), quantTrendParameterSchemaRef, json.RawMessage(raw)); err == nil {
			t.Errorf("invalid Quant Trend parameters accepted: %s", raw)
		}
	}
	documented, err := os.ReadFile("../../../doc/researchflow/schema/quant-trend-parameters-1.0.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != quantTrendParameterSchemaDocument+"\n" {
		t.Fatal("documented Quant Trend Schema drifted from Researchflow registry")
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/quant-trend-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), quantTrendParameterSchemaRef, golden); err != nil {
		t.Fatalf("Quant Trend Golden rejected: %v", err)
	}
	evaluator := researchflowApplicabilityEvaluator{}
	rule := template.ApplicabilityRule{RuleRef: quantTrendApplicabilityRuleRef, RuleVersion: quantTrendApplicabilityVersion}
	if applicable, reason, err := evaluator.Evaluate(context.Background(), rule, valid); err != nil || !applicable || reason != "" {
		t.Fatalf("Quant Trend applicability rejected valid parameters: applicable=%v reason=%q err=%v", applicable, reason, err)
	}
	rule.RuleVersion = "9.9.9"
	if _, _, err := evaluator.Evaluate(context.Background(), rule, valid); err == nil {
		t.Fatal("unknown Quant Trend applicability version accepted")
	}
}

func TestQuantRiskParameterSchemaIsStrictImmutableAndDocumented(t *testing.T) {
	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	valid := json.RawMessage(`{"symbol":"600519.SH","trade_date":"2026-11-25"}`)
	snapshot, err := validator.Validate(context.Background(), quantRiskParameterSchemaRef, valid)
	if err != nil {
		t.Fatalf("valid Quant Risk parameters rejected: %v", err)
	}
	if snapshot.Ref != quantRiskParameterSchemaRef || snapshot.Version != quantRiskParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected Quant Risk Schema snapshot: %+v", snapshot)
	}
	for _, raw := range []string{
		`{"symbol":"600519","trade_date":"2026-11-25"}`,
		`{"symbol":"600519.SH"}`,
		`{"trade_date":"2026-11-25"}`,
		`{"symbol":"600519.SH","trade_date":"2026/11/25"}`,
		`{"symbol":"600519.SH","trade_date":"2026-11-25","window":20}`,
		`{"symbol":"600519.SH","trade_date":"2026-11-25","threshold":0.05}`,
	} {
		if _, err := validator.Validate(context.Background(), quantRiskParameterSchemaRef, json.RawMessage(raw)); err == nil {
			t.Errorf("invalid Quant Risk parameters accepted: %s", raw)
		}
	}
	documented, err := os.ReadFile("../../../doc/researchflow/schema/quant-risk-parameters-1.0.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != quantRiskParameterSchemaDocument+"\n" {
		t.Fatal("documented Quant Risk Schema drifted from Researchflow registry")
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/quant-risk-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), quantRiskParameterSchemaRef, golden); err != nil {
		t.Fatalf("Quant Risk Golden rejected: %v", err)
	}
	evaluator := researchflowApplicabilityEvaluator{}
	rule := template.ApplicabilityRule{RuleRef: quantRiskApplicabilityRuleRef, RuleVersion: quantRiskApplicabilityVersion}
	if applicable, reason, err := evaluator.Evaluate(context.Background(), rule, valid); err != nil || !applicable || reason != "" {
		t.Fatalf("Quant Risk applicability rejected valid parameters: applicable=%v reason=%q err=%v", applicable, reason, err)
	}
	rule.RuleVersion = "9.9.9"
	if _, _, err := evaluator.Evaluate(context.Background(), rule, valid); err == nil {
		t.Fatal("unknown Quant Risk applicability version accepted")
	}
}
