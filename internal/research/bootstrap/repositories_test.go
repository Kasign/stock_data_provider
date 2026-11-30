package bootstrap

import (
	"database/sql"
	"testing"
)

func TestNewRepositoriesRequiresDatabase(t *testing.T) {
	if _, err := NewRepositories(nil); err == nil {
		t.Fatal("Research repositories accepted a nil database")
	}
}

func TestNewServiceWithClaimsRequiresCompleteDependencies(t *testing.T) {
	if _, err := NewServiceWithClaims(nil, nil, nil); err == nil {
		t.Fatal("Research service accepted incomplete dependencies")
	}
}

func TestNewOutboxServiceRequiresDatabase(t *testing.T) {
	if _, err := NewOutboxService((*sql.DB)(nil)); err == nil {
		t.Fatal("Research Outbox accepted a typed nil database")
	}
}
