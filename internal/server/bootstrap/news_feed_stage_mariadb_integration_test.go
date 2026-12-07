package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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

func newsFeedStartupConfig(t *testing.T, sourceID, policyVersion, expectedCurrent, evidenceRef string) newsconfig.Config {
	return newsFeedStartupConfigAt(
		t, sourceID, policyVersion, expectedCurrent, evidenceRef,
		"https://feed.example.test/rss.xml", "feed.example.test", "Feed Integration Publisher", "feed.example.test",
	)
}

func newsFeedStartupConfigAt(
	t *testing.T,
	sourceID, policyVersion, expectedCurrent, evidenceRef string,
	endpointURL, endpointHost, publisherName, publisherDomain string,
) newsconfig.Config {
	t.Helper()
	entry := map[string]any{
		"source_id":                sourceID,
		"endpoint_id":              "primary",
		"url":                      endpointURL,
		"publisher_name":           publisherName,
		"publisher_domain":         publisherDomain,
		"access_method":            "rss",
		"source_policy_version_id": policyVersion,
		"source_policy": map[string]any{
			"status":                  "approved",
			"allowed_access_methods":  []string{"rss"},
			"allowed_purposes":        []string{"internal_personal_research"},
			"allowed_content_kinds":   []string{"abstract"},
			"allowed_storage_modes":   []string{"transient", "persistent_excerpt"},
			"allowed_metadata_fields": []string{},
			"max_retention_seconds":   86400,
			"effective_at":            time.Now().UTC().Add(-time.Hour).Format(time.RFC3339Nano),
			"evidence_ref":            evidenceRef,
		},
		"url_policy": map[string]any{
			"allowed_schemes": []string{"https"},
			"allowed_hosts":   []string{endpointHost},
			"allowed_ports":   []int{443},
		},
		"max_response_bytes": 1048576,
	}
	if expectedCurrent != "" {
		entry["expected_current_source_policy_version_id"] = expectedCurrent
	}
	raw, err := json.Marshal([]any{entry})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := newsconfig.Load(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key == newsconfig.FeedSourcesEnv {
			return string(raw), true
		}
		return "", false
	}))
	if err != nil {
		t.Fatalf("load Feed startup configuration: %v", err)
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

func TestNewsFeedStageCompositionMariaDBPublishesOnlyExplicitForwardPolicyTransitions(t *testing.T) {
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

	sourceID := fmt.Sprintf("feed-startup-%d", time.Now().UnixNano())
	initial := newsFeedStartupConfig(t, sourceID, "source-policy-v1", "", "operator-authorization:"+sourceID+":v1")
	capacity := serverconfig.ResearchflowCapacity{Configured: true, MaxQueuedRuns: 10, MaxWorkers: 2}
	shared := &serverresources.Resources{DB: db, HTTPClient: client}
	first, err := newResearchflowComposition(ctx, shared, repository, initial, capacity, nil)
	if err != nil {
		t.Fatalf("compose first trusted Feed Researchflow path: %v", err)
	}
	if len(newsFeedCapabilityResourceRefs(first)) != 1 ||
		len(first.workflowSet.TemplateSummaries()) != 2 {
		t.Fatalf("first Feed Researchflow composition is incomplete: %+v", first)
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
	// Root verifies the public module capability declaration; Output Registry
	// construction and ResourcePolicy resolution are covered by module-owned tests.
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

	forward := newsFeedStartupConfig(t, sourceID, "source-policy-v2", "source-policy-v1", "operator-authorization:"+sourceID+":v2")
	second, err := newResearchflowComposition(ctx, shared, repository, forward, capacity, nil)
	if err != nil {
		t.Fatalf("compose explicitly advanced Source policy: %v", err)
	}
	if len(newsFeedCapabilityResourceRefs(second)) != 1 ||
		newsFeedCapabilityResourceRefs(second)[0] == newsFeedCapabilityResourceRefs(first)[0] {
		t.Fatal("policy version transition did not produce a new immutable Run resource identity")
	}
	if err := second.publishWorkflowTemplate(ctx); err != nil {
		t.Fatalf("idempotently publish unchanged Researchflow templates after policy advance: %v", err)
	}
	repeated, err := newResearchflowComposition(ctx, shared, repository, forward, capacity, nil)
	if err != nil {
		t.Fatalf("repeat startup with identical current policy snapshot: %v", err)
	}
	if len(newsFeedCapabilityResourceRefs(repeated)) != 1 ||
		newsFeedCapabilityResourceRefs(repeated)[0] != newsFeedCapabilityResourceRefs(second)[0] {
		t.Fatal("identical startup configuration did not reproduce the same immutable Feed resource snapshot")
	}

	if _, err := newResearchflowComposition(ctx, shared, repository, initial, capacity, nil); err == nil {
		t.Fatal("stale startup configuration moved the current Source policy pointer backwards")
	}
	var currentVersion string
	if err := db.QueryRowContext(ctx, "SELECT policy_version FROM news_current_policy_versions WHERE policy_type = ? AND policy_ref = ?", "source", sourceID).Scan(&currentVersion); err != nil {
		t.Fatal(err)
	}
	if currentVersion != "source-policy-v2" {
		t.Fatalf("current Source policy = %q, want source-policy-v2", currentVersion)
	}
}
