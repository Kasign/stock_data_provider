package bootstrap

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestRuntimeLaunchTaskBoundsAndDeduplicatesWork(t *testing.T) {
	component := &Runtime{
		taskSlots: make(chan struct{}, 2),
		inFlight:  make(map[string]struct{}),
	}
	ctx := context.Background()
	started := make(chan struct{}, 2)
	release := make(chan struct{})

	if !component.launchTask(ctx, "run:one", func() {
		started <- struct{}{}
		<-release
	}) {
		t.Fatal("first task was not launched")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first task did not start")
	}
	if component.launchTask(ctx, "run:one", func() {}) {
		t.Fatal("duplicate task key was launched while a slot was available")
	}
	if !component.launchTask(ctx, "run:two", func() {
		started <- struct{}{}
		<-release
	}) {
		t.Fatal("second task within the local concurrency bound was not launched")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("second task did not start")
	}
	if component.launchTask(ctx, "run:three", func() {}) {
		t.Fatal("task beyond local concurrency bound was launched")
	}

	close(release)
	done := make(chan struct{})
	go func() {
		component.tasks.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("launched task did not finish")
	}
	if !component.launchTask(ctx, "run:two", func() {}) {
		t.Fatal("available local slot was not reused")
	}
	component.tasks.Wait()
}

func TestRuntimeLaunchTaskRejectsCancelledContext(t *testing.T) {
	component := &Runtime{
		taskSlots: make(chan struct{}, 1),
		inFlight:  make(map[string]struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if component.launchTask(ctx, "run:one", func() {}) {
		t.Fatal("task was launched with a cancelled context")
	}
	if len(component.taskSlots) != 0 {
		t.Fatal("cancelled task consumed a local worker slot")
	}
}

func TestNewRuntimeRejectsIncompleteDependencies(t *testing.T) {
	if _, err := NewRuntime(context.Background(), RuntimeDependencies{}, RuntimeConfig{}); err == nil {
		t.Fatal("runtime accepted incomplete dependencies")
	}
}

type templateRegistryFake struct {
	value template.WorkflowTemplate
	err   error
}

func (f templateRegistryFake) Get(context.Context, string, string) (template.WorkflowTemplate, error) {
	return f.value, f.err
}

type runtimeProjectorTestFake struct{}

func (runtimeProjectorTestFake) ProjectRunResult(context.Context, application.RunResultProjectionRequest) (*application.RunResultProjection, error) {
	return nil, nil
}

func TestValidateRuntimeProjectorRequiresProjectorForCompleteReportTemplates(t *testing.T) {
	completeReportSet := &ModuleWorkflowSet{templates: []template.WorkflowTemplate{{
		Ref: "report.research", Version: "1.0.0", OutputKind: template.OutputKindCompleteReport,
	}}}
	if err := validateRuntimeProjector(completeReportSet, nil); err == nil {
		t.Fatal("complete-report template must not start without a RunResult projector")
	}
	if err := validateRuntimeProjector(completeReportSet, runtimeProjectorTestFake{}); err != nil {
		t.Fatalf("configured complete-report projector was rejected: %v", err)
	}

	summaryOnlySet := &ModuleWorkflowSet{templates: []template.WorkflowTemplate{{
		Ref: "quant.research", Version: "3.0.0", OutputKind: template.OutputKindSummaryOnly,
	}}}
	if err := validateRuntimeProjector(summaryOnlySet, nil); err != nil {
		t.Fatalf("summary-only templates must not require a RunResult projector: %v", err)
	}
}

func TestTemplateOutputKindReaderNormalizesAndFailsClosed(t *testing.T) {
	ctx := context.Background()
	reader := templateOutputKindReader{templates: templateRegistryFake{value: template.WorkflowTemplate{
		Ref: "report.research", Version: "1.0.0", OutputKind: template.OutputKindCompleteReport,
	}}}
	kind, err := reader.OutputKind(ctx, "report.research", "1.0.0")
	if err != nil || kind != template.OutputKindCompleteReport {
		t.Fatalf("kind = %q, err = %v", kind, err)
	}

	legacy := templateOutputKindReader{templates: templateRegistryFake{value: template.WorkflowTemplate{
		Ref: "quant.research", Version: "2.0.0",
	}}}
	if kind, err := legacy.OutputKind(ctx, "quant.research", "2.0.0"); err != nil || kind != template.OutputKindSummaryOnly {
		t.Fatalf("legacy template kind = %q, err = %v; the zero value must normalize to summary_only", kind, err)
	}

	mismatched := templateOutputKindReader{templates: templateRegistryFake{value: template.WorkflowTemplate{
		Ref: "quant.research", Version: "2.1.0",
	}}}
	if _, err := mismatched.OutputKind(ctx, "quant.research", "2.0.0"); err == nil {
		t.Fatal("a registry row that does not match the requested version must fail closed")
	}

	unconfigured := templateOutputKindReader{}
	if _, err := unconfigured.OutputKind(ctx, "report.research", "1.0.0"); err == nil {
		t.Fatal("a missing template registry must fail closed")
	}

	storeErr := templateOutputKindReader{templates: templateRegistryFake{err: errors.New("template not found")}}
	if _, err := storeErr.OutputKind(ctx, "report.research", "1.0.0"); err == nil {
		t.Fatal("a template read error must fail closed")
	}
}


type runtimeFinalizationRouterStoreFake struct {
	snapshot application.DeadlineFinalizationSnapshot
}

func (f runtimeFinalizationRouterStoreFake) LoadRunFinalizationSnapshot(context.Context, string) (application.DeadlineFinalizationSnapshot, error) {
	return f.snapshot, nil
}

type runtimeBlockingNormalFinalizerFake struct {
	started chan struct{}
	release chan struct{}
	run     domain.Run
}

func (f *runtimeBlockingNormalFinalizerFake) Finalize(context.Context, string) (application.RunFinalizationResult, error) {
	f.started <- struct{}{}
	<-f.release
	return application.RunFinalizationResult{Run: f.run}, nil
}

type runtimeDeadlineFinalizerFake struct{}

func (runtimeDeadlineFinalizerFake) Finalize(context.Context, string) (application.DeadlineFinalizationResult, error) {
	return application.DeadlineFinalizationResult{}, nil
}

type runtimeCancellationFinalizerFake struct{}

func (runtimeCancellationFinalizerFake) Finalize(context.Context, string) (application.CancellationFinalizationResult, error) {
	return application.CancellationFinalizationResult{}, nil
}

type runtimeFinalizableReaderFake struct{}

func (runtimeFinalizableReaderFake) ListFinalizableRunRefs(_ context.Context, after string, _ int) ([]string, error) {
	if after != "" {
		return nil, nil
	}
	return []string{"run-finalize"}, nil
}

func TestRuntimeFinalizationDoesNotBlockScanLoopAndDeduplicates(t *testing.T) {
	run := domain.Run{Ref: "run-finalize", Version: 1, Status: domain.RunRunning}
	normal := &runtimeBlockingNormalFinalizerFake{
		started: make(chan struct{}, 2),
		release: make(chan struct{}, 2),
		run:     run,
	}
	coordinator, err := application.NewRunFinalizationCoordinator(
		runtimeFinalizationRouterStoreFake{snapshot: application.DeadlineFinalizationSnapshot{Run: run}},
		normal, runtimeDeadlineFinalizerFake{}, runtimeCancellationFinalizerFake{},
	)
	if err != nil {
		t.Fatal(err)
	}
	candidates, err := application.NewRunFinalizationCandidateScanner(runtimeFinalizableReaderFake{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	component := &Runtime{
		finalizationCandidates: candidates,
		finalizer:              coordinator,
		taskSlots:              make(chan struct{}, 2),
		inFlight:               make(map[string]struct{}),
	}
	ctx := context.Background()

	scanDone := make(chan struct{})
	go func() {
		component.scanFinalizableRuns(ctx)
		close(scanDone)
	}()
	select {
	case <-scanDone:
	case <-time.After(time.Second):
		t.Fatal("slow Run finalization blocked the Runtime scan loop")
	}
	select {
	case <-normal.started:
	case <-time.After(time.Second):
		t.Fatal("Run finalization was not launched as a background task")
	}

	component.scanFinalizableRuns(ctx)
	select {
	case <-normal.started:
		t.Fatal("the same Run finalization was launched twice while in flight")
	default:
	}

	normal.release <- struct{}{}
	component.tasks.Wait()

	component.scanFinalizableRuns(ctx)
	select {
	case <-normal.started:
	case <-time.After(time.Second):
		t.Fatal("a still-finalizable Run was not retried on a later scan")
	}
	normal.release <- struct{}{}
	component.tasks.Wait()
}
