package strategy

import (
	"encoding/json"
	"testing"
)

func TestParseRuleSetAcceptsExplicitMetricVersions(t *testing.T) {
	raw := json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gte","threshold":"0.050000"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}`)
	set, err := ParseRuleSet(raw)
	if err != nil {
		t.Fatalf("ParseRuleSet() error = %v", err)
	}
	if set.Combination != CombineAll || len(set.Rules) != 1 || set.Rules[0].MetricCode != "momentum_20d" {
		t.Fatalf("unexpected parsed rule set: %+v", set)
	}
}

func TestParseRuleSetRejectsUnknownOrAmbiguousRules(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{name: "unknown root field", raw: `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.1"}],"script":"run"}`},
		{name: "unknown rule field", raw: `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.1","expression":"x"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}`},
		{name: "unsupported operator", raw: `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"contains","threshold":"0.1"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}`},
		{name: "duplicate rule id", raw: `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.1"},{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.1"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}`},
		{name: "scientific notation", raw: `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"1e-3"}]},"exit":{"combination":"all","rules":[{"rule_id":"exit_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}`},
		{name: "empty rule list", raw: `{"entry":{"combination":"all","rules":[]}`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseRuleSet(json.RawMessage(test.raw)); err == nil {
				t.Fatal("ParseRuleSet() unexpectedly accepted invalid rules")
			}
		})
	}
}

func TestRuleSetMetricCodesReturnsSortedUniqueCodes(t *testing.T) {
	set := RuleSet{Rules: []Rule{
		{MetricCode: "momentum_20d"},
		{MetricCode: "ma20_distance"},
		{MetricCode: "momentum_20d"},
		{MetricCode: "momentum_5d"},
	}}
	got := set.MetricCodes()
	want := []string{"ma20_distance", "momentum_20d", "momentum_5d"}
	if len(got) != len(want) {
		t.Fatalf("MetricCodes() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("MetricCodes() = %v, want %v", got, want)
		}
	}
}

func TestCompareDecimalUsesExactComparison(t *testing.T) {
	matched, err := CompareDecimal("0.1000000000000000001", "0.1", OperatorGT)
	if err != nil || !matched {
		t.Fatalf("exact greater-than comparison = %v, %v; want true, nil", matched, err)
	}
	matched, err = CompareDecimal("10000000000000000000000000000000000001", "10000000000000000000000000000000000000", OperatorGT)
	if err != nil || !matched {
		t.Fatalf("large integer comparison = %v, %v; want true, nil", matched, err)
	}
	matched, err = CompareDecimal("1.000", "1", OperatorEQ)
	if err != nil || !matched {
		t.Fatalf("equal decimal comparison = %v, %v; want true, nil", matched, err)
	}
}

func TestCompareDecimalSupportsEveryDeclaredOperator(t *testing.T) {
	cases := []struct {
		name     string
		left     string
		right    string
		operator ComparisonOperator
		want     bool
	}{
		{name: "greater", left: "2", right: "1", operator: OperatorGT, want: true},
		{name: "greater or equal", left: "1", right: "1.0", operator: OperatorGTE, want: true},
		{name: "less", left: "0.9", right: "1", operator: OperatorLT, want: true},
		{name: "less or equal", left: "1", right: "1", operator: OperatorLTE, want: true},
		{name: "equal", left: "1.000", right: "1", operator: OperatorEQ, want: true},
		{name: "not equal", left: "1", right: "2", operator: OperatorNEQ, want: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := CompareDecimal(test.left, test.right, test.operator)
			if err != nil || got != test.want {
				t.Fatalf("CompareDecimal() = %v, %v; want %v, nil", got, err, test.want)
			}
		})
	}
}
