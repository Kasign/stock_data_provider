package strategy

import (
	"encoding/json"
	"testing"
)

const validRuleSetJSON = `{"entry":{"combination":"all","rules":[{"rule_id":"entry_rule","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gte","threshold":"0.05"}]},"exit":{"combination":"any","rules":[{"rule_id":"exit_rule","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}}`

func TestParseRuleSetAcceptsExplicitEntryAndExitGroups(t *testing.T) {
	set, err := ParseRuleSet(json.RawMessage(validRuleSetJSON))
	if err != nil {
		t.Fatalf("ParseRuleSet() error = %v", err)
	}
	if set.Entry.Combination != CombineAll || set.Exit.Combination != CombineAny ||
		len(set.Entry.Rules) != 1 || len(set.Exit.Rules) != 1 {
		t.Fatalf("unexpected parsed rule groups: %+v", set)
	}
}

func TestParseRuleSetRejectsUnknownOrAmbiguousRules(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"unknown root field", `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.1"}]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]},"script":"run"}`},
		{"unknown rule field", `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.1","expression":"x"}]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`},
		{"unsupported operator", `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"contains","threshold":"0.1"}]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`},
		{"duplicate rule id across groups", `{"entry":{"combination":"all","rules":[{"rule_id":"same","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.1"}]},"exit":{"combination":"all","rules":[{"rule_id":"same","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`},
		{"scientific notation", `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"1e-3"}]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`},
		{"missing entry group", `{"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`},
		{"empty exit group", `{"entry":{"combination":"all","rules":[{"rule_id":"r1","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.1"}]},"exit":{"combination":"all","rules":[]}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseRuleSet(json.RawMessage(tc.raw)); err == nil {
				t.Fatal("invalid rule set unexpectedly accepted")
			}
		})
	}
}

func TestRuleSetMetricCodesReturnsUnionSortedUnique(t *testing.T) {
	set, err := ParseRuleSet(json.RawMessage(validRuleSetJSON))
	if err != nil {
		t.Fatal(err)
	}
	set.Exit.Rules = append(set.Exit.Rules, Rule{MetricCode: "momentum_20d"})
	got := set.MetricCodes()
	want := []string{"momentum_20d", "momentum_5d"}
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
		t.Fatalf("exact comparison = %v, %v; want true, nil", matched, err)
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
		name, left, right string
		operator          ComparisonOperator
		want              bool
	}{
		{"greater", "2", "1", OperatorGT, true},
		{"greater or equal", "1", "1.0", OperatorGTE, true},
		{"less", "0.9", "1", OperatorLT, true},
		{"less or equal", "1", "1", OperatorLTE, true},
		{"equal", "1.000", "1", OperatorEQ, true},
		{"not equal", "1", "2", OperatorNEQ, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CompareDecimal(tc.left, tc.right, tc.operator)
			if err != nil || got != tc.want {
				t.Fatalf("CompareDecimal() = %v, %v; want %v, nil", got, err, tc.want)
			}
		})
	}
}
