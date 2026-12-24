package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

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

type stageAssociationApplicationRunReaderStub struct {
	result application.CreateRunResult
	err    error
	runRef string
}

func (stub *stageAssociationApplicationRunReaderStub) GetRun(_ context.Context, runRef string) (application.CreateRunResult, error) {
	stub.runRef = runRef
	return stub.result, stub.err
}

type recordingStageOutputAssociationReader struct {
	runRef      string
	expectation application.StageOutputExpectation
	resource    application.StageOutputResource
}

func (r *recordingStageOutputAssociationReader) Read(_ context.Context, runRef string, expectation application.StageOutputExpectation) (application.StageOutputResource, error) {
	r.runRef = runRef
	r.expectation = expectation
	return r.resource, nil
}

func TestRunStageReaderProjectsOnlyAssociationFieldsAndCopiesReferences(t *testing.T) {
	outputRef, qualityRef := "output:001", "quality:001"
	underlying := &stageAssociationApplicationRunReaderStub{
		result: application.CreateRunResult{
			Run: application.RunSnapshot{
				RunRef: "run:001", Status: application.RunStatusSucceeded,
				SystemAsOf: time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC),
			},
			Stages: []application.StageSnapshot{{
				RunRef: "run:001", StageRef: "stage:001", StageCode: "quant.factor",
				Status: application.StageStatusSucceeded, OutputRef: &outputRef,
				QualitySummaryRef: &qualityRef,
			}},
		},
	}
	reader := runStageReader{reader: underlying}
	result, err := reader.GetRunStages(context.Background(), "run:001")
	if err != nil {
		t.Fatal(err)
	}
	if underlying.runRef != "run:001" || result.RunRef != "run:001" ||
		result.RunStatus != application.RunStatusSucceeded ||
		!result.SystemAsOf.Equal(time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)) ||
		result.SystemAsOf.Location() != time.UTC || len(result.Stages) != 1 {
		t.Fatalf("unexpected Run Stage projection: source=%+v result=%+v", underlying, result)
	}
	stage := result.Stages[0]
	if stage.RunRef != "run:001" || stage.StageRef != "stage:001" ||
		stage.StageCode != "quant.factor" || stage.Status != application.StageStatusSucceeded ||
		stage.OutputRef == nil || *stage.OutputRef != outputRef ||
		stage.QualitySummaryRef == nil || *stage.QualitySummaryRef != qualityRef {
		t.Fatalf("association fields were not projected: %+v", stage)
	}
	*stage.OutputRef = "mutated"
	*stage.QualitySummaryRef = "mutated"
	if outputRef != "output:001" || qualityRef != "quality:001" {
		t.Fatal("mutating the Bootstrap DTO changed the source Run result references")
	}
}

func TestStageOutputReaderExposesStableDTOAndPinsExpectedReferences(t *testing.T) {
	originalContent := []byte(`{"value":1}`)
	underlying := &recordingStageOutputAssociationReader{resource: application.StageOutputResource{
		Ref: "output_001", RunRef: "run_001", StageRef: "stage_001",
		AttemptRef: "attempt_001", Kind: "payload", Content: originalContent,
		CreatedAt: "2026-12-02T00:00:00.000000000Z",
	}}
	reader := stageOutputAssociationReader{next: underlying}
	expectation := StageOutputExpectation{
		StageCode: "quant.factor", OutputType: "factor", SchemaVersion: "1.0.0",
		SchemaRef: "schema://factor", QualitySummarySchemaRef: "schema://quality",
		ExpectedStageRef: "stage_001", ExpectedOutputRef: "output_001",
		ExpectedQualitySummaryRef: "quality_001",
		PayloadValidator:          func(json.RawMessage) error { return nil },
		QualitySummaryValidator:   func(json.RawMessage) error { return nil },
	}
	resource, err := reader.Read(context.Background(), "run_001", expectation)
	if err != nil {
		t.Fatal(err)
	}
	if underlying.runRef != "run_001" || underlying.expectation.ExpectedOutputRef != "output_001" ||
		underlying.expectation.ExpectedQualitySummaryRef != "quality_001" ||
		resource.Ref != "output_001" || resource.RunRef != "run_001" ||
		resource.StageRef != "stage_001" || string(resource.Content) != string(originalContent) {
		t.Fatalf("Stage Output adapter did not preserve the public association contract: resource=%+v expectation=%+v", resource, underlying.expectation)
	}
	resource.Content[0] = '['
	if string(underlying.resource.Content) != string(originalContent) {
		t.Fatal("mutating the public Stage Output DTO changed the persisted resource buffer")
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
		RunStageReader() RunStageReader
		PublishWorkflowSet(context.Context, *ModuleWorkflowSet) error
		DatabaseClock() DatabaseClock
		StageOutputReader() StageOutputAssociationReader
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
	if persistence.RunReader() != nil || persistence.RunStageReader() != nil ||
		persistence.PublishWorkflowSet(context.Background(), nil) == nil ||
		persistence.DatabaseClock() != nil ||
		persistence.StageOutputReader() != nil {
		t.Fatal("nil Persistence receiver must not expose non-nil capability views")
	}
}
