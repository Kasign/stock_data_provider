package bootstrap

import "testing"

func TestResearchflowCapabilitiesNewAuthorizedResultReaderRequiresDependencies(t *testing.T) {
	var capabilities *ResearchflowCapabilities
	if _, err := capabilities.NewAuthorizedResultReader(nil, nil, nil); err == nil {
		t.Fatal("Quant authorized result reader accepted incomplete dependencies")
	}
}

func TestNewResultAccessPolicyManagerRequiresDatabase(t *testing.T) {
	if _, err := NewResultAccessPolicyManager(nil); err == nil {
		t.Fatal("Quant Result Access Policy Manager accepted a nil database")
	}
}
