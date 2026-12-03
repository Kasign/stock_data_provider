package bootstrap

import (
	"context"
	"testing"

	"example.com/stock-analysis-flow/internal/news/config"
)

func TestDiagnosticFacadesKeepProbePortsInsideNewsBootstrap(t *testing.T) {
	storageChecks := StorageChecks(nil)
	if len(storageChecks) != 2 {
		t.Fatalf("StorageChecks() returned %d checks, want 2", len(storageChecks))
	}
	for _, check := range storageChecks {
		if _, err := check.Run(context.Background()); err == nil {
			t.Fatalf("storage check %q must fail closed without its News-owned probe", check.ID)
		}
	}

	retentionCheck := ObservationRetentionCheck(nil)
	if _, err := retentionCheck.Run(context.Background()); err == nil {
		t.Fatal("retention check must fail closed without its News-owned probe")
	}

	if got := len(ParserChecks()); got != 2 {
		t.Fatalf("ParserChecks() returned %d checks, want 2", got)
	}
	if got := len(ProviderConfigChecks(config.Config{})); got != 4 {
		t.Fatalf("ProviderConfigChecks() returned %d checks, want 4", got)
	}
}
