package strategy

import (
	"encoding/json"
	"errors"
	"testing"
)

func validDefinition() Definition {
	return Definition{
		Name:              "趋势跟随",
		Description:       "基于已确认指标的研究规则",
		RuleSetVersion:    "rules.v2",
		AlgorithmVersion:  "strategy-evaluator.v2",
		Rules:             json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]},"exit":{"combination":"all","rules":[{"rule_id":"momentum_20d_down","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}}`),
		ParameterSchema:   json.RawMessage(`{"type":"object","properties":{}}`),
		DefaultParameters: json.RawMessage(`{}`),
	}
}

func TestDefinitionValidateAcceptsStructuredDefinition(t *testing.T) {
	if err := validDefinition().Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestDefinitionValidateRejectsInvalidRuleAndParameterDocuments(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Definition)
	}{
		{name: "rules must be an object", change: func(v *Definition) { v.Rules = json.RawMessage(`[]`) }},
		{name: "rules array is required", change: func(v *Definition) {
			v.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[]},"exit":{"combination":"all","rules":[]}}`)
		}},
		{name: "rules array cannot be empty", change: func(v *Definition) {
			v.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`)
		}},
		{name: "each rule must be an object", change: func(v *Definition) {
			v.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":["script"]},"exit":{"combination":"all","rules":[{"rule_id":"r2","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"0"}]}}`)
		}},
		{name: "schema must be an object", change: func(v *Definition) { v.ParameterSchema = json.RawMessage(`[]`) }},
		{name: "defaults must be an object", change: func(v *Definition) { v.DefaultParameters = json.RawMessage(`null`) }},
		{name: "version must be canonical", change: func(v *Definition) { v.RuleSetVersion = " rules.v1" }},
		{name: "unsupported rule set version must not be stored", change: func(v *Definition) { v.RuleSetVersion = "rules.v3" }},
		{name: "unsupported evaluator version must not be stored", change: func(v *Definition) { v.AlgorithmVersion = "strategy-evaluator.v3" }},
		{name: "name must be canonical", change: func(v *Definition) { v.Name = " 策略" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := validDefinition()
			test.change(&value)
			if err := value.Validate(); !errors.Is(err, ErrInvalidDefinition) {
				t.Fatalf("Validate() error = %v, want ErrInvalidDefinition", err)
			}
		})
	}
}

func TestValidateReferenceRejectsWhitespaceAndInvalidValue(t *testing.T) {
	for _, value := range []string{"", " strategy_1", "strategy 1", "strategy\n1", "策略_1"} {
		if err := ValidateReference(value); !errors.Is(err, ErrInvalidReference) {
			t.Errorf("ValidateReference(%q) = %v, want ErrInvalidReference", value, err)
		}
	}
	if err := ValidateReference("strategy_0123456789abcdef"); err != nil {
		t.Fatalf("valid reference rejected: %v", err)
	}
}
