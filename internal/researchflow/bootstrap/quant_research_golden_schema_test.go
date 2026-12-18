package bootstrap

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestQuantResearchGoldenSplitsIntoFourValidLeafParameters(t *testing.T) {
	golden, err := os.ReadFile("../../../doc/researchflow/golden/quant-research-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	split, err := template.SplitPerStageParameters(json.RawMessage(golden))
	if err != nil {
		t.Fatalf("golden envelope is not a valid per-Stage document: %v", err)
	}
	validator, err := newParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{
		quantstage.SMA20StageCode:  quantSMA20ParameterSchemaRef,
		quantstage.FactorStageCode: quantFactorParameterSchemaRef,
		quantstage.TrendStageCode:  quantTrendParameterSchemaRef,
		quantstage.RiskStageCode:   quantRiskParameterSchemaRef,
	}
	if len(split) != len(refs) {
		t.Fatalf("split stage count = %d, want %d", len(split), len(refs))
	}
	for code, ref := range refs {
		subtree, ok := split[code]
		if !ok {
			t.Fatalf("golden envelope is missing stage %s", code)
		}
		if _, err := validator.Validate(context.Background(), ref, subtree); err != nil {
			t.Errorf("stage %s subtree %s does not satisfy its frozen parameter schema: %v", code, subtree, err)
		}
	}
}
