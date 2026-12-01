package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestNewsSearchParameterSchemaRegistryIsStrictAndImmutable(t *testing.T) {
	validator, err := NewResearchflowParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	valid := json.RawMessage(" \n{\"query\":\"market news\",\"query_dimension\":\"company\",\"limit\":20}")
	snapshot, err := validator.Validate(context.Background(), NewsSearchParameterSchemaRef, valid)
	if err != nil {
		t.Fatalf("valid News Search parameters rejected: %v", err)
	}
	if snapshot.Ref != NewsSearchParameterSchemaRef || snapshot.Version != NewsSearchParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected immutable schema snapshot: %+v", snapshot)
	}

	invalid := []string{
		`{"query":"market","limit":0}`,
		`{"query":"market","limit":101}`,
		`{"query":"   ","limit":10}`,
		`{"query":"market"}`,
		`{"query":12,"limit":10}`,
		`{"query":"market","limit":10.5}`,
		`{"query":"market","limit":10,"unexpected":true}`,
	}
	for _, raw := range invalid {
		if _, err := validator.Validate(context.Background(), NewsSearchParameterSchemaRef, json.RawMessage(raw)); err == nil {
			t.Errorf("invalid News Search parameters were accepted: %s", raw)
		}
	}
	if _, err := validator.Validate(context.Background(), "unknown/schema", valid); !errors.Is(err, parameterschema.ErrSchemaNotFound) {
		t.Fatalf("unknown schema ref must remain distinguishable, got %v", err)
	}

	registry := NewsSearchParameterSchemaRegistry{}
	definition, err := registry.Get(context.Background(), NewsSearchParameterSchemaRef)
	if err != nil {
		t.Fatal(err)
	}
	definition.Document[0] = 'x'
	again, err := registry.Get(context.Background(), NewsSearchParameterSchemaRef)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(again.Document) {
		t.Fatal("mutating a returned schema definition changed the immutable registry")
	}
	documentedSchema, err := os.ReadFile("../../../doc/researchflow/schema/news-search-parameters-1.0.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(documentedSchema) != NewsSearchParameterSchemaDocument+"\n" {
		t.Fatal("documented News Search parameter schema drifted from the Researchflow module registry definition")
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/news-search-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), NewsSearchParameterSchemaRef, golden); err != nil {
		t.Fatalf("News Search parameter Golden does not satisfy its Schema: %v", err)
	}
}

func TestNewsSearchApplicabilityRuleRequiresExactVersion(t *testing.T) {
	evaluator := NewsSearchApplicabilityEvaluator{}
	parameters := json.RawMessage(`{"query":"market","limit":10}`)
	applicable, reason, err := evaluator.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: NewsSearchApplicabilityRuleRef, RuleVersion: NewsSearchApplicabilityVersion,
	}, parameters)
	if err != nil || !applicable || reason != "" {
		t.Fatalf("exact News Search rule should include the stage: applicable=%v reason=%q err=%v", applicable, reason, err)
	}
	_, _, err = evaluator.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: NewsSearchApplicabilityRuleRef, RuleVersion: "9.9.9",
	}, parameters)
	if !errors.Is(err, ErrUnsupportedNewsSearchApplicabilityRule) {
		t.Fatalf("unknown rule version must fail closed, got %v", err)
	}
	_, _, err = evaluator.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: NewsSearchApplicabilityRuleRef, RuleVersion: NewsSearchApplicabilityVersion,
	}, json.RawMessage(`[]`))
	if err == nil {
		t.Fatal("non-object parameters must be rejected")
	}
}

func TestQuantSMA20ParameterSchemaIsStrictImmutableAndDocumented(t *testing.T) {
	validator, err := NewQuantSMA20ParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	valid := json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`)
	snapshot, err := validator.Validate(context.Background(), QuantSMA20ParameterSchemaRef, valid)
	if err != nil {
		t.Fatalf("valid Quant SMA20 parameters rejected: %v", err)
	}
	if snapshot.Ref != QuantSMA20ParameterSchemaRef ||
		snapshot.Version != QuantSMA20ParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected Quant SMA20 parameter Schema snapshot: %+v", snapshot)
	}
	invalid := []string{
		`{"symbol":"600036","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`,
		`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":19}`,
		`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":1001}`,
		`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20,"extra":true}`,
	}
	for _, raw := range invalid {
		if _, err := validator.Validate(context.Background(), QuantSMA20ParameterSchemaRef, json.RawMessage(raw)); err == nil {
			t.Errorf("invalid Quant SMA20 parameters were accepted: %s", raw)
		}
	}
	documented, err := os.ReadFile("../../../doc/researchflow/schema/quant-sma20-parameters-1.0.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != QuantSMA20ParameterSchemaDocument+"\n" {
		t.Fatal("documented Quant SMA20 parameter Schema drifted from Researchflow module registry")
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/quant-sma20-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), QuantSMA20ParameterSchemaRef, golden); err != nil {
		t.Fatalf("Quant SMA20 parameter Golden does not satisfy its Schema: %v", err)
	}
}

func TestResearchflowCompositeSchemaAndApplicabilityRegistrySupportsNewsAndQuant(t *testing.T) {
	validator, err := NewResearchflowParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), NewsSearchParameterSchemaRef, json.RawMessage(`{"query":"market","limit":10}`)); err != nil {
		t.Fatalf("composite registry rejected News parameters: %v", err)
	}
	quantParameters := json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`)
	if _, err := validator.Validate(context.Background(), QuantSMA20ParameterSchemaRef, quantParameters); err != nil {
		t.Fatalf("composite registry rejected Quant parameters: %v", err)
	}
	evaluator := ResearchflowApplicabilityEvaluator{}
	for _, rule := range []template.ApplicabilityRule{
		{RuleRef: NewsSearchApplicabilityRuleRef, RuleVersion: NewsSearchApplicabilityVersion},
		{RuleRef: QuantSMA20ApplicabilityRuleRef, RuleVersion: QuantSMA20ApplicabilityVersion},
	} {
		parameters := json.RawMessage(`{"query":"market","limit":10}`)
		if rule.RuleRef == QuantSMA20ApplicabilityRuleRef {
			parameters = quantParameters
		}
		applicable, reason, err := evaluator.Evaluate(context.Background(), rule, parameters)
		if err != nil || !applicable || reason != "" {
			t.Fatalf("composite applicability rejected %s: applicable=%v reason=%q err=%v", rule.RuleRef, applicable, reason, err)
		}
	}
}

func TestNewsFeedParameterSchemaIsStrictImmutableAndDocumented(t *testing.T) {
	validator, err := NewResearchflowParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	valid := json.RawMessage("{}")
	snapshot, err := validator.Validate(context.Background(), NewsFeedParameterSchemaRef, valid)
	if err != nil {
		t.Fatalf("empty News Feed parameters rejected: %v", err)
	}
	if snapshot.Ref != NewsFeedParameterSchemaRef || snapshot.Version != NewsFeedParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected News Feed parameter Schema snapshot: %+v", snapshot)
	}
	for _, raw := range []string{"[]", "null", "{\"source_id\":\"source-a\"}", "{\"unexpected\":true}"} {
		if _, err := validator.Validate(context.Background(), NewsFeedParameterSchemaRef, json.RawMessage(raw)); err == nil {
			t.Errorf("invalid News Feed parameters were accepted: %s", raw)
		}
	}

	registry := ResearchflowParameterSchemaRegistry{}
	definition, err := registry.Get(context.Background(), NewsFeedParameterSchemaRef)
	if err != nil {
		t.Fatal(err)
	}
	definition.Document[0] = 'x'
	again, err := registry.Get(context.Background(), NewsFeedParameterSchemaRef)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(again.Document) {
		t.Fatal("mutating a returned News Feed schema definition changed the immutable registry")
	}
	documented, err := os.ReadFile("../../../doc/researchflow/schema/news-feed-collection-parameters-1.0.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != NewsFeedParameterSchemaDocument+"\n" {
		t.Fatal("documented News Feed parameter Schema drifted from Researchflow module registry")
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/news-feed-collection-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), NewsFeedParameterSchemaRef, golden); err != nil {
		t.Fatalf("News Feed parameter Golden does not satisfy its Schema: %v", err)
	}
}

func TestNewsFeedApplicabilityRuleRequiresExactVersionAndEmptyParameters(t *testing.T) {
	evaluator := NewsFeedApplicabilityEvaluator{}
	rule := template.ApplicabilityRule{RuleRef: NewsFeedApplicabilityRuleRef, RuleVersion: NewsFeedApplicabilityVersion}
	applicable, reason, err := evaluator.Evaluate(context.Background(), rule, json.RawMessage("{}"))
	if err != nil || !applicable || reason != "" {
		t.Fatalf("valid News Feed rule should include Stage: applicable=%v reason=%q err=%v", applicable, reason, err)
	}
	if _, _, err := evaluator.Evaluate(context.Background(), template.ApplicabilityRule{
		RuleRef: NewsFeedApplicabilityRuleRef, RuleVersion: "9.9.9",
	}, json.RawMessage("{}")); err == nil {
		t.Fatal("unknown News Feed applicability version was accepted")
	}
	if _, _, err := evaluator.Evaluate(context.Background(), rule, json.RawMessage("{\"source_id\":\"source-a\"}")); err == nil {
		t.Fatal("News Feed applicability accepted a caller-selected source")
	}
}
