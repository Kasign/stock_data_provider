package bootstrap

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	researchflowstorage "example.com/stock-analysis-flow/internal/researchflow/storage"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"

	_ "github.com/go-sql-driver/mysql"
)

func newsFeedStartupConfig(t *testing.T) newsconfig.Config {
	t.Helper()
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key == newsconfig.CNINFOEnabledEnv {
			return "true", true
		}
		return "", false
	}))
	if err != nil {
		t.Fatalf("load built-in CNINFO Feed configuration: %v", err)
	}
	return cfg
}

func newsFeedCapabilityResourceRefs(composition *researchflowComposition) []string {
	if composition == nil || composition.newsCapabilities == nil {
		return nil
	}
	for _, inventory := range composition.newsCapabilities.Declaration().ResourceInventories {
		if inventory.PolicyRef == stageport.NewsFeedConfiguredSourcesRef {
			return append([]string(nil), inventory.Values...)
		}
	}
	return nil
}

func TestNewsFeedStageCompositionMariaDBPublishesBuiltInCNINFOPolicies(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News Feed Server composition MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("MariaDB ping: %v", err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, newsstorage.MigrationNamespace, newsstorage.Migrations()); err != nil {
		t.Fatalf("apply News migrations: %v", err)
	}
	if err := newsstorage.ValidateSchema(ctx, db); err != nil {
		t.Fatalf("validate News schema: %v", err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, researchflowstorage.MigrationNamespace, researchflowstorage.Migrations()); err != nil {
		t.Fatalf("apply Researchflow migrations: %v", err)
	}
	repository, err := newsmodulebootstrap.NewRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	client, err := platformhttpclient.New(platformhttpclient.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()

	cfg := newsFeedStartupConfig(t)
	capacity := serverconfig.ResearchflowCapacity{Configured: true, MaxQueuedRuns: 10, MaxWorkers: 2}
	shared := &serverresources.Resources{DB: db, HTTPClient: client}
	first, err := newResearchflowComposition(ctx, shared, repository, cfg, capacity, nil)
	if err != nil {
		t.Fatalf("compose built-in CNINFO Feed Researchflow path: %v", err)
	}
	firstRefs := newsFeedCapabilityResourceRefs(first)
	if len(firstRefs) != 2 || len(first.workflowSet.TemplateSummaries()) != 2 {
		t.Fatalf("first Feed Researchflow composition is incomplete: refs=%v templates=%+v", firstRefs, first.workflowSet.TemplateSummaries())
	}

	var feedExecutor stageport.Executor
	for _, capability := range first.newsCapabilities.Declaration().Stages {
		if capability.Registration.StageCode == newsstage.CollectFeedsStageCode {
			feedExecutor = capability.Registration.Executor
			break
		}
	}
	if feedExecutor == nil {
		t.Fatal("News Bootstrap did not declare the Feed Stage Executor")
	}
	invalidPolicyResult, err := feedExecutor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		StageCode: newsstage.CollectFeedsStageCode,
	})
	if err != nil {
		t.Fatalf("Feed Stage execution with a missing resource policy returned an unexpected transport error: %v", err)
	}
	if invalidPolicyResult.AttemptStatus != stageport.AttemptFailed ||
		invalidPolicyResult.StageStatus != stageport.StageFailed ||
		len(invalidPolicyResult.ReasonCodes) != 1 ||
		invalidPolicyResult.ReasonCodes[0] != "news_feed_resource_policy_invalid" ||
		invalidPolicyResult.ProviderResult != nil {
		t.Fatalf("Feed Stage did not fail closed for a missing resource policy: %+v", invalidPolicyResult)
	}

	declaration := first.newsCapabilities.Declaration()
	hasFeedOutput := false
	for _, registry := range declaration.OutputRegistries {
		if registry.Version != newsmodulebootstrap.NewsFeedStageOutputRegistryVersion {
			continue
		}
		for _, entry := range registry.Entries {
			if entry.StageCode == newsstage.CollectFeedsStageCode &&
				entry.OutputType == "news.feed_collection" && entry.SchemaVersion == "1.0.0" {
				hasFeedOutput = true
			}
		}
	}
	if !hasFeedOutput {
		t.Fatal("News Bootstrap capability declaration omitted the Feed output descriptor")
	}
	for _, summary := range first.workflowSet.TemplateSummaries() {
		if summary.OutputRegistryVersion != newsmodulebootstrap.NewsFeedStageOutputRegistryVersion {
			t.Fatalf("Feed-enabled composition published mixed News Output Registry versions: %+v", summary)
		}
	}
	if err := first.publishWorkflowTemplate(ctx); err != nil {
		t.Fatalf("publish News Search and Feed workflow templates: %v", err)
	}
	if _, err := newResearchflowRuntimeComponent(ctx, first, capacity, 1, nil); err != nil {
		t.Fatalf("compose the existing Researchflow Worker Runtime with Feed Stage: %v", err)
	}

	repeated, err := newResearchflowComposition(ctx, shared, repository, cfg, capacity, nil)
	if err != nil {
		t.Fatalf("repeat startup with the same built-in CNINFO policy snapshot: %v", err)
	}
	repeatedRefs := newsFeedCapabilityResourceRefs(repeated)
	if len(repeatedRefs) != len(firstRefs) {
		t.Fatalf("repeated startup changed Feed resource count: first=%v repeated=%v", firstRefs, repeatedRefs)
	}
	for index := range firstRefs {
		if repeatedRefs[index] != firstRefs[index] {
			t.Fatalf("repeated startup changed immutable Feed resource identity: first=%v repeated=%v", firstRefs, repeatedRefs)
		}
	}
	if err := repeated.publishWorkflowTemplate(ctx); err != nil {
		t.Fatalf("idempotently publish unchanged Researchflow templates: %v", err)
	}
}
