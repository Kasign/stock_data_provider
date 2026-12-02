package bootstrap

import (
	"context"
	"database/sql"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

type recordingTemplatePublisher struct {
	published []template.WorkflowTemplate
}

func (p *recordingTemplatePublisher) Get(context.Context, string, string) (template.WorkflowTemplate, error) {
	return template.WorkflowTemplate{}, nil
}

func (p *recordingTemplatePublisher) Publish(_ context.Context, value template.WorkflowTemplate) error {
	p.published = append(p.published, value)
	return nil
}

func TestPersistencePublishesWorkflowSetWithoutExposingTemplatePort(t *testing.T) {
	publisher := &recordingTemplatePublisher{}
	persistence := &Persistence{templates: publisher}
	set := &ModuleWorkflowSet{templates: []template.WorkflowTemplate{
		{Ref: "research.test", Version: "1.0.0"},
	}}
	if err := persistence.PublishWorkflowSet(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	if len(publisher.published) != 1 || publisher.published[0].Ref != "research.test" {
		t.Fatalf("published templates = %+v", publisher.published)
	}
}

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
		RunReader() RunReader
		PublishWorkflowSet(context.Context, *ModuleWorkflowSet) error
		DatabaseClock() application.DatabaseClock
		StageOutputReader() application.StageOutputAssociationReader
	} = (*Persistence)(nil)
}

func TestPersistenceNewOutboxDispatcherRequiresPersistenceAndPublisher(t *testing.T) {
	if _, err := (*Persistence)(nil).NewOutboxDispatcher(struct{ OutboxPublisher }{}, OutboxDispatchConfig{}); err == nil {
		t.Fatal("nil Persistence accepted an Outbox Publisher")
	}
	persistence := &Persistence{}
	if _, err := persistence.NewOutboxDispatcher(nil, OutboxDispatchConfig{}); err == nil {
		t.Fatal("nil Outbox Publisher was accepted")
	}
}

func TestPersistenceNilReceiverReturnsNilViews(t *testing.T) {
	var persistence *Persistence
	if persistence.RunReader() != nil ||
		persistence.PublishWorkflowSet(context.Background(), nil) == nil ||
		persistence.DatabaseClock() != nil ||
		persistence.StageOutputReader() != nil {
		t.Fatal("nil Persistence receiver must not expose non-nil capability views")
	}
}
