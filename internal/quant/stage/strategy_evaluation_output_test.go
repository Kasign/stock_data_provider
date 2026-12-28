package stage

import (
	"encoding/json"
	"testing"
)

func strategyEvaluationOutputFixture() StrategyEvaluationOutput {
	return StrategyEvaluationOutput{
		RunRef:          "run_strategy_123",
		StrategyRef:     "strategy_0123456789abcdef",
		StrategyVersion: 2,
		SecurityID:      "600036.SH",
		TradeDate:       "2026-12-22",
		SystemAsOf:      "2026-12-22T15:00:00Z",
		Status:          "matched",
		EntryStatus:     "matched",
		ExitStatus:      "matched",
		RuleResults: []StrategyEvaluationRuleOutput{
			{
				Group: "entry", RuleID: "momentum_20d_up",
				ResultID:   "quant_result:sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
				ResultType: "factor", Status: "matched", Actual: "0.08",
			},
			{
				Group: "exit", RuleID: "momentum_20d_down",
				ResultID:   "quant_result:sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
				ResultType: "factor", Status: "matched", Actual: "-0.03",
			},
		},
	}
}

func TestStrategyEvaluationOutputSchemaAndValidator(t *testing.T) {
	outputSchema := compileStageSchema(t, "QNT-QSR-005-strategy-evaluation-stage-output-2.0.0.schema.json")
	qualitySchema := compileStageSchema(t, "QNT-QSR-005-strategy-evaluation-quality-summary-2.0.0.schema.json")

	output := strategyEvaluationOutputFixture()
	payload := mustMarshalStageJSON(t, output)
	if err := ValidateStrategyEvaluationOutputJSON(payload); err != nil {
		t.Fatalf("runtime validator rejected valid output: %v", err)
	}
	validateStageSchemaInstance(t, outputSchema, payload)

	quality := StrategyEvaluationQualitySummary{Status: output.Status, EntryStatus: output.EntryStatus, ExitStatus: output.ExitStatus, Rules: len(output.RuleResults)}
	qualityPayload := mustMarshalStageJSON(t, quality)
	if err := ValidateStrategyEvaluationQualitySummaryJSON(qualityPayload); err != nil {
		t.Fatalf("runtime validator rejected valid quality summary: %v", err)
	}
	validateStageSchemaInstance(t, qualitySchema, qualityPayload)
}

func TestStrategyEvaluationOutputRejectsInvalidStructure(t *testing.T) {
	tests := []struct {
		name   string
		change func(*StrategyEvaluationOutput)
	}{
		{"unknown status", func(v *StrategyEvaluationOutput) { v.Status = "passed" }},
		{"missing strategy version", func(v *StrategyEvaluationOutput) { v.StrategyVersion = 0 }},
		{"invalid PIT timestamp", func(v *StrategyEvaluationOutput) { v.SystemAsOf = "2026-12-22T15:00:00+08:00" }},
		{"missing source result", func(v *StrategyEvaluationOutput) { v.RuleResults[0].ResultID = "" }},
		{"invalid decimal actual", func(v *StrategyEvaluationOutput) { v.RuleResults[0].Actual = "8e-2" }},
		{"duplicate rule id", func(v *StrategyEvaluationOutput) { v.RuleResults = append(v.RuleResults, v.RuleResults[0]) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			candidate := strategyEvaluationOutputFixture()
			tc.change(&candidate)
			payload := mustMarshalStageJSON(t, candidate)
			if err := ValidateStrategyEvaluationOutputJSON(payload); err == nil {
				t.Fatalf("invalid strategy output unexpectedly passed: %s", payload)
			}
		})
	}
	unknownField := []byte(`{"run_ref":"run_strategy_123","strategy_ref":"strategy_0123456789abcdef","strategy_version":2,"security_id":"600036.SH","trade_date":"2026-12-22","system_as_of":"2026-12-22T15:00:00Z","status":"matched","rule_results":[{"rule_id":"r1","result_id":"quant_result:sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","result_type":"factor","status":"matched","actual":"0.08"}],"extra":true}`)
	if err := ValidateStrategyEvaluationOutputJSON(unknownField); err == nil {
		t.Fatal("unknown payload field unexpectedly passed")
	}
}

func TestStrategyEvaluationOutputRejectsInconsistentOverallStatus(t *testing.T) {
	tests := []struct {
		name   string
		change func(*StrategyEvaluationOutput)
	}{
		{
			name: "matched without matched rule",
			change: func(v *StrategyEvaluationOutput) {
				v.RuleResults[0] = StrategyEvaluationRuleOutput{
					Group: "entry", RuleID: "r1", Status: "not_evaluable", Reason: "metric_missing",
				}
			},
		},
		{
			name: "not_matched with unevaluable rule",
			change: func(v *StrategyEvaluationOutput) {
				v.Status = "not_matched"
				v.EntryStatus = "not_evaluable"
				v.RuleResults[0] = StrategyEvaluationRuleOutput{
					Group: "entry", RuleID: "r1", Status: "not_evaluable", Reason: "metric_missing",
				}
			},
		},
		{
			name: "not_evaluable without unevaluable rule",
			change: func(v *StrategyEvaluationOutput) {
				v.Status = "not_evaluable"
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			candidate := strategyEvaluationOutputFixture()
			tc.change(&candidate)
			payload := mustMarshalStageJSON(t, candidate)
			if err := ValidateStrategyEvaluationOutputJSON(payload); err == nil {
				t.Fatalf("inconsistent overall/rule status unexpectedly passed: %s", payload)
			}
		})
	}
}

func TestStrategyEvaluationOutputAcceptsAllCombinationWithMixedRuleResults(t *testing.T) {
	output := strategyEvaluationOutputFixture()
	output.Status = "not_matched"
	output.EntryStatus = "not_matched"
	output.RuleResults = append(output.RuleResults, StrategyEvaluationRuleOutput{
		Group:      "entry",
		RuleID:     "momentum_5d_up",
		ResultID:   "quant_result:sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		ResultType: "factor",
		Status:     "not_matched",
		Actual:     "0.01",
	})
	payload := mustMarshalStageJSON(t, output)
	if err := ValidateStrategyEvaluationOutputJSON(payload); err != nil {
		t.Fatalf("valid all-combination output with matched and not_matched rules rejected: %v", err)
	}
}

func TestStrategyEvaluationOutputAcceptsDegradedMetricReason(t *testing.T) {
	tests := []struct {
		name   string
		status string
	}{
		{name: "matched", status: "matched"},
		{name: "not_matched", status: "not_matched"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			output := strategyEvaluationOutputFixture()
			output.Status = tc.status
			output.EntryStatus = tc.status
			output.RuleResults[0].Status = tc.status
			output.RuleResults[0].Actual = "0.08"
			output.RuleResults[0].Reason = "metric_quality_degraded"
			if tc.status == "not_matched" {
				output.RuleResults[0].Actual = "0.01"
			}
			payload := mustMarshalStageJSON(t, output)
			if err := ValidateStrategyEvaluationOutputJSON(payload); err != nil {
				t.Fatalf("valid degraded metric result was rejected: %v", err)
			}

			output.RuleResults[0].Reason = "unexpected_reason"
			payload = mustMarshalStageJSON(t, output)
			if err := ValidateStrategyEvaluationOutputJSON(payload); err == nil {
				t.Fatal("unknown reason on a comparable rule result unexpectedly passed")
			}
		})
	}
}

func TestStrategyEvaluationOutputRejectsUnknownRuleResultFields(t *testing.T) {
	payload := `{"run_ref":"run_strategy_123","strategy_ref":"strategy_0123456789abcdef","strategy_version":2,"security_id":"600036.SH","trade_date":"2026-12-22","system_as_of":"2026-12-22T15:00:00Z","status":"matched","rule_results":[{"rule_id":"r1","result_id":"quant_result:sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","result_type":"factor","status":"matched","actual":"0.08","unexpected":true}]}`
	if err := ValidateStrategyEvaluationOutputJSON([]byte(payload)); err == nil {
		t.Fatal("unknown rule result field unexpectedly passed")
	}
}

func TestStrategyEvaluationOutputAcceptsRuleIDAllowedByStrategyDefinition(t *testing.T) {
	output := strategyEvaluationOutputFixture()
	output.RuleResults[0].RuleID = "趋势_规则1"
	payload := mustMarshalStageJSON(t, output)
	if err := ValidateStrategyEvaluationOutputJSON(payload); err != nil {
		t.Fatalf("valid UTF-8 rule ID rejected: %v", err)
	}
}

func TestStrategyEvaluationOutputPreservesMissingMetricAsNotEvaluable(t *testing.T) {
	output := strategyEvaluationOutputFixture()
	output.Status = "not_evaluable"
	output.EntryStatus = "not_evaluable"
	output.RuleResults[0] = StrategyEvaluationRuleOutput{
		Group: "entry", RuleID: "momentum_20d_up",
		Status: "not_evaluable",
		Reason: "metric_missing",
	}
	payload := mustMarshalStageJSON(t, output)
	if err := ValidateStrategyEvaluationOutputJSON(payload); err != nil {
		t.Fatalf("not_evaluable output rejected: %v", err)
	}
}

func TestStrategyEvaluationQualitySummaryRejectsInvalidCountAndStatus(t *testing.T) {
	for _, summary := range []StrategyEvaluationQualitySummary{
		{Status: "matched", EntryStatus: "matched", ExitStatus: "matched", Rules: 0},
		{Status: "unknown", EntryStatus: "matched", ExitStatus: "matched", Rules: 1},
	} {
		payload, _ := json.Marshal(summary)
		if err := ValidateStrategyEvaluationQualitySummaryJSON(payload); err == nil {
			t.Fatalf("invalid quality summary unexpectedly passed: %s", payload)
		}
	}
}

func TestStrategyEvaluationOutputAcceptsDeterminedNonMatchWithOtherMissingRule(t *testing.T) {
	output := strategyEvaluationOutputFixture()
	output.Status = "not_matched"
	output.EntryStatus = "not_matched"
	output.RuleResults = []StrategyEvaluationRuleOutput{
		{
			Group:      "entry",
			RuleID:     "known_false",
			ResultID:   "quant_result:sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			ResultType: "factor",
			Status:     "not_matched",
			Actual:     "0.01",
		},
		{
			Group: "entry", RuleID: "missing_metric",
			Status: "not_evaluable",
			Reason: "metric_missing",
		},
		{
			Group: "exit", RuleID: "exit_matched",
			ResultID:   "quant_result:sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
			ResultType: "factor", Status: "matched", Actual: "-0.03",
		},
	}
	payload := mustMarshalStageJSON(t, output)
	if err := ValidateStrategyEvaluationOutputJSON(payload); err != nil {
		t.Fatalf("determined all-group non-match with an unrelated missing metric rejected: %v", err)
	}
}

func TestStrategyEvaluationOutputPreservesUnknownGroupInOverallStatus(t *testing.T) {
	output := strategyEvaluationOutputFixture()
	output.Status = "not_evaluable"
	output.EntryStatus = "not_matched"
	output.ExitStatus = "not_evaluable"
	output.RuleResults[0] = StrategyEvaluationRuleOutput{
		Group: "entry", RuleID: "momentum_20d_up",
		ResultID:   "quant_result:sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		ResultType: "factor", Status: "not_matched", Actual: "0.01",
	}
	output.RuleResults[1] = StrategyEvaluationRuleOutput{
		Group: "exit", RuleID: "momentum_20d_down",
		Status: "not_evaluable", Reason: "metric_missing",
	}
	payload := mustMarshalStageJSON(t, output)
	if err := ValidateStrategyEvaluationOutputJSON(payload); err != nil {
		t.Fatalf("valid output with an unknown rule group was rejected: %v", err)
	}

	quality := StrategyEvaluationQualitySummary{
		Status: output.Status, EntryStatus: output.EntryStatus,
		ExitStatus: output.ExitStatus, Rules: len(output.RuleResults),
	}
	qualityPayload := mustMarshalStageJSON(t, quality)
	if err := ValidateStrategyEvaluationQualitySummaryJSON(qualityPayload); err != nil {
		t.Fatalf("quality summary hid an unknown rule group: %v", err)
	}
}
