package bootstrap

import (
	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	serversecurity "example.com/stock-analysis-flow/internal/server/security"
	stockqabootstrap "example.com/stock-analysis-flow/internal/stockqa/bootstrap"
	"context"
	"errors"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"

	notificationschema "example.com/stock-analysis-flow/internal/notification/schema"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformdiagnostics "example.com/stock-analysis-flow/internal/platform/diagnostics"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
)

func TestNotificationPayloadSchemasValidateGoldenEvents(t *testing.T) {
	registry, err := notificationschema.NewRegistry(
		os.DirFS("../../../doc/notification/schema"),
		notificationschema.ResourceLimits{MaxEnvelopeBytes: 1 << 20, MaxPayloadBytes: 768 << 10, MaxJSONDepth: 32},
		notificationPayloadSchemas(),
	)
	if err != nil {
		t.Fatalf("construct Notification schema registry from producer descriptors: %v", err)
	}
	for _, eventType := range []string{
		"researchflow.run.terminal",
		"quant.risk_decision.changed",
		"research.event.lifecycle_changed",
	} {
		if !registry.HasEventType(eventType) {
			t.Fatalf("producer schema %q was not registered by Root composition", eventType)
		}
	}

	goldenFS := os.DirFS("../../../doc/notification/golden")
	files, err := fs.ReadDir(goldenFS, ".")
	if err != nil {
		t.Fatal(err)
	}
	validated := 0
	for _, file := range files {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".golden.json") {
			continue
		}
		raw, err := fs.ReadFile(goldenFS, file.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := registry.ValidateEvent(raw); err != nil {
			t.Errorf("validate %s: %v", file.Name(), err)
		}
		validated++
	}
	if validated != 6 {
		t.Fatalf("expected 6 cross-module Golden events, got %d", validated)
	}
}

func TestRequiresResearchflowCompositionForFeedOnEveryServerRole(t *testing.T) {
	tests := []struct {
		name           string
		role           serverconfig.Role
		ownerSession   bool
		feedConfigured bool
		want           bool
	}{
		{name: "API without Owner Session or Feed", role: serverconfig.RoleAPI, want: false},
		{name: "API with Owner Session", role: serverconfig.RoleAPI, ownerSession: true, want: true},
		{name: "API with Feed", role: serverconfig.RoleAPI, feedConfigured: true, want: true},
		{name: "Worker without Feed", role: serverconfig.RoleWorker, want: true},
		{name: "All without Feed", role: serverconfig.RoleAll, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := requiresResearchflowComposition(test.role, test.ownerSession, test.feedConfigured); got != test.want {
				t.Fatalf("requiresResearchflowComposition() = %v, want %v", got, test.want)
			}
		})
	}
}


func TestCurrentSchemaStatementsAreCompleteAndIdempotent(t *testing.T) {
	groups := []struct {
		name       string
		statements []string
	}{
		{name: "MarketData", statements: marketdatabootstrap.SchemaStatements()},
		{name: "News", statements: newsmodulebootstrap.SchemaStatements()},
		{name: "Notification", statements: notificationbootstrap.SchemaStatements()},
		{name: "Research", statements: researchbootstrap.SchemaStatements()},
		{name: "Researchflow", statements: researchflowbootstrap.SchemaStatements()},
		{name: "Quant", statements: quantbootstrap.SchemaStatements()},
		{name: "StockQA", statements: stockqabootstrap.SchemaStatements()},
		{name: "Platform Security", statements: platformsecurity.OwnerCredentialSchemaStatements()},
		{name: "Server Security", statements: serversecurity.SecurityAuditSchemaStatements()},
	}
	for _, group := range groups {
		t.Run(group.name, func(t *testing.T) {
			if len(group.statements) == 0 {
				t.Fatal("current schema statements are empty")
			}
			for i, statement := range group.statements {
				trimmed := strings.TrimSpace(statement)
				if trimmed == "" {
					t.Fatalf("schema statement %d is empty", i+1)
				}
				if strings.HasPrefix(trimmed, "CREATE TABLE ") && !strings.HasPrefix(trimmed, "CREATE TABLE IF NOT EXISTS ") {
					t.Fatalf("schema statement %d is not restart-safe: %s", i+1, trimmed[:min(len(trimmed), 80)])
				}
				if strings.HasPrefix(trimmed, "ALTER TABLE ") {
					t.Fatalf("schema statement %d still contains a migration-style ALTER: %s", i+1, trimmed)
				}
			}
		})
	}
}

func TestStopConsumersThenCloseResourcesPreservesResourcesOnStopFailure(t *testing.T) {
	var events []string
	stopErr := errors.New("consumer stop failed")
	err := stopConsumersThenCloseResources(
		context.Background(),
		func(context.Context) error {
			events = append(events, "stop-consumers")
			return stopErr
		},
		func() error {
			events = append(events, "close-resources")
			return nil
		},
	)
	if !errors.Is(err, stopErr) {
		t.Fatalf("shutdown error = %v, want consumer stop error", err)
	}
	want := []string{"stop-consumers"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("shutdown order = %v, want %v; shared resources must remain open", events, want)
	}
}

func TestStopConsumersThenCloseResourcesPreservesOrderOnSuccess(t *testing.T) {
	var events []string
	err := stopConsumersThenCloseResources(
		context.Background(),
		func(context.Context) error {
			events = append(events, "stop-consumers")
			return nil
		},
		func() error {
			events = append(events, "close-resources")
			return nil
		},
	)
	if err != nil {
		t.Fatalf("shutdown error = %v, want nil", err)
	}
	want := []string{"stop-consumers", "close-resources"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("shutdown order = %v, want %v", events, want)
	}
}

func TestJoinShutdownErrorPreservesRunAndCloseErrors(t *testing.T) {
	runErr := errors.New("HTTP server failed")
	shutdownErr := errors.New("resource close failed")
	got := joinShutdownError(runErr, shutdownErr)
	if !errors.Is(got, runErr) || !errors.Is(got, shutdownErr) {
		t.Fatalf("joined error = %v, want run and shutdown errors", got)
	}
	if got := joinShutdownError(runErr, nil); !errors.Is(got, runErr) {
		t.Fatalf("nil shutdown error changed run error: %v", got)
	}
}

func TestStopConsumersThenCloseResourcesHandlesMissingLifecycle(t *testing.T) {
	closed := false
	err := stopConsumersThenCloseResources(context.Background(), nil, func() error {
		closed = true
		return nil
	})
	if err != nil || !closed {
		t.Fatalf("shutdown without lifecycle = (%v, closed=%v), want nil and closed", err, closed)
	}
}

func TestNewDiagnosticsServiceRegistersNewsParserAndProviderConfigChecks(t *testing.T) {
	newsConfig, err := newscontract.Load(platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		switch key {
		case newscontract.BochaEnabledEnv:
			return "true", true
		case newscontract.BochaEndpointEnv:
			return "https://bocha.example/v1/search", true
		case newscontract.BochaAPIKeyEnv:
			return "test-secret-not-for-diagnostics", true
		default:
			return "", false
		}
	}))
	if err != nil {
		t.Fatalf("newscontract.Load() error = %v", err)
	}
	service, err := newDiagnosticsService(nil, newsConfig, nil, nil)
	if err != nil {
		t.Fatalf("newDiagnosticsService() error = %v", err)
	}
	report, err := service.Run(context.Background())
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	got := make(map[string]platformdiagnostics.Status, len(report.Diagnostics.Results))
	for _, result := range report.Diagnostics.Results {
		got[result.CheckID] = result.Observation.Status
	}
	retentionBacklogFound := false
	for _, result := range report.Diagnostics.Results {
		if result.CheckID == "news.observation.retention_backlog" {
			retentionBacklogFound = true
			if result.Required {
				t.Fatal("News retention backlog must be diagnostic-only and must not gate API readiness")
			}
		}
	}
	if !retentionBacklogFound {
		t.Fatal("News retention backlog diagnostic is missing")
	}
	for _, id := range []string{"news.parser.rss", "news.parser.atom", "news.provider.bocha.configuration"} {
		if status, exists := got[id]; !exists {
			t.Fatalf("diagnostics result %q is missing", id)
		} else if status != platformdiagnostics.StatusHealthy {
			t.Fatalf("diagnostics result %q status = %s, want healthy", id, status)
		}
	}

	for id, want := range map[string]platformdiagnostics.Status{
		"news.provider.tavily.configuration":  platformdiagnostics.StatusSkipped,
		"news.provider.brave.configuration":   platformdiagnostics.StatusSkipped,
		"news.provider.searxng.configuration": platformdiagnostics.StatusSkipped,
	} {
		if status, exists := got[id]; !exists {
			t.Fatalf("diagnostics result %q is missing", id)
		} else if status != want {
			t.Fatalf("diagnostics result %q status = %s, want %s", id, status, want)
		}
	}
	for _, result := range report.Diagnostics.Results {
		if result.CheckID == "news.provider.bocha.configuration" && strings.Contains(result.Observation.SafeMessage, "test-secret-not-for-diagnostics") {
			t.Fatal("provider credential leaked into diagnostics")
		}
	}
}
