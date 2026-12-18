package bootstrap

import (
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

func TestResolveQuantDailyBarsProvidersAcceptsReportCompositeSnapshot(t *testing.T) {
	snapshot := stageport.ResourcePolicySnapshot{
		PolicyRef:                 stageport.ReportResearchCompositeRef,
		PolicyFingerprint:         strings.Repeat("a", 64),
		AllowedProviderCodes:      []string{"eastmoney", "sina"},
		AllowedSourceEndpointRefs: []string{"feed/primary@" + strings.Repeat("b", 64)},
	}
	got, err := resolveQuantDailyBarsProviders(snapshot)
	if err != nil {
		t.Fatalf("Quant must consume its DailyBars inventory from the report composite snapshot: %v", err)
	}
	if len(got) != 2 || got[0] != "eastmoney" || got[1] != "sina" {
		t.Fatalf("DailyBars providers = %v, want [eastmoney sina]", got)
	}
}

func TestResolveQuantDailyBarsProvidersRejectsNewsOnlyPolicy(t *testing.T) {
	snapshot := stageport.ResourcePolicySnapshot{
		PolicyRef:            stageport.NewsSearchConfiguredProvidersRef,
		PolicyFingerprint:    strings.Repeat("a", 64),
		AllowedProviderCodes: []string{"tavily"},
	}
	if _, err := resolveQuantDailyBarsProviders(snapshot); err == nil {
		t.Fatal("Quant must not treat News Search providers as DailyBars providers")
	}
}
