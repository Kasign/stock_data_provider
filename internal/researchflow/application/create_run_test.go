package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

type identityStub struct {
	caller, correlation string
	requestID           *string
}

func (s identityStub) AuthenticatedCallerRef(context.Context) (string, error) { return s.caller, nil }
func (s identityStub) OriginatingRequestID(context.Context) *string           { return s.requestID }
func (s identityStub) CorrelationID(context.Context) string                   { return s.correlation }

type inputPreparerStub struct {
	calls              int
	output             json.RawMessage
	err                error
	lastIdempotencyKey string
	lastSystemAsOf     time.Time
}

func (s *inputPreparerStub) PrepareCreateRunParameters(_ context.Context, systemAsOf time.Time, key, _, _ string, _ json.RawMessage) (json.RawMessage, error) {
	s.calls++
	s.lastIdempotencyKey = key
	s.lastSystemAsOf = systemAsOf
	return append(json.RawMessage(nil), s.output...), s.err
}

type clockStub struct{ now time.Time }

func (s clockStub) NowUTC(context.Context) (time.Time, error) { return s.now, nil }

type countingClockStub struct {
	now   time.Time
	calls int
}

func (s *countingClockStub) NowUTC(context.Context) (time.Time, error) {
	s.calls++
	return s.now, nil
}

type idsStub struct{ next int }

func (s *idsStub) NewRef(_ context.Context, kind string) (string, error) {
	s.next++
	return kind + "_ref_" + string(rune('0'+s.next)), nil
}

type templatesStub struct {
	value                   template.WorkflowTemplate
	calls                   int
	returnMismatchedVersion bool
}

func (s *templatesStub) Get(_ context.Context, ref, version string) (template.WorkflowTemplate, error) {
	s.calls++
	if ref != s.value.Ref || (version != s.value.Version && !s.returnMismatchedVersion) {
		return template.WorkflowTemplate{}, errors.New("not found")
	}
	return s.value, nil
}

type schemasStub struct{}

func (schemasStub) Validate(_ context.Context, ref string, _ json.RawMessage) (template.ParameterSchemaSnapshot, error) {
	return template.ParameterSchemaSnapshot{Ref: ref, Version: "1", Fingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}, nil
}

type applicabilityStub struct{}

func (applicabilityStub) Evaluate(_ context.Context, _ template.ApplicabilityRule, _ json.RawMessage) (bool, string, error) {
	return true, "", nil
}

type resourcePoliciesStub struct {
	snapshot resourcepolicy.Snapshot
	err      error
	calls    int
}

func (s *resourcePoliciesStub) Resolve(_ context.Context, ref string) (resourcepolicy.Snapshot, error) {
	s.calls++
	if s.err != nil {
		return resourcepolicy.Snapshot{}, s.err
	}
	if s.snapshot.PolicyRef == "" {
		s.snapshot = resourcepolicy.Snapshot{PolicyRef: ref, PolicyFingerprint: strings.Repeat("c", 64), AllowedProviderCodes: []string{"bocha", "tavily"}}
	}
	return s.snapshot, nil
}

func testReadModelResult(run domain.Run, stages []domain.Stage) CreateRunResult {
	result := CreateRunResult{
		Run: RunSnapshot{
			SchemaVersion: run.SchemaVersion, RunRef: run.Ref, Status: string(run.Status),
			Version: run.Version, SystemAsOf: run.SystemAsOf, DeadlineAt: run.DeadlineAt,
			TemplateRef: run.TemplateRef, TemplateVersion: run.TemplateVersion,
			TemplateFingerprint:  run.TemplateFingerprint,
			InputSnapshotRefs:    append([]string{}, run.InputSnapshotRefs...),
			ResultSummaryRef:     cloneString(run.ResultSummaryRef),
			OriginatingRequestID: cloneString(run.OriginatingRequestID),
			CorrelationID:        run.CorrelationID, TerminationReason: nil,
			CreatedAt: run.CreatedAt, StartedAt: run.StartedAt, FinishedAt: run.FinishedAt,
		},
		Stages: make([]StageSnapshot, 0, len(stages)),
	}
	for _, stage := range stages {
		result.Stages = append(result.Stages, StageSnapshot{
			SchemaVersion: "1.0.0", StageRef: stage.Ref, RunRef: stage.RunRef,
			StageCode: stage.Code, Status: string(stage.Status), Version: stage.Version,
			Required: stage.Required, DependencyStageRefs: append([]string{}, stage.Dependencies...),
			RetryPolicyRef: stage.RetryPolicyRef, RetryAt: stage.RetryAt,
			OutputRef: cloneString(stage.OutputRef), QualitySummaryRef: cloneString(stage.QualitySummaryRef),
			DiagnosticRefs: append([]string{}, stage.DiagnosticRefs...),
			ReasonCodes:    append([]string{}, stage.ReasonCodes...),
			CreatedAt:      stage.CreatedAt, StartedAt: stage.StartedAt, FinishedAt: stage.FinishedAt,
		})
	}
	return result
}

type repositoryStub struct {
	existing            *CreateRunResult
	existingFingerprint string
	created             *CreateRunRecord
	lookupCalls         int
}

func (s *repositoryStub) FindIdempotentRun(_ context.Context, _ IdempotencyScope) (CreateRunResult, string, bool, error) {
	s.lookupCalls++
	if s.existing == nil {
		return CreateRunResult{}, "", false, nil
	}
	return *s.existing, s.existingFingerprint, true, nil
}
func (s *repositoryStub) CreateRunAtomic(_ context.Context, record CreateRunRecord) (CreateRunResult, error) {
	s.created = &record
	return testReadModelResult(record.Run, record.Stages), nil
}

func validTemplate() template.WorkflowTemplate {
	retry := template.RetryPolicy{Ref: "retry-v1", MaxAttempts: 2, RetryableReasonCodes: []string{"provider_unavailable"}, Backoff: template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 10, MaxDelayMS: 100}}
	propagation := template.PropagationPolicy{OnDegraded: domain.PropagateAccept, OnSkipped: domain.PropagatePartial, OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail, OnBlocked: domain.PropagateFail}
	return template.WorkflowTemplate{Ref: "daily", Version: "1.0.0", ParameterSchemaRef: "daily-params-v1", OutputRegistryVersion: "outputs-v1", ResourcePolicyRef: "resource-v1", Stages: []template.StageDefinition{
		{Code: "quote", Required: true, Applicability: template.ApplicabilityRule{RuleRef: "always", RuleVersion: "1"}, Retry: retry, Propagation: propagation},
		{Code: "research", Required: false, Dependencies: []string{"quote"}, Applicability: template.ApplicabilityRule{RuleRef: "always", RuleVersion: "1"}, Retry: retry, Propagation: propagation},
	}}
}

func newService(t *testing.T, repo *repositoryStub, ids *idsStub, templateReader *templatesStub, now time.Time) (*CreateRunService, error) {
	t.Helper()
	return NewCreateRunService(identityStub{caller: "caller_1"}, clockStub{now}, 120*time.Minute, ids, templateReader, schemasStub{}, applicabilityStub{}, nil, &resourcePoliciesStub{}, repo)
}
func command(now time.Time) CreateRunCommand {
	return CreateRunCommand{SchemaVersion: "1.0.0", IdempotencyKey: "idem_1", TemplateRef: "daily", TemplateVersion: "1.0.0", InputSnapshotRefs: []string{"snapshot_1"}, Parameters: json.RawMessage("{}")}
}

func TestCreateRunRejectsInvalidSnapshotRefBeforeIdempotencyLookup(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	reader := &templatesStub{value: validTemplate()}
	service, err := newService(t, repo, &idsStub{}, reader, now)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(now)
	cmd.InputSnapshotRefs = []string{" snapshot_1"}
	_, err = service.CreateRun(context.Background(), cmd)
	if !errors.Is(err, domain.ErrInvalidCommand) || repo.lookupCalls != 0 || reader.calls != 0 {
		t.Fatalf("invalid snapshot ref must be rejected before idempotency lookup: err=%v lookups=%d template_calls=%d", err, repo.lookupCalls, reader.calls)
	}
}

func TestCreateRunResolvesAndPersistsRunStagesAndSnapshot(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	ids := &idsStub{}
	reader := &templatesStub{value: validTemplate()}
	service, err := newService(t, repo, ids, reader, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.CreateRun(context.Background(), command(now))
	if err != nil {
		t.Fatal(err)
	}
	if got.Run.Status != RunStatusCreated || got.Run.TemplateFingerprint == "" || len(got.Stages) != 2 {
		t.Fatalf("unexpected create result: %#v", got)
	}
	if repo.created == nil || repo.created.ResolvedTemplate.ParameterSchema.Fingerprint == "" || string(repo.created.Parameters) != "{}" {
		t.Fatal("resolved template and parameters must be persisted with run")
	}
	if got.Stages[1].DependencyStageRefs[0] != got.Stages[0].StageRef {
		t.Fatal("stage dependency must use generated stage ref")
	}
	if got.Stages[0].Status != StageStatusPending || got.Stages[0].Version != 1 || repo.created.Stages[0].AttemptNo != 0 {
		t.Fatal("new stages must be pending without an Attempt")
	}
}

func TestCreateRunReplaysBeforeTemplateLookup(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	cmd := command(now)
	fingerprint, err := domain.RequestFingerprint("caller_1", cmd.domainCommand())
	if err != nil {
		t.Fatal(err)
	}
	existing := CreateRunResult{Run: RunSnapshot{RunRef: "run_existing", Status: RunStatusCreated}}
	repo := &repositoryStub{existing: &existing, existingFingerprint: fingerprint}
	reader := &templatesStub{value: validTemplate()}
	ids := &idsStub{}
	clock := &countingClockStub{now: now}
	service, err := NewCreateRunService(
		identityStub{caller: "caller_1"}, clock, 30*time.Minute, ids,
		reader, schemasStub{}, applicabilityStub{}, nil, &resourcePoliciesStub{}, repo,
	)
	if err != nil {
		t.Fatal(err)
	}
	preparer := &inputPreparerStub{output: json.RawMessage(`{"prepared":true}`)}
	service.SetInputPreparer(preparer)
	got, err := service.CreateRun(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Replayed || got.Run.RunRef != "run_existing" || reader.calls != 0 || ids.next != 0 || clock.calls != 0 || preparer.calls != 0 {
		t.Fatalf("expected replay before template lookup, ID allocation or clock read: %#v, template_calls=%d, ids=%d, clock_calls=%d preparer_calls=%d", got, reader.calls, ids.next, clock.calls, preparer.calls)
	}
}

func TestCreateRunPreparesInputsAfterIdempotencyWithFrozenSystemAsOf(t *testing.T) {
	now := time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	clock := &countingClockStub{now: now}
	preparer := &inputPreparerStub{output: json.RawMessage(`{"prepared_news_ids":["news_1"]}`)}
	service, err := NewCreateRunService(
		identityStub{caller: "caller_1"}, clock, 30*time.Minute, &idsStub{},
		&templatesStub{value: validTemplate()}, schemasStub{}, applicabilityStub{}, nil,
		&resourcePoliciesStub{}, repo,
	)
	if err != nil {
		t.Fatal(err)
	}
	service.SetInputPreparer(preparer)
	if _, err := service.CreateRun(context.Background(), command(now)); err != nil {
		t.Fatal(err)
	}
	if preparer.calls != 1 || clock.calls != 2 || preparer.lastIdempotencyKey != "idem_1" ||
		!preparer.lastSystemAsOf.Equal(now) {
		t.Fatalf("preparer/clock/SystemAsOf = %d/%d/%s, want 1/2/%s",
			preparer.calls, clock.calls, preparer.lastSystemAsOf, now)
	}
	if repo.created == nil || string(repo.created.Parameters) != `{"prepared_news_ids":["news_1"]}` {
		t.Fatalf("prepared parameters were not frozen into Run: %#v", repo.created)
	}
}

func TestCreateRunKeepsRiskTradeDateSeparateFromRunResearchCutoff(t *testing.T) {
	createdAt := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	clock := &countingClockStub{now: createdAt}
	tmpl := validTemplate()
	tmpl.Ref = "report.research"
	reader := &templatesStub{value: tmpl}
	preparer := &inputPreparerStub{output: json.RawMessage(`{"prepared":true}`)}
	service, err := NewCreateRunService(
		identityStub{caller: "caller_1"}, clock, 30*time.Minute, &idsStub{},
		reader, schemasStub{}, applicabilityStub{}, nil, &resourcePoliciesStub{}, repo,
	)
	if err != nil {
		t.Fatal(err)
	}
	service.SetInputPreparer(preparer)
	cmd := command(createdAt)
	cmd.TemplateRef = "report.research"
	cmd.Parameters = json.RawMessage(`{"stages":{"quant.risk":{"trade_date":"2026-12-14"}}}`)
	got, err := service.CreateRun(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if !preparer.lastSystemAsOf.Equal(createdAt) || !got.Run.SystemAsOf.Equal(createdAt) {
		t.Fatalf("Risk trade_date must not override Run cutoff: preparer/Run SystemAsOf = %s/%s, want %s",
			preparer.lastSystemAsOf, got.Run.SystemAsOf, createdAt)
	}
	if !got.Run.CreatedAt.Equal(createdAt) || clock.calls != 2 {
		t.Fatalf("CreatedAt/clock calls = %s/%d, want %s/2", got.Run.CreatedAt, clock.calls, createdAt)
	}
}

func TestCreateRunRejectsIdempotencyConflictBeforeTemplateLookup(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	existing := CreateRunResult{Run: RunSnapshot{RunRef: "run_existing"}}
	repo := &repositoryStub{existing: &existing, existingFingerprint: "different"}
	reader := &templatesStub{value: validTemplate()}
	service, err := newService(t, repo, &idsStub{}, reader, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateRun(context.Background(), command(now))
	if !errors.Is(err, domain.ErrIdempotencyConflict) || reader.calls != 0 {
		t.Fatalf("expected conflict before template lookup, got %v", err)
	}
}

func TestCreateRunFailsClosedForTemplateVersionMismatch(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	tmpl := validTemplate()
	tmpl.Version = "2.0.0"
	repo := &repositoryStub{}
	reader := &templatesStub{value: tmpl, returnMismatchedVersion: true}
	service, err := newService(t, repo, &idsStub{}, reader, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateRun(context.Background(), command(now))
	if !errors.Is(err, ErrTemplateVersionMismatch) || repo.created != nil {
		t.Fatalf("mismatched template must not persist: %v", err)
	}
}

func TestCreateRunOverridesUntrustedTracingFields(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	requestID := "trusted-request"
	repo := &repositoryStub{}
	reader := &templatesStub{value: validTemplate()}
	service, err := NewCreateRunService(identityStub{caller: "caller_1", requestID: &requestID, correlation: "trusted-correlation"}, clockStub{now}, 30*time.Minute, &idsStub{}, reader, schemasStub{}, applicabilityStub{}, nil, &resourcePoliciesStub{}, repo)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(now)
	got, err := service.CreateRun(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if got.Run.CorrelationID != "trusted-correlation" || got.Run.OriginatingRequestID == nil || *got.Run.OriginatingRequestID != "trusted-request" {
		t.Fatalf("trusted request metadata not injected: %#v", got.Run)
	}
}

func TestCreateRunPersistsCompleteResolvedExecutionPolicy(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	tmpl := validTemplate()
	tmpl.AllowEmptyInputs = true
	tmpl.OutputRegistryVersion = "outputs-v3"
	tmpl.ResourcePolicyRef = "resource-v4"
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: tmpl}, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateRun(context.Background(), command(now))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := repo.created.ResolvedTemplate
	if !snapshot.AllowEmptyInputs || snapshot.OutputRegistryVersion != "outputs-v3" || snapshot.ResourcePolicyRef != "resource-v4" {
		t.Fatalf("repository record does not contain complete resolved template semantics: %#v", snapshot)
	}
}

func TestCreateRunPersistsCanonicalParameterAndSnapshotCollections(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	cmd := command(now)
	cmd.InputSnapshotRefs = []string{"snapshot_b", "snapshot_a"}
	cmd.Parameters = json.RawMessage(`{"z":2,"a":1}`)
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: validTemplate()}, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateRun(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if got := repo.created.Run.InputSnapshotRefs; len(got) != 2 || got[0] != "snapshot_a" || got[1] != "snapshot_b" {
		t.Fatalf("input snapshot refs are not canonical set order: %#v", got)
	}
	if cmd.InputSnapshotRefs[0] != "snapshot_b" || cmd.InputSnapshotRefs[1] != "snapshot_a" {
		t.Fatal("CreateRun mutated caller-owned input snapshot slice")
	}
	if got := string(repo.created.Parameters); got != `{"a":1,"z":2}` {
		t.Fatalf("parameters snapshot is not JCS canonical: %s", got)
	}
}

type selectiveApplicabilityStub map[string]bool

func (s selectiveApplicabilityStub) Evaluate(_ context.Context, rule template.ApplicabilityRule, _ json.RawMessage) (bool, string, error) {
	if s[rule.RuleRef] {
		return true, "", nil
	}
	return false, "not_applicable", nil
}

func TestCreateRunPersistsOptionalNonApplicableStageAsSkipped(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	tmpl := validTemplate()
	tmpl.Stages[0].Applicability.RuleRef = "always"
	tmpl.Stages[1].Applicability.RuleRef = "optional-research"
	repo := &repositoryStub{}
	reader := &templatesStub{value: tmpl}
	service, err := NewCreateRunService(identityStub{caller: "caller_1"}, clockStub{now}, 30*time.Minute, &idsStub{}, reader, schemasStub{}, selectiveApplicabilityStub{"always": true}, nil, &resourcePoliciesStub{}, repo)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.CreateRun(context.Background(), command(now))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stages) != 2 {
		t.Fatalf("expected required and optional Stage rows, got %#v", got.Stages)
	}
	var optional *StageSnapshot
	for i := range got.Stages {
		if got.Stages[i].StageCode == "research" {
			optional = &got.Stages[i]
			break
		}
	}
	if optional == nil {
		t.Fatal("optional non-applicable Stage row was not persisted")
	}
	if optional.Status != StageStatusSkipped || optional.Version != 1 || optional.FinishedAt != nil {
		t.Fatalf("CreateRun must leave skipped Stage finish time to Storage's database clock: %#v", optional)
	}
	if len(optional.ReasonCodes) != 1 || optional.ReasonCodes[0] != "not_applicable" || len(optional.DependencyStageRefs) != 0 || repo.created.Stages[1].AttemptNo != 0 {
		t.Fatalf("unexpected optional skipped Stage details: %#v", optional)
	}
	if len(repo.created.Run.ExcludedStages) != 0 {
		t.Fatalf("optional skipped Stage must not be written to excluded_stages: %#v", repo.created.Run.ExcludedStages)
	}
}

func TestCreateRunFailsClosedWhenResourcePolicyCannotResolve(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	reader := &templatesStub{value: validTemplate()}
	resolver := &resourcePoliciesStub{err: errors.New("no configured providers")}
	service, err := NewCreateRunService(identityStub{caller: "caller_1"}, clockStub{now}, 30*time.Minute, &idsStub{}, reader, schemasStub{}, applicabilityStub{}, nil, resolver, repo)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateRun(context.Background(), command(now))
	if err == nil || repo.created != nil {
		t.Fatalf("CreateRun must fail closed without a resolved resource policy: err=%v record=%#v", err, repo.created)
	}
}

func TestCreateRunGeneratesCurrentPITAndAbsoluteDeadlineFromDatabaseClock(t *testing.T) {
	now := time.Date(2026, 11, 17, 9, 30, 0, 0, time.UTC)
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: validTemplate()}, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.CreateRun(context.Background(), command(now))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Run.SystemAsOf.Equal(now) {
		t.Fatalf("system_as_of = %s, want %s", got.Run.SystemAsOf, now)
	}
	wantDeadline := now.Add(120 * time.Minute)
	if !got.Run.DeadlineAt.Equal(wantDeadline) {
		t.Fatalf("deadline_at = %s, want %s", got.Run.DeadlineAt, wantDeadline)
	}
}

func perStageTemplate() template.WorkflowTemplate {
	tmpl := validTemplate()
	tmpl.ParameterScope = template.ParameterScopePerStage
	return tmpl
}

func TestCreateRunPerStageAcceptsCompleteBinding(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: perStageTemplate()}, now)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(now)
	cmd.Parameters = json.RawMessage(`{"stages":{"quote":{"symbol":"AAA"},"research":{"symbol":"BBB"}}}`)
	got, err := service.CreateRun(context.Background(), cmd)
	if err != nil {
		t.Fatalf("complete per-Stage binding must be accepted: %v", err)
	}
	if len(got.Stages) != 2 {
		t.Fatalf("expected both executable Stages, got %d", len(got.Stages))
	}
	if repo.created == nil || repo.created.ResolvedTemplate.ParameterScope != template.ParameterScopePerStage {
		t.Fatal("resolved template must persist the per-Stage scope for Worker dispatch")
	}
}

func TestCreateRunPerStageRejectsMissingExecutableStage(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: perStageTemplate()}, now)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(now)
	cmd.Parameters = json.RawMessage(`{"stages":{"quote":{"symbol":"AAA"}}}`)
	_, err = service.CreateRun(context.Background(), cmd)
	if !errors.Is(err, domain.ErrInvalidCommand) || !strings.Contains(err.Error(), "research") {
		t.Fatalf("missing executable Stage must be rejected naming its code: %v", err)
	}
	if repo.created != nil {
		t.Fatal("invalid per-Stage binding must not persist a Run")
	}
}

func TestCreateRunPerStageRejectsUnknownStage(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: perStageTemplate()}, now)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(now)
	cmd.Parameters = json.RawMessage(`{"stages":{"quote":{"symbol":"AAA"},"research":{"symbol":"BBB"},"ghost":{"x":1}}}`)
	_, err = service.CreateRun(context.Background(), cmd)
	if !errors.Is(err, domain.ErrInvalidCommand) || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("undeclared Stage subtree must be rejected naming its code: %v", err)
	}
	if repo.created != nil {
		t.Fatal("invalid per-Stage binding must not persist a Run")
	}
}

func TestCreateRunTemplateScopeIgnoresPerStageBindingCheck(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: validTemplate()}, now)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(now)
	cmd.Parameters = json.RawMessage(`{"stages":{"quote":{"symbol":"AAA"}}}`)
	if _, err := service.CreateRun(context.Background(), cmd); err != nil {
		t.Fatalf("template scope must not apply the per-Stage binding check: %v", err)
	}
}

func TestCreateRunRefusesCompleteReportTemplateWithoutProjection(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	value := validTemplate()
	value.OutputKind = template.OutputKindCompleteReport
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: value}, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.CreateRun(context.Background(), command(now))
	if !errors.Is(err, ErrReportProjectionUnavailable) || !errors.Is(err, domain.ErrInvalidCommand) {
		t.Fatalf("complete report template must be refused at admission, got %v", err)
	}
	if repo.created != nil {
		t.Fatalf("refused admission must not persist a Run: %+v", repo)
	}

	service.EnableCompleteReportProjection()
	if _, err := service.CreateRun(context.Background(), command(now)); err != nil {
		t.Fatalf("complete report template must be admitted once projection is available: %v", err)
	}
	if repo.created == nil || repo.created.ResolvedTemplate.OutputKind != template.OutputKindCompleteReport {
		t.Fatalf("admitted Run must persist the declared output kind: %+v", repo.created)
	}
}

func TestCreateRunAdmitsSummaryTemplateWithoutProjection(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: validTemplate()}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateRun(context.Background(), command(now)); err != nil {
		t.Fatalf("summary-only template must always be admitted: %v", err)
	}
	if repo.created == nil || repo.created.ResolvedTemplate.OutputKind != "" {
		t.Fatalf("summary-only Run must not carry an output kind: %+v", repo.created)
	}
}

func TestCreateRunPersistsOnlyRemainingRequestDeadlineBudget(t *testing.T) {
	requestDeadline := time.Now().Add(10 * time.Minute)
	databaseNow := time.Now().UTC()
	repo := &repositoryStub{}
	service, err := NewCreateRunService(
		identityStub{caller: "caller_1"},
		clockStub{databaseNow},
		120*time.Minute,
		&idsStub{},
		&templatesStub{value: validTemplate()},
		schemasStub{},
		applicabilityStub{},
		nil,
		&resourcePoliciesStub{},
		repo,
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), requestDeadline)
	defer cancel()
	ctx = WithRunDeadline(ctx, requestDeadline)
	got, err := service.CreateRun(ctx, command(databaseNow))
	if err != nil {
		t.Fatal(err)
	}
	remaining := time.Until(requestDeadline)
	want := databaseNow.Add(remaining)
	if delta := got.Run.DeadlineAt.Sub(want); delta < -time.Second || delta > time.Second {
		t.Fatalf("persisted Run Deadline = %s, want remaining request budget %s (delta %s)", got.Run.DeadlineAt, want, delta)
	}
}

func TestCreateRunIgnoresUnrelatedContextDeadline(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: validTemplate()}, now)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(90*time.Second))
	defer cancel()
	got, err := service.CreateRun(ctx, command(now))
	if err != nil {
		t.Fatal(err)
	}
	if want := now.Add(120 * time.Minute); !got.Run.DeadlineAt.Equal(want) {
		t.Fatalf("unrelated context deadline changed Run budget: got %s, want %s", got.Run.DeadlineAt, want)
	}
}

func TestCreateRunUsesDatabaseClockAsResearchCutoffAndKeepsCreationClockSeparate(t *testing.T) {
	createdAt := time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC)
	tmpl := validTemplate()
	tmpl.Ref = "report.research"
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: tmpl}, createdAt)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(createdAt)
	cmd.TemplateRef = tmpl.Ref
	cmd.Parameters = json.RawMessage(`{"stages":{"quant.risk":{"trade_date":"2026-12-11"}}}`)
	got, err := service.CreateRun(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	wantAsOf := createdAt
	if !got.Run.SystemAsOf.Equal(wantAsOf) {
		t.Fatalf("system_as_of = %s, want historical cutoff %s", got.Run.SystemAsOf, wantAsOf)
	}
	if !got.Run.CreatedAt.Equal(createdAt) {
		t.Fatalf("created_at = %s, want actual creation time %s", got.Run.CreatedAt, createdAt)
	}
	if wantDeadline := createdAt.Add(120 * time.Minute); !got.Run.DeadlineAt.Equal(wantDeadline) {
		t.Fatalf("deadline_at = %s, want creation-time deadline %s", got.Run.DeadlineAt, wantDeadline)
	}
}

func TestCreateRunDoesNotAdvanceResearchCutoffToRiskTradeDate(t *testing.T) {
	createdAt := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	tmpl := validTemplate()
	tmpl.Ref = "report.research"
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: tmpl}, createdAt)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(createdAt)
	cmd.TemplateRef = tmpl.Ref
	cmd.Parameters = json.RawMessage(`{"stages":{"quant.risk":{"trade_date":"2026-12-11"}}}`)
	got, err := service.CreateRun(context.Background(), cmd)
	if err != nil {
		t.Fatalf("Risk trade_date must not replace the database research cutoff: %v", err)
	}
	if !got.Run.SystemAsOf.Equal(createdAt) {
		t.Fatalf("system_as_of = %s, want database clock %s", got.Run.SystemAsOf, createdAt)
	}
	if repo.created == nil {
		t.Fatal("Run with a valid database research cutoff should be persisted")
	}
}

func TestCreateRunUsesHistoricalCutoffForQuantResearchTemplate(t *testing.T) {
	createdAt := time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC)
	tmpl := validTemplate()
	tmpl.Ref = "quant.research"
	repo := &repositoryStub{}
	service, err := newService(t, repo, &idsStub{}, &templatesStub{value: tmpl}, createdAt)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command(createdAt)
	cmd.TemplateRef = tmpl.Ref
	cmd.Parameters = json.RawMessage(`{"stages":{"quant.risk":{"trade_date":"2026-12-11"}}}`)
	got, err := service.CreateRun(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	want := createdAt
	if !got.Run.SystemAsOf.Equal(want) {
		t.Fatalf("quant.research system_as_of = %s, want %s", got.Run.SystemAsOf, want)
	}
}
