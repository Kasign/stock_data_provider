package bootstrap

import (
	"database/sql"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/application"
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


func TestPersistenceExposesConsumerSpecificViews(t *testing.T) {
	var _ interface {
		RuntimeStore() RuntimeStore
		OwnerStore() OwnerStore
		OutboxStore() application.OutboxStore
		TemplateRegistry() TemplatePublisher
		DatabaseClock() application.DatabaseClock
		StageOutputReader() application.StageOutputAssociationReader
	} = (*Persistence)(nil)
}

func TestPersistenceNilReceiverReturnsNilViews(t *testing.T) {
	var persistence *Persistence
	if persistence.RuntimeStore() != nil ||
		persistence.OwnerStore() != nil ||
		persistence.OutboxStore() != nil ||
		persistence.TemplateRegistry() != nil ||
		persistence.DatabaseClock() != nil ||
		persistence.StageOutputReader() != nil {
		t.Fatal("nil Persistence receiver must not expose non-nil capability views")
	}
}
