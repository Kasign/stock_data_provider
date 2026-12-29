package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	"testing"
	"time"

	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

func TestResearchflowOwnerCompositionBuildsInternalOwnerServices(t *testing.T) {
	newsCfg, err := newscontract.Load(platformconfig.NewEnvWithLookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	sharedClient, err := platformhttpclient.New(platformhttpclient.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer sharedClient.CloseIdleConnections()

	shared := &serverresources.Resources{DB: &sql.DB{}, HTTPClient: sharedClient}
	newsRepository, err := newsmodulebootstrap.NewRepository(shared.DB)
	if err != nil {
		t.Fatal(err)
	}
	composition, err := newResearchflowOwnerComposition(
		context.Background(),
		shared,
		newsRepository,
		newsCfg,
		serverconfig.ResearchflowCapacity{Configured: true, MaxQueuedRuns: 10, MaxWorkers: 2},
		30*time.Minute,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if composition.execution == nil || composition.execution.newsCapabilities == nil || composition.createRun == nil || composition.getRun == nil || composition.cancelRun == nil {
		t.Fatal("internal CreateRun/GetRun/CancelRun services must be composed together")
	}
	if composition.execution == nil || composition.execution.workflowSet == nil ||
		len(composition.execution.workflowSet.TemplateSummaries()) == 0 {
		t.Fatal("Researchflow execution composition must expose an opaque, preflighted WorkflowSet")
	}
	searchTemplateRegistered := false
	feedTemplateRegistered := false
	for _, summary := range composition.execution.workflowSet.TemplateSummaries() {
		switch summary.Ref {
		case "news.search_candidates":
			searchTemplateRegistered = true
		case "news.feed":
			feedTemplateRegistered = true
		}
	}
	if !searchTemplateRegistered || feedTemplateRegistered {
		t.Fatalf("without Feed sources the Search template must remain available and Feed template must be omitted: %+v",
			composition.execution.workflowSet.TemplateSummaries())
	}
}

func TestResearchflowIDGeneratorUsesPurposeScopedCryptographicReferences(t *testing.T) {
	generator := researchflowIDGenerator{}
	first, err := generator.NewRef(context.Background(), "run")
	if err != nil {
		t.Fatal(err)
	}
	second, err := generator.NewRef(context.Background(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if first == second || len(first) != len("run_")+32 || first[:4] != "run_" {
		t.Fatalf("unexpected generated references: %q, %q", first, second)
	}
	if _, err := generator.NewRef(context.Background(), "bad purpose"); err == nil {
		t.Fatal("invalid reference purpose was accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := generator.NewRef(ctx, "run"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context was ignored: %v", err)
	}
}
