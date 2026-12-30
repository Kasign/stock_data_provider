package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

func compileNewsListEvidenceRequestSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	schemaPath := filepath.Join("..", "..", "..", "doc", "news", "schema", "NEWS-CTR-001-list-evidence-request.schema.json")
	schemaBytes, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(schemaBytes, &document); err != nil {
		t.Fatal(err)
	}
	schemaID, ok := document["$id"].(string)
	if !ok || !strings.HasSuffix(schemaID, "NEWS-CTR-001-list-evidence-request.schema.json") {
		t.Fatalf("schema %s has wrong $id: %v", schemaPath, schemaID)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	if err := compiler.AddResource(schemaID, bytes.NewReader(schemaBytes)); err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(schemaID)
	if err != nil {
		t.Fatal(err)
	}
	return compiled
}

func compileNewsEvidencePageSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	schemaPath := filepath.Join("..", "..", "..", "doc", "news", "schema", "NEWS-CTR-001-research-evidence-page.schema.json")
	schemaBytes, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(schemaBytes, &document); err != nil {
		t.Fatal(err)
	}
	schemaID, ok := document["$id"].(string)
	if !ok || !strings.HasSuffix(schemaID, "NEWS-CTR-001-research-evidence-page.schema.json") {
		t.Fatalf("schema %s has wrong $id: %v", schemaPath, schemaID)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	if err := compiler.AddResource(schemaID, bytes.NewReader(schemaBytes)); err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(schemaID)
	if err != nil {
		t.Fatal(err)
	}
	return compiled
}

func TestNewsListEvidenceRequestCurrentSchemaAndApplicationDTO(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "doc", "news", "golden", "NEWS-CTR-001-list-evidence-request.golden.json")
	payload, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var instance any
	if err := json.Unmarshal(payload, &instance); err != nil {
		t.Fatal(err)
	}
	if err := compileNewsListEvidenceRequestSchema(t).Validate(instance); err != nil {
		t.Fatalf("current ListEvidenceRequest schema rejected golden: %v", err)
	}
	var request ListEvidenceRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	if err := request.Validate(now); err != nil {
		t.Fatalf("current ListEvidenceRequest golden rejected by Application DTO: %v", err)
	}
}

func TestNewsListEvidenceRequestRejectsUnsupportedFilters(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "doc", "news", "golden", "NEWS-CTR-001-list-evidence-request.golden.json")
	payload, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var instance map[string]any
	if err := json.Unmarshal(payload, &instance); err != nil {
		t.Fatal(err)
	}
	schema := compileNewsListEvidenceRequestSchema(t)
	filters := instance["filters"].(map[string]any)
	filters["canonical_symbols"] = []any{"SSE:600000"}
	if err := schema.Validate(instance); err == nil {
		t.Fatal("current schema accepted unsupported canonical_symbols filter")
	}
	delete(filters, "canonical_symbols")
	filters["quality_statuses"] = []any{"valid"}
	if err := schema.Validate(instance); err == nil {
		t.Fatal("current schema accepted unsupported quality_statuses filter")
	}
	delete(filters, "quality_statuses")
	instance["business_time_from"] = "2026-11-01T00:00:00Z"
	if err := schema.Validate(instance); err == nil {
		t.Fatal("current schema accepted unsupported business_time_from filter")
	}
}

func TestNewsEvidencePageCurrentSchemaAndPublicationPrecision(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "doc", "news", "golden", "NEWS-CTR-001-research-evidence-page.golden.json")
	payload, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var instance map[string]any
	if err := json.Unmarshal(payload, &instance); err != nil {
		t.Fatal(err)
	}
	schema := compileNewsEvidencePageSchema(t)
	if err := schema.Validate(instance); err != nil {
		t.Fatalf("current ResearchEvidencePage schema rejected golden: %v", err)
	}
	var page ResearchEvidencePage
	if err := json.Unmarshal(payload, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].PublishedAt == nil {
		t.Fatalf("golden must contain a historical record with publication time: %+v", page.Items)
	}

	item := instance["items"].([]any)[0].(map[string]any)
	item["published_at"] = nil
	item["published_date"] = "2026-11-06"
	if err := schema.Validate(instance); err != nil {
		t.Fatalf("date-only publication should be accepted: %v", err)
	}
	item["published_at"] = "2026-11-06T08:30:00Z"
	if err := schema.Validate(instance); err == nil {
		t.Fatal("schema accepted both published_at and published_date")
	}
	item["published_at"] = nil
	delete(item, "published_date")
	if err := schema.Validate(instance); err == nil {
		t.Fatal("schema accepted News Evidence without a publication time")
	}
}

func TestNewsEvidenceQueryRequestGoldens(t *testing.T) {
	goldenDir := filepath.Join("..", "..", "..", "doc", "news", "golden")
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)

	getPayload, err := os.ReadFile(filepath.Join(goldenDir, "NEWS-CTR-001-get-evidence-request.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var getRequest GetEvidenceRequest
	if err := json.Unmarshal(getPayload, &getRequest); err != nil {
		t.Fatal(err)
	}
	if err := getRequest.Validate(now); err != nil {
		t.Fatalf("GetEvidence golden rejected: %v", err)
	}

	pagePayload, err := os.ReadFile(filepath.Join(goldenDir, "NEWS-CTR-001-research-evidence-page.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var page ResearchEvidencePage
	if err := json.Unmarshal(pagePayload, &page); err != nil {
		t.Fatal(err)
	}
	if page.SnapshotRef == "" || page.Items == nil || page.Diagnostics == nil {
		t.Fatalf("page golden has missing required values: %+v", page)
	}
	if page.Items[0].PublishedAt == nil || page.NextCursor != nil {
		t.Fatalf("required PublishedAt or nullable cursor was not preserved: %+v", page.Items[0])
	}
	if page.Items[0].RelationStatus != EvidenceRelationNotProvided || len(page.Items[0].RelationRefs) != 0 {
		t.Fatalf("relation status must distinguish an unqueried relation set: %+v", page.Items[0])
	}
}
