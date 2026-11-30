package bootstrap

import (
	"database/sql"
	"testing"
)

func TestNewPersistenceRequiresDatabase(t *testing.T) {
	_, err := NewPersistence(nil, PersistenceConfig{MaxQueuedRuns: 1, MaxWorkers: 1})
	if err == nil {
		t.Fatal("persistence accepted a nil database")
	}
}

func TestNewPersistenceRejectsMissingCapacity(t *testing.T) {
	_, err := NewPersistence(&sql.DB{}, PersistenceConfig{})
	if err == nil {
		t.Fatal("persistence accepted implicit capacity defaults")
	}
}
