package bootstrap

import "testing"

func TestNewOwnerServicesRequiresCompleteDependencies(t *testing.T) {
	if _, err := NewOwnerServices(OwnerServicesDependencies{}); err == nil {
		t.Fatal("Researchflow Owner services accepted incomplete dependencies")
	}
}
