package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

func TestMariaDBTemplateRegistryOverwritesCurrentDefinition(t *testing.T) {
	if os.Getenv("PLATFORM_STORAGE_INTEGRATION") != "1" {
		t.Skip("set PLATFORM_STORAGE_INTEGRATION=1 to run Researchflow MariaDB integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?parseTime=true",
		os.Getenv("PLATFORM_MARIADB_USER"),
		os.Getenv("PLATFORM_MARIADB_PASSWORD"),
		os.Getenv("PLATFORM_MARIADB_ADDR"),
		os.Getenv("PLATFORM_MARIADB_DATABASE"),
	)
	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	connector, err := mysql.NewConnector(config)
	if err != nil {
		t.Fatal(err)
	}
	db, err := platformstorage.OpenSQL(ctx, connector, platformstorage.DefaultSQLConfig())
	if err != nil {
		t.Fatalf("open MariaDB: %v", err)
	}
	defer db.Close()
	if err := platformstorage.ApplyMigrations(ctx, db, MigrationNamespace, Migrations()); err != nil {
		t.Fatalf("apply Researchflow migrations: %v", err)
	}
	registry, err := NewMySQLTemplateRegistry(db, nil)
	if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	value := registryTestTemplate("registry-" + suffix)
	if err := registry.Publish(ctx, value); err != nil {
		t.Fatalf("publish workflow template: %v", err)
	}
	if err := registry.Publish(ctx, value); err != nil {
		t.Fatalf("repeat identical workflow template publication: %v", err)
	}
	loaded, err := registry.Get(ctx, value.Ref)
	if err != nil {
		t.Fatalf("get current workflow template: %v", err)
	}
	if loaded.Ref != value.Ref || loaded.Fingerprint == "" {
		t.Fatalf("loaded template identity/fingerprint mismatch: %#v", loaded)
	}
	loaded.Stages[0].Retry.RetryableReasonCodes[0] = "caller_mutation"
	again, err := registry.Get(ctx, value.Ref)
	if err != nil {
		t.Fatalf("reload workflow template: %v", err)
	}
	if again.Stages[0].Retry.RetryableReasonCodes[0] != "provider_unavailable" {
		t.Fatal("caller mutation changed persisted template definition")
	}

	changed := registryTestTemplate(value.Ref)
	changed.Stages[0].Priority++
	if err := registry.Publish(ctx, changed); err != nil {
		t.Fatalf("overwrite current workflow template: %v", err)
	}
	updated, err := registry.Get(ctx, value.Ref)
	if err != nil {
		t.Fatalf("read overwritten workflow template: %v", err)
	}
	if updated.Stages[0].Priority != changed.Stages[0].Priority || updated.Fingerprint == loaded.Fingerprint {
		t.Fatalf("current template was not overwritten: %+v", updated)
	}
	if _, err := registry.Get(ctx, "missing-"+suffix); !errors.Is(err, ErrWorkflowTemplateNotFound) {
		t.Fatalf("missing current template error = %v, want ErrWorkflowTemplateNotFound", err)
	}

	corrupt := registryTestTemplate("registry-corrupt-" + suffix)
	if err := registry.Publish(ctx, corrupt); err != nil {
		t.Fatalf("publish corruption fixture: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE researchflow_workflow_templates SET definition = JSON_SET(definition, '$.unexpected_field', 'unexpected') WHERE template_ref = ?", corrupt.Ref); err != nil {
		t.Fatalf("corrupt template fixture: %v", err)
	}
	if _, err := registry.Get(ctx, corrupt.Ref); !errors.Is(err, ErrWorkflowTemplateCorrupt) {
		t.Fatalf("corrupt template error = %v, want ErrWorkflowTemplateCorrupt", err)
	}
	if err := registry.Publish(ctx, corrupt); err != nil {
		t.Fatalf("publishing current definition should repair corrupt row: %v", err)
	}
	if _, err := registry.Get(ctx, corrupt.Ref); err != nil {
		t.Fatalf("read repaired current template: %v", err)
	}

	// Concurrent publications are last-write-wins for the same stable ref;
	// each writer replaces the one current row instead of creating history.
	concurrentRef := "registry-concurrent-" + suffix
	candidateA := registryTestTemplate(concurrentRef)
	candidateB := registryTestTemplate(concurrentRef)
	candidateB.Stages[0].Priority++
	fingerprintA, err := template.Fingerprint(candidateA)
	if err != nil {
		t.Fatal(err)
	}
	fingerprintB, err := template.Fingerprint(candidateB)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var wait sync.WaitGroup
	for _, candidate := range []template.WorkflowTemplate{candidateA, candidateB} {
		candidate := candidate
		wait.Add(1)
		go func() {
			defer wait.Done()
			results <- registry.Publish(ctx, candidate)
		}()
	}
	wait.Wait()
	close(results)
	for publishErr := range results {
		if publishErr != nil {
			t.Fatalf("concurrent current-template publication failed: %v", publishErr)
		}
	}
	winner, err := registry.Get(ctx, concurrentRef)
	if err != nil {
		t.Fatalf("read concurrent publication result: %v", err)
	}
	if winner.Fingerprint != fingerprintA && winner.Fingerprint != fingerprintB {
		t.Fatal("persisted current template is neither submitted definition")
	}
}

func registryTestTemplate(ref string) template.WorkflowTemplate {
	return template.WorkflowTemplate{
		Ref: ref, ParameterSchemaRef: "params-v1",
		OutputRegistryVersion: "outputs-v1", ResourcePolicyRef: "resource-v1",
		Stages: []template.StageDefinition{{
			Code: "market", Required: true,
			Applicability: template.ApplicabilityRule{RuleRef: "always", RuleVersion: "1"},
			Retry: template.RetryPolicy{
				Ref: "retry-v1", MaxAttempts: 2,
				RetryableReasonCodes: []string{"provider_unavailable"},
				Backoff:              template.BackoffPolicy{Algorithm: "exponential_full_jitter_v1", BaseDelayMS: 100, MaxDelayMS: 1000},
			},
			Propagation: template.PropagationPolicy{
				OnDegraded: domain.PropagateAccept, OnSkipped: domain.PropagatePartial,
				OnFailed: domain.PropagateFail, OnTimedOut: domain.PropagateFail, OnBlocked: domain.PropagateFail,
			},
		}},
	}
}
