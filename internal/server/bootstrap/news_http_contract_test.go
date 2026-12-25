package bootstrap

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

// TestNewsEvidenceReadResponseMatchesDocumentedSchema 用真实 handler 响应校验
// SRV-CTR-001 news-evidence-read-response 1.1.0 文档 Schema，确保契约不漂移。
func TestNewsEvidenceReadResponseMatchesDocumentedSchema(t *testing.T) {
	record := newsEvidenceRecord()
	reader := &newsEvidenceReaderStub{record: record}
	handler := newNewsEvidenceTestHandler(t, nil, reader)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/news/evidence/news_01", nil)
	request.SetPathValue("news_id", "news_01")
	request.AddCookie(newsEvidenceCookie())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}

	document, err := os.ReadFile(filepath.Join("..", "..", "..",
		"doc/server/schema/SRV-CTR-001/news-evidence-read-response-1.1.0.schema.json"))
	if err != nil {
		t.Fatalf("read documented schema: %v", err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	compiler.AssertFormat = true
	const schemaURL = "https://server.invalid/news-evidence-read-response-1.1.0.schema.json"
	if err := compiler.AddResource(schemaURL, bytes.NewReader(document)); err != nil {
		t.Fatalf("add schema: %v", err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		t.Fatalf("compile schema: %v", err)
	}
	var payload any
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if err := compiled.Validate(payload); err != nil {
		t.Fatalf("response does not match documented schema: %v\nresponse=%s", err, response.Body.String())
	}
}

// TestNewsEvidenceReadSchemaRejectsInternalFields 证明文档 Schema 硬禁内部字段，
// 与 Go 投影白名单语义双侧一致（Rule 4：实现与契约同时一致）。
func TestNewsEvidenceReadSchemaRejectsInternalFields(t *testing.T) {
	document, err := os.ReadFile(filepath.Join("..", "..", "..",
		"doc/server/schema/SRV-CTR-001/news-evidence-read-response-1.1.0.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	const schemaURL = "https://server.invalid/news-evidence-read-response-1.1.0-internal.schema.json"
	if err := compiler.AddResource(schemaURL, bytes.NewReader(document)); err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		t.Fatal(err)
	}
	// authorization_ref 与 content_ref 是内部存储字段，禁止进入公开投影。
	bad := map[string]any{
		"schema_version": "1.1.0",
		"resource_kind":  "news_evidence",
		"item": map[string]any{
			"news_id":                 "news_01",
			"observation_id":          "obs_01",
			"version_id":              "ver_01",
			"source_ref":              "source_01",
			"business_quality_status": "valid",
			"quality_status":          "valid",
			"system_observed_at":      "2026-12-05T09:00:00Z",
			"content_level":           "summary",
			"system_as_of":            "2026-12-05T09:00:00Z",
			"relation_status":         "not_provided",
			"authorization_ref":       "news_auth:sha256:aaa",
			"content_ref":             "news_content:sha256:bbb",
		},
	}
	if err := compiled.Validate(bad); err == nil {
		t.Fatal("documented schema must reject authorization_ref and content_ref")
	}
}

func TestNewsEvidenceReadResponseSupportsDateOnlyPublication(t *testing.T) {
	record := newsEvidenceRecord()
	record.PublishedAt = nil
	record.PublishedDate = "2026-12-04"
	reader := &newsEvidenceReaderStub{record: record}
	handler := newNewsEvidenceTestHandler(t, nil, reader)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/owner/news/evidence/news_01", nil)
	request.SetPathValue("news_id", "news_01")
	request.AddCookie(newsEvidenceCookie())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	var payload struct {
		SchemaVersion string `json:"schema_version"`
		Item          struct {
			PublishedAt   *time.Time `json:"published_at"`
			PublishedDate string     `json:"published_date"`
		} `json:"item"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.SchemaVersion != "1.1.0" || payload.Item.PublishedAt != nil || payload.Item.PublishedDate != "2026-12-04" {
		t.Fatalf("date-only publication was not preserved: %+v", payload)
	}
	document, err := os.ReadFile(filepath.Join("..", "..", "..", "doc/server/schema/SRV-CTR-001/news-evidence-read-response-1.1.0.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	compiler.AssertFormat = true
	const schemaURL = "https://server.invalid/news-evidence-read-response-date-only-1.1.0.schema.json"
	if err := compiler.AddResource(schemaURL, bytes.NewReader(document)); err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		t.Fatal(err)
	}
	var rawPayload any
	if err := json.Unmarshal(response.Body.Bytes(), &rawPayload); err != nil {
		t.Fatal(err)
	}
	if err := compiled.Validate(rawPayload); err != nil {
		t.Fatalf("date-only response violates schema: %v", err)
	}
}
