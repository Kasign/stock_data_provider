package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExportedBootstrapFunctionRequiresExternalPackageConsumer(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/news/bootstrap/api.go", "package bootstrap\nfunc BuildPrivateTemplate() {}\n")
	writeFixture(t, root, "internal/news/application/use.go",
		"package bootstrap\nimport newsbootstrap \"example.com/stock-analysis-flow/internal/news/bootstrap\"\nfunc Compose() { newsbootstrap.BuildPrivateTemplate() }\n")
	issues, err := findExportedBootstrapFunctionLeaks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("used public API reported as leaked: %v", issues)
	}

	writeFixture(t, root, "internal/news/application/use.go",
		"package application\nfunc Compose() {}\n")
	issues, err = findExportedBootstrapFunctionLeaks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || !strings.Contains(issues[0], "BuildPrivateTemplate") {
		t.Fatalf("unconsumed exported API was not reported: %v", issues)
	}
}


func TestExportedBootstrapFunctionAcceptsIntegrationTestConsumer(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/news/bootstrap/api.go", "package bootstrap\nfunc BuildIntegrationCapability() {}\n")
	writeFixture(t, root, "internal/server/bootstrap/use_integration_test.go",
		"package bootstrap\nimport newsbootstrap \"example.com/stock-analysis-flow/internal/news/bootstrap\"\nfunc TestIntegration() { newsbootstrap.BuildIntegrationCapability() }\n")
	issues, err := findExportedBootstrapFunctionLeaks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("integration API consumer reported as leaked: %v", issues)
	}

	unitRoot := t.TempDir()
	writeFixture(t, unitRoot, "internal/news/bootstrap/api.go", "package bootstrap\nfunc BuildIntegrationCapability() {}\n")
	writeFixture(t, unitRoot, "internal/server/bootstrap/use_test.go",
		"package bootstrap\nimport newsbootstrap \"example.com/stock-analysis-flow/internal/news/bootstrap\"\nfunc TestUnit() { newsbootstrap.BuildIntegrationCapability() }\n")
	issues, err = findExportedBootstrapFunctionLeaks(unitRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 {
		t.Fatalf("unit-test-only reference must not justify a public API: %v", issues)
	}
}


func TestParseInternalPackagesSeparatesExternalTestPackage(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/platform/diagnostics/diagnostics.go", "package diagnostics\n")
	writeFixture(t, root, "internal/platform/diagnostics/security_integration_test.go", "package diagnostics_test\n")
	packages, err := parseInternalPackages(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 2 {
		t.Fatalf("parsed packages = %d, want source and external integration test packages", len(packages))
	}
}


func TestExportedBootstrapFunctionScannerIgnoresTestFunctions(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "internal/researchflow/bootstrap/api.go", "package bootstrap\n")
	writeFixture(t, root, "internal/researchflow/bootstrap/api_integration_test.go",
		"package bootstrap\nfunc TestNewsSearchStageOutputPassesExactResearchflowRegistryValidation(t *testing.T) {}\n")
	issues, err := findExportedBootstrapFunctionLeaks(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("test function was reported as exported API: %v", issues)
	}
}

func TestDuplicateBusinessSchemaOwnerAndContentDrift(t *testing.T) {
	root := t.TempDir()
	schema := "{\"$schema\":\"https://json-schema.org/draft/2020-12/schema\",\"$id\":\"urn:test:news-event:1.0.0\",\"type\":\"object\"}"
	writeFixture(t, root, "internal/news/bootstrap/schema/news-event.schema.json", schema)
	writeFixture(t, root, "doc/news/schema/news-event.schema.json", schema)

	issues, err := findDuplicateBusinessSchemas(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("same-owner identical documentation/runtime copies reported: %v", issues)
	}

	writeFixture(t, root, "doc/news/schema/news-event.schema.json",
		"{\"$schema\":\"https://json-schema.org/draft/2020-12/schema\",\"$id\":\"urn:test:news-event:1.0.0\",\"type\":\"string\"}")
	issues, err = findDuplicateBusinessSchemas(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || !strings.Contains(issues[0], "内容不一致") {
		t.Fatalf("same-owner schema content drift was not reported: %v", issues)
	}

	writeFixture(t, root, "doc/news/schema/news-event.schema.json", schema)
	writeFixture(t, root, "internal/notification/bootstrap/schema/copied-news-event.schema.json", schema)
	issues, err = findDuplicateBusinessSchemas(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || !strings.Contains(issues[0], "多个模块") {
		t.Fatalf("cross-module schema ownership duplication was not reported: %v", issues)
	}

	writeFixture(t, root, "internal/notification/bootstrap/schema/copied-news-event.schema.json",
		"{\"$schema\":\"https://json-schema.org/draft/2020-12/schema\",\"$id\":\"urn:test:news-event:1.0.0\",\"type\":\"string\"}")
	issues, err = findDuplicateBusinessSchemas(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || !strings.Contains(issues[0], "多个模块") {
		t.Fatalf("cross-module schema owner conflict was not retained after content change: %v", issues)
	}
}
