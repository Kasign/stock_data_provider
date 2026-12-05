package publicdto

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

func TestRunDTOUsesPublicNamesAndExplicitNulls(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	got := RunFromApplication(application.RunSnapshot{RunRef: "run_1", SchemaVersion: "1.0.0", Status: string(domain.RunCreated), SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "daily", TemplateVersion: "1", CreatedAt: now})
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"run_ref", "result_summary_ref", "originating_request_id", "termination_reason", "started_at", "finished_at"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("public field %q missing", key)
		}
	}
	if fields["result_summary_ref"] != nil || fields["started_at"] != nil {
		t.Fatalf("nullable fields must be explicit nulls: %s", raw)
	}
	if _, ok := fields["ref"]; ok {
		t.Fatal("domain field name leaked into public DTO")
	}
}

func TestStageAndAttemptDTOUseStablePublicFieldNames(t *testing.T) {
	stage := StageFromApplication(application.StageSnapshot{StageRef: "stage_1", RunRef: "run_1", StageCode: "quote", Status: string(domain.StageReady)})
	attempt := AttemptFromDomain(domain.Attempt{Ref: "attempt_1", StageRef: "stage_1", Number: 1, Status: domain.AttemptRunning}, "1.0.0")
	sraw, _ := json.Marshal(stage)
	araw, _ := json.Marshal(attempt)
	var s, a map[string]any
	_ = json.Unmarshal(sraw, &s)
	_ = json.Unmarshal(araw, &a)
	if s["stage_ref"] != "stage_1" || s["dependency_stage_refs"] == nil || s["attempt_no"] != nil || s["diagnostic_refs"] == nil {
		t.Fatalf("unexpected Stage DTO: %s", sraw)
	}
	if a["attempt_ref"] != "attempt_1" || a["attempt_no"] != float64(1) || a["lease_owner"] != nil {
		t.Fatalf("unexpected Attempt DTO: %s", araw)
	}
}

func TestPublicDTOSchemaGoldens(t *testing.T) {
	cases := []struct{ schema, golden string }{
		{"run-1.0.0.schema.json", "run-created-1.0.0.golden.json"},
		{"run-1.0.0.schema.json", "run-partial-1.0.0.golden.json"},
		{"run-1.0.0.schema.json", "run-failed-1.0.0.golden.json"},
		{"run-1.0.0.schema.json", "run-cancelled-1.0.0.golden.json"},
		{"result-summary-1.0.0.schema.json", "result-summary-partial-1.0.0.golden.json"},
		{"stage-1.0.0.schema.json", "stage-ready-1.0.0.golden.json"},
		{"stage-1.0.0.schema.json", "stage-skipped-1.0.0.golden.json"},
		{"stage-1.0.0.schema.json", "stage-degraded-1.0.0.golden.json"},
		{"stage-1.0.0.schema.json", "stage-failed-1.0.0.golden.json"},
		{"attempt-1.0.0.schema.json", "attempt-running-1.0.0.golden.json"},
		{"attempt-1.0.0.schema.json", "attempt-failed-1.0.0.golden.json"},
		{"run-result-1.0.0.schema.json", "run-result-1.0.0.golden.json"},
		{"run-result-2.0.0.schema.json", "run-result-2.0.0.golden.json"},
		{"run-1.1.0.schema.json", "run-created-1.1.0.golden.json"},
		{"run-1.1.0.schema.json", "run-partial-with-result-1.1.0.golden.json"},
		{"run-1.1.0.schema.json", "run-cancelled-1.1.0.golden.json"},
	}
	for _, tc := range cases {
		t.Run(tc.golden, func(t *testing.T) {
			schemaBytes, err := os.ReadFile(filepath.Join("../../../doc/researchflow/schema", tc.schema))
			if err != nil {
				t.Fatal(err)
			}
			goldenBytes, err := os.ReadFile(filepath.Join("../../../doc/researchflow/golden", tc.golden))
			if err != nil {
				t.Fatal(err)
			}
			compiler := jsonschema.NewCompiler()
			compiler.Draft = jsonschema.Draft2020
			compiler.AssertFormat = true
			const schemaURL = "https://researchflow.invalid/schema/golden-test"
			if err := compiler.AddResource(schemaURL, bytes.NewReader(schemaBytes)); err != nil {
				t.Fatal(err)
			}
			schema, err := compiler.Compile(schemaURL)
			if err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(bytes.NewReader(goldenBytes))
			decoder.UseNumber()
			var instance any
			if err := decoder.Decode(&instance); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(instance); err != nil {
				t.Fatalf("golden rejected by public schema: %v", err)
			}
			var object map[string]any
			if err := json.Unmarshal(goldenBytes, &object); err != nil {
				t.Fatal(err)
			}
			object["unexpected_public_field"] = true
			if err := schema.Validate(object); err == nil {
				t.Fatal("schema accepted an undeclared public field")
			}
		})
	}
}

func TestRunDTOClonesNestedResultSummaryAndNormalizesCollections(t *testing.T) {
	summary := applicationRunSummaryForTest()
	got := ResultSummaryFromApplication(summary)
	if got == nil || got.StageOutcomes["quote"] != "degraded" || got.RiskGateDecisions["risk"] != "unknown" {
		t.Fatalf("result summary mapping lost values: %#v", got)
	}
	if got.ExcludedStages == nil || got.MissingStageCodes == nil || got.ReasonCodes == nil {
		t.Fatalf("public collections must be arrays, not null: %#v", got)
	}
	got.StageOutcomes["quote"] = "failed"
	if summary.StageOutcomes["quote"] != "degraded" {
		t.Fatal("DTO mapping must not share mutable map with Application read model")
	}
}

func TestApplicationProjectionsValidateAgainstTheirPublicSchemas(t *testing.T) {
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	run := RunFromApplication(application.RunSnapshot{
		RunRef: "run_schema", SchemaVersion: "1.0.0", Status: string(domain.RunPartial), Version: 2,
		SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "daily", TemplateVersion: "1.0.0",
		TemplateFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		InputSnapshotRefs:   []string{"snapshot_1"}, CorrelationID: "corr_1", CreatedAt: now,
		StartedAt: &now, FinishedAt: timePointer(now.Add(time.Minute)),
		ResultSummaryRef: stringPointer("summary_1"),
	})
	stage := StageFromApplication(application.StageSnapshot{
		SchemaVersion: "1.0.0", StageRef: "stage_schema", RunRef: "run_schema", StageCode: "quote", Status: string(domain.StageDegraded), Version: 2,
		Required: false, DependencyStageRefs: []string{}, RetryPolicyRef: "retry_v1", AttemptNo: 1,
		QualitySummaryRef: stringPointer("quality_1"), DiagnosticRefs: []string{"diagnostic_1"},
		ReasonCodes: []string{"source_partial"}, CreatedAt: now, StartedAt: &now, FinishedAt: timePointer(now.Add(time.Second)),
	})
	attempt := AttemptFromDomain(domain.Attempt{
		Ref: "attempt_schema", StageRef: "stage_schema", Number: 1, Status: domain.AttemptFailed,
		LeaseOwner: "worker_1", FencingToken: 1, StartedAt: now, FinishedAt: timePointer(now.Add(time.Second)),
		FaultRef: stringPointer("fault_1"),
	}, "1.0.0")

	assertDTO := func(name, schemaPath string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("%s marshal: %v", name, err)
		}
		schemaBytes, err := os.ReadFile(filepath.Join("../../../doc/researchflow/schema", schemaPath))
		if err != nil {
			t.Fatal(err)
		}
		compiler := jsonschema.NewCompiler()
		compiler.Draft = jsonschema.Draft2020
		compiler.AssertFormat = true
		const schemaURL = "https://researchflow.invalid/schema/runtime-test"
		if err := compiler.AddResource(schemaURL, bytes.NewReader(schemaBytes)); err != nil {
			t.Fatal(err)
		}
		compiled, err := compiler.Compile(schemaURL)
		if err != nil {
			t.Fatal(err)
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var instance any
		if err := decoder.Decode(&instance); err != nil {
			t.Fatal(err)
		}
		if err := compiled.Validate(instance); err != nil {
			t.Fatalf("%s DTO violates public schema: %v; json=%s", name, err, raw)
		}
	}
	assertDTO("Run", "run-1.0.0.schema.json", run)
	assertDTO("ResultSummary", "result-summary-1.0.0.schema.json", ResultSummaryFromApplication(applicationRunSummaryForTest()))
	assertDTO("Stage", "stage-1.0.0.schema.json", stage)
	skippedStage := StageFromApplication(application.StageSnapshot{
		SchemaVersion: "1.0.0", StageRef: "stage_optional", RunRef: "run_schema", StageCode: "optional_news", Status: string(domain.StageSkipped), Version: 1,
		Required: false, DependencyStageRefs: []string{}, RetryPolicyRef: "retry_optional_v1", ReasonCodes: []string{"not_applicable"},
		CreatedAt: now, FinishedAt: timePointer(now),
	})
	assertDTO("SkippedStage", "stage-1.0.0.schema.json", skippedStage)
	assertDTO("Attempt", "attempt-1.0.0.schema.json", attempt)
}

func TestPublicDTOTimeFieldsAreCanonicalUTC(t *testing.T) {
	local := time.Date(2026, 11, 18, 18, 0, 0, 123456789, time.FixedZone("UTC+8", 8*60*60))
	utc := local.UTC()
	started := local.Add(time.Minute)
	finished := local.Add(2 * time.Minute)
	retryAt := local.Add(3 * time.Minute)
	leaseUntil := local.Add(4 * time.Minute)

	run := RunFromApplication(application.RunSnapshot{
		SystemAsOf: local, DeadlineAt: local.Add(time.Hour), CreatedAt: local,
		StartedAt: &started, FinishedAt: &finished,
	})
	stage := StageFromApplication(application.StageSnapshot{
		RetryAt: &retryAt, CreatedAt: local, StartedAt: &started, FinishedAt: &finished,
	})
	attempt := AttemptFromDomain(domain.Attempt{
		LeaseExpiresAt: &leaseUntil, StartedAt: local, FinishedAt: &finished,
	}, "1.0.0")

	assertUTC := func(name string, value any, fields ...string) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("%s marshal: %v", name, err)
		}
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatalf("%s unmarshal: %v", name, err)
		}
		for _, field := range fields {
			got, ok := object[field].(string)
			if !ok || !strings.HasSuffix(got, "Z") {
				t.Errorf("%s.%s must be serialized with UTC Z, got %#v (json=%s)", name, field, object[field], raw)
			}
		}
	}
	assertUTC("Run", run, "system_as_of", "deadline_at", "created_at", "started_at", "finished_at")
	assertUTC("Stage", stage, "retry_at", "created_at", "started_at", "finished_at")
	assertUTC("Attempt", attempt, "lease_expires_at", "started_at", "finished_at")
	if !run.SystemAsOf.Equal(utc) || run.SystemAsOf.Location() != time.UTC {
		t.Fatalf("Run DTO time must be normalized to UTC: %#v", run.SystemAsOf)
	}
}

func TestAttemptDTOClonesNullableTimePointers(t *testing.T) {
	finished := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	got := AttemptFromDomain(domain.Attempt{FinishedAt: &finished}, "1.0.0")
	*got.FinishedAt = got.FinishedAt.Add(time.Hour)
	if !finished.Equal(time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)) {
		t.Fatal("DTO must not share nullable time pointer with domain")
	}
}

func timePointer(v time.Time) *time.Time { return &v }

func applicationRunSummaryForTest() *application.ResultSummarySnapshot {
	return &application.ResultSummarySnapshot{
		StageOutcomes:     map[string]string{"quote": "degraded"},
		ExcludedStages:    []application.ExcludedStageSnapshot{{StageCode: "optional_news", RuleVersion: "v2", ReasonCode: "market_closed"}},
		MissingStageCodes: []string{"risk"}, DegradedStageCodes: []string{"quote"},
		BlockedStageCodes: []string{}, ReasonCodes: []string{"source_partial"},
		Coverage: 0.5, QualityStatus: "incomplete", RiskGateDecisions: map[string]string{"risk": "unknown"},
		ActionabilityStatus: "blocked",
	}
}

func TestTerminalRunSchemaRequiresSummaryReference(t *testing.T) {
	raw, err := json.Marshal(RunFromApplication(application.RunSnapshot{SchemaVersion: "1.0.0", RunRef: "run_terminal", Status: string(domain.RunFailed), Version: 2}))
	if err != nil {
		t.Fatal(err)
	}
	schemaBytes, err := os.ReadFile(filepath.Join("../../../doc/researchflow/schema", "run-1.0.0.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	const schemaURL = "https://researchflow.invalid/schema/terminal-reference-test"
	if err := compiler.AddResource(schemaURL, bytes.NewReader(schemaBytes)); err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var instance any
	if err := decoder.Decode(&instance); err != nil {
		t.Fatal(err)
	}
	if err := compiled.Validate(instance); err == nil {
		t.Fatal("terminal Run without result_summary_ref passed public schema")
	}
}

func compileResearchflowSchemaForTest(t *testing.T, name string) *jsonschema.Schema {
	t.Helper()
	schemaBytes, err := os.ReadFile(filepath.Join("../../../doc/researchflow/schema", name))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	compiler.AssertFormat = true
	const schemaURL = "https://researchflow.invalid/schema/contract-test"
	if err := compiler.AddResource(schemaURL, bytes.NewReader(schemaBytes)); err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		t.Fatal(err)
	}
	return compiled
}

func researchflowGoldenObjectForTest(t *testing.T, name string) map[string]any {
	t.Helper()
	goldenBytes, err := os.ReadFile(filepath.Join("../../../doc/researchflow/golden", name))
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(goldenBytes, &object); err != nil {
		t.Fatal(err)
	}
	return object
}

func TestRunV10SchemaRejectsResultRef(t *testing.T) {
	compiled := compileResearchflowSchemaForTest(t, "run-1.0.0.schema.json")
	instance := researchflowGoldenObjectForTest(t, "run-partial-1.0.0.golden.json")
	instance["result_ref"] = "run_result_01"
	if err := compiled.Validate(instance); err == nil {
		t.Fatal("frozen Run 1.0.0 schema accepted result_ref")
	}
}

func TestRunV11SchemaAcceptsMissingResultRef(t *testing.T) {
	compiled := compileResearchflowSchemaForTest(t, "run-1.1.0.schema.json")
	instance := researchflowGoldenObjectForTest(t, "run-created-1.1.0.golden.json")
	delete(instance, "result_ref")
	if err := compiled.Validate(instance); err != nil {
		t.Fatalf("additive Run 1.1.0 schema requires result_ref: %v", err)
	}
}

func TestRunV11SchemaRejectsResultRefOnNonReportTerminals(t *testing.T) {
	compiled := compileResearchflowSchemaForTest(t, "run-1.1.0.schema.json")
	created := researchflowGoldenObjectForTest(t, "run-created-1.1.0.golden.json")
	created["result_ref"] = "run_result_created"
	if err := compiled.Validate(created); err == nil {
		t.Fatal("non-terminal Run accepted result_ref")
	}

	cancelled := researchflowGoldenObjectForTest(t, "run-cancelled-1.1.0.golden.json")
	cancelled["result_ref"] = "run_result_cancelled"
	if err := compiled.Validate(cancelled); err == nil {
		t.Fatal("cancelled Run accepted result_ref")
	}

	deadline := researchflowGoldenObjectForTest(t, "run-partial-with-result-1.1.0.golden.json")
	deadline["status"] = "failed"
	deadline["termination_reason"] = "deadline_exceeded"
	if err := compiled.Validate(deadline); err == nil {
		t.Fatal("deadline Run accepted result_ref")
	}
}

func TestCreateRunRequestPreservesMissingSnapshotListAsNil(t *testing.T) {
	request := CreateRunRequest{
		SchemaVersion: "1.0.0", IdempotencyKey: "idem_missing_refs",
		TemplateRef: "daily", TemplateVersion: "1.0.0",
		Parameters: json.RawMessage(`{}`),
	}
	command := request.ToApplicationCommand()
	if command.InputSnapshotRefs != nil {
		t.Fatalf("missing input_snapshot_refs must remain nil, got %#v", command.InputSnapshotRefs)
	}
}

func TestRunAggregateFromApplicationUsesPublicProjectionForEveryNestedObject(t *testing.T) {
	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	readModel := application.RunReadModel{
		Run: application.RunSnapshot{
			RunRef: "run_aggregate", SchemaVersion: "1.0.0", Status: string(domain.RunPartial),
			SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "daily",
			TemplateVersion: "1.0.0", CreatedAt: now,
		},
		Stages: []application.StageSnapshot{{
			SchemaVersion: "1.0.0", StageRef: "stage_aggregate", RunRef: "run_aggregate", StageCode: "quant.sma20",
			Status: string(domain.StageDegraded), CreatedAt: now, DependencyStageRefs: []string{},
			DiagnosticRefs: []string{"diagnostic_1"},
		}},
		ResultSummary: &application.ResultSummarySnapshot{
			StageOutcomes: map[string]string{"quant.sma20": string(domain.StageDegraded)},
			ReasonCodes:   []string{"source_partial"}, QualityStatus: "incomplete",
		},
	}
	aggregate := RunAggregateFromApplication(readModel)
	if aggregate.SchemaVersion != RunAggregateSchemaVersion || aggregate.Run.RunRef != readModel.Run.RunRef ||
		len(aggregate.Stages) != 1 || aggregate.Stages[0].StageRef != readModel.Stages[0].StageRef ||
		aggregate.Stages[0].SchemaVersion != StageSchemaVersion ||
		aggregate.ResultSummary == nil || aggregate.ResultSummary.StageOutcomes["quant.sma20"] != "degraded" {
		t.Fatalf("RunAggregateFromApplication returned an incomplete public projection: %+v", aggregate)
	}
	aggregate.Stages[0].DiagnosticRefs[0] = "mutated"
	aggregate.ResultSummary.StageOutcomes["quant.sma20"] = "failed"
	if readModel.Stages[0].DiagnosticRefs[0] != "diagnostic_1" ||
		readModel.ResultSummary.StageOutcomes["quant.sma20"] != string(domain.StageDegraded) {
		t.Fatal("RunAggregate DTO shares mutable collections with Application values")
	}
	raw, err := json.Marshal(aggregate)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	if object["schema_version"] != RunAggregateSchemaVersion || object["run"] == nil ||
		object["stages"] == nil || object["result_summary"] == nil {
		t.Fatalf("RunAggregate JSON shape is incomplete: %s", raw)
	}
}

func TestCreateRunRequestMapsToIsolatedApplicationCommand(t *testing.T) {
	request := CreateRunRequest{
		SchemaVersion: "1.0.0", IdempotencyKey: "idem_1",
		TemplateRef: "daily", TemplateVersion: "1.0.0",
		InputSnapshotRefs: []string{"snapshot_1"},
		Parameters:        json.RawMessage(`{"symbol":"600036.SH"}`),
	}
	raw, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var decoded CreateRunRequest
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	command := decoded.ToApplicationCommand()
	decoded.InputSnapshotRefs[0] = "mutated"
	decoded.Parameters[0] = ' '
	if command.InputSnapshotRefs[0] != "snapshot_1" ||
		string(command.Parameters) != `{"symbol":"600036.SH"}` {
		t.Fatalf("CreateRunRequest conversion shares mutable data: %+v", command)
	}
}

func TestRunDTOExposesResultRefOnlyOnReportBearingTerminals(t *testing.T) {
	now := time.Date(2026, 12, 5, 6, 0, 0, 0, time.UTC)
	resultRef := "run_result_01"
	summaryRef := "summary_01"
	reporting := RunFromApplication(application.RunSnapshot{
		SchemaVersion: "1.0.0", RunRef: "run_report", Status: string(domain.RunSucceeded), Version: 3,
		SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "report.research", TemplateVersion: "1.0.0",
		TemplateFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		InputSnapshotRefs:   []string{"snapshot_1"}, CorrelationID: "corr_1", CreatedAt: now,
		ResultSummaryRef: &summaryRef, ResultRef: &resultRef,
	})
	if reporting.SchemaVersion != RunSchemaVersionWithResult || reporting.ResultRef == nil || *reporting.ResultRef != resultRef {
		t.Fatalf("report-bearing Run must expose result_ref under 1.1.0: %+v", reporting)
	}
	assertRunDTOValidatesAgainst(t, "run-1.1.0.schema.json", reporting)

	plain := RunFromApplication(application.RunSnapshot{
		SchemaVersion: "1.0.0", RunRef: "run_plain", Status: string(domain.RunRunning), Version: 2,
		SystemAsOf: now, DeadlineAt: now.Add(time.Hour), TemplateRef: "quant.research", TemplateVersion: "1.0.0",
		TemplateFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		InputSnapshotRefs:   []string{}, CorrelationID: "corr_2", CreatedAt: now,
	})
	if plain.SchemaVersion != "1.0.0" || plain.ResultRef != nil {
		t.Fatalf("Run without a report must stay on its stored contract version: %+v", plain)
	}
	raw, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("result_ref")) {
		t.Fatalf("Run without a report must not emit result_ref: %s", raw)
	}
	assertRunDTOValidatesAgainst(t, "run-1.0.0.schema.json", plain)
}

func assertRunDTOValidatesAgainst(t *testing.T, schemaName string, value Run) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	compiled := compileResearchflowSchemaForTest(t, schemaName)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var instance any
	if err := decoder.Decode(&instance); err != nil {
		t.Fatal(err)
	}
	if err := compiled.Validate(instance); err != nil {
		t.Fatalf("Run DTO violates %s: %v; json=%s", schemaName, err, raw)
	}
}
