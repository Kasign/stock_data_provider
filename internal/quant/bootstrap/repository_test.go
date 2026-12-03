package bootstrap

import (
	"database/sql"
	"testing"
)

func TestNewResultRepositoryRequiresDatabase(t *testing.T) {
	if _, err := NewResultRepository(nil); err == nil {
		t.Fatal("Quant Result Repository accepted a nil database")
	}
}

func TestNewAuthorizedResultReaderRequiresDependencies(t *testing.T) {
	if _, err := NewAuthorizedResultReader(nil, nil, nil, nil, nil); err == nil {
		t.Fatal("Quant authorized result reader accepted incomplete dependencies")
	}
}

func TestNewResultRepositoryRejectsMissingDatabaseBeforeAdapterConstruction(t *testing.T) {
	_, err := NewResultRepository((*sql.DB)(nil))
	if err == nil {
		t.Fatal("Quant Result Repository accepted a typed nil database")
	}
}

func TestNewResultAccessPolicyManagerRequiresDatabase(t *testing.T) {
	if _, err := NewResultAccessPolicyManager(nil); err == nil {
		t.Fatal("Quant Result Access Policy Manager accepted a nil database")
	}
}
