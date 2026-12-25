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

func compileNewsListEvidenceRequestSchema(t *testing.T, version string) *jsonschema.Schema {
	t.Helper()
	schemaPath := filepath.Join("..", "..", "..", "doc", "news", "schema", "NEWS-CTR-001-list-evidence-request-"+version+".schema.json")
	schemaBytes, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(schemaBytes, &document); err != nil {
		t.Fatal(err)
	}
	schemaID, ok := document["$id"].(string)
	if !ok || !strings.HasSuffix(schemaID, "-"+version+".schema.json") {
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

func TestNewsListEvidenceRequestV2Golden(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "doc", "news", "golden", "NEWS-CTR-001-list-evidence-request-2.0.0.golden.json")
	payload, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var instance any
	if err := json.Unmarshal(payload, &instance); err != nil {
		t.Fatal(err)
	}
	if err := compileNewsListEvidenceRequestSchema(t, "2.0.0").Validate(instance); err != nil {
		t.Fatalf("NEWS-CTR-001 ListEvidenceRequest 2.0.0 rejected golden: %v", err)
	}
	var request ListEvidenceRequest
	if err := json.Unmarshal(payload, &request); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	if err := request.Validate(now); err != nil {
		t.Fatalf("ListEvidenceRequest 2.0.0 golden rejected by Application DTO: %v", err)
	}
}

func TestNewsListEvidenceRequestV2RejectsRetiredFilters(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "doc", "news", "golden", "NEWS-CTR-001-list-evidence-request-2.0.0.golden.json")
	payload, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var instance map[string]any
	if err := json.Unmarshal(payload, &instance); err != nil {
		t.Fatal(err)
	}
	schema := compileNewsListEvidenceRequestSchema(t, "2.0.0")
	filters := instance["filters"].(map[string]any)
	filters["canonical_symbols"] = []any{"SSE:600000"}
	if err := schema.Validate(instance); err == nil {
		t.Fatal("2.0.0 schema accepted removed canonical_symbols filter")
	}
	delete(filters, "canonical_symbols")
	filters["quality_statuses"] = []any{"valid"}
	if err := schema.Validate(instance); err == nil {
		t.Fatal("2.0.0 schema accepted removed quality_statuses filter")
	}
	delete(filters, "quality_statuses")
	instance["business_time_from"] = "2026-11-01T00:00:00Z"
	if err := schema.Validate(instance); err == nil {
		t.Fatal("2.0.0 schema accepted removed business_time_from filter")
	}
}

func TestNewsListEvidenceRequestV1FrozenGoldenRemainsValid(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "doc", "news", "golden", "NEWS-CTR-001-list-evidence-request.golden.json")
	payload, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var instance any
	if err := json.Unmarshal(payload, &instance); err != nil {
		t.Fatal(err)
	}
	if err := compileNewsListEvidenceRequestSchema(t, "1.0.0").Validate(instance); err != nil {
		t.Fatalf("frozen 1.0.0 ListEvidenceRequest golden changed or became invalid: %v", err)
	}
}

func compileNewsEvidencePageSchemaV3(t *testing.T) *jsonschema.Schema {
	t.Helper()
	schemaPath := filepath.Join("..", "..", "..", "doc", "news", "schema", "NEWS-CTR-001-research-evidence-page-3.0.0.schema.json")
	schemaBytes, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(schemaBytes, &document); err != nil {
		t.Fatal(err)
	}
	schemaID, ok := document["$id"].(string)
	if !ok || !strings.HasSuffix(schemaID, "-3.0.0.schema.json") {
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

func TestNewsEvidenceQueryContractV3Golden(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "doc", "news", "golden", "NEWS-CTR-001-research-evidence-page-3.0.0.golden.json")
	payload, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var instance any
	if err := json.Unmarshal(payload, &instance); err != nil {
		t.Fatal(err)
	}
	if err := compileNewsEvidencePageSchemaV3(t).Validate(instance); err != nil {
		t.Fatalf("NEWS-CTR-001 3.0.0 schema rejected golden: %v", err)
	}
	var page ResearchEvidencePage
	if err := json.Unmarshal(payload, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].PublishedAt == nil {
		t.Fatalf("3.0.0 golden must contain only historical records with PublishedAt: %+v", page.Items)
	}
}

func TestNewsEvidenceQueryContractV3RejectsMissingPublishedAt(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "..", "doc", "news", "golden", "NEWS-CTR-001-research-evidence-page-3.0.0.golden.json")
	payload, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var instance map[string]any
	if err := json.Unmarshal(payload, &instance); err != nil {
		t.Fatal(err)
	}
	items := instance["items"].([]any)
	item := items[0].(map[string]any)
	item["published_at"] = nil
	if err := compileNewsEvidencePageSchemaV3(t).Validate(instance); err == nil {
		t.Fatal("NEWS-CTR-001 3.0.0 must reject missing PublishedAt in historical Evidence")
	}
}

func TestNewsEvidenceQueryContractGoldens(t *testing.T) {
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
