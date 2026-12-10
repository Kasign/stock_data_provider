package bootstrap

import "testing"

func TestResearchflowCapabilitiesNewGetResultRequiresDependencies(t *testing.T) {
	var capabilities *ResearchflowCapabilities
	if _, err := capabilities.NewGetResult(nil, nil, nil); err == nil {
		t.Fatal("Quant GetResult accepted incomplete dependencies")
	}
}
