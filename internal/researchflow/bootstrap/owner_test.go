package bootstrap

import (
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

var _ CreateRunUseCase = (*application.CreateRunService)(nil)
var _ GetRunUseCase = (*application.GetRunService)(nil)
var _ GetRunAttemptsUseCase = (*application.GetRunAttemptsService)(nil)
var _ CancelRunUseCase = (*application.CancelRunService)(nil)

func TestNewOwnerServicesRequiresCompleteDependencies(t *testing.T) {
	if _, err := NewOwnerServices(OwnerServicesDependencies{}); err == nil {
		t.Fatal("Researchflow Owner services accepted incomplete dependencies")
	}
}
