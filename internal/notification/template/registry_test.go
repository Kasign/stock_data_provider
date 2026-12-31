package template

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/notification/domain"
	"example.com/stock-analysis-flow/internal/notification/schema"
)

func testTemplateRegistry(t *testing.T, limits Limits) *Registry {
	t.Helper()
	registry, err := NewRegistry(limits)
	if err != nil {
		t.Fatalf("create template registry: %v", err)
	}
	return registry
}

func testTemplateEvent(payload string) domain.EventEnvelope {
	event := domain.EventEnvelope{
		EventID: "event-1", EventType: "quant.risk_decision.changed",
		SourceModule: "quant",
		OccurredAt:   "2026-11-06T09:00:00Z", PublishedAt: "2026-11-06T09:00:01Z",
		SubjectRef: "risk-subject-1", IdempotencyKey: "publish-1",
		CorrelationID: "correlation-1", Payload: json.RawMessage(payload),
	}
	event.PayloadFingerprint, _ = event.CalculatePayloadFingerprint()
	return event
}

func baseDefinition(format Format) Definition {
	return Definition{
		TemplateID: "risk-alert",
		EventType:  "quant.risk_decision.changed",
		Format:     format, BodyTemplate: "{{.message}}",
		VariableBindings: map[string]string{"message": "/message"},
	}
}

func TestRegistryRendersHTMLWithAllowlistedScalarsAndEscaping(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 4096, MaxOutputBytes: 4096, MaxPayloadDepth: 8,
	})
	definition := baseDefinition(FormatHTML)
	definition.SubjectTemplate = "Risk: {{.status}}"
	definition.BodyTemplate = "<p>{{.message}}</p><span>{{.count}}</span>"
	definition.VariableBindings = map[string]string{
		"message": "/message", "count": "/count", "status": "/status",
	}
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}

	event := testTemplateEvent(`{"message":"<script>alert(1)</script>","count":3,"status":"reject"}`)
	rendered, err := registry.Render(context.Background(), event, definition.TemplateID)
	if err != nil {
		t.Fatal(err)
	}
	if rendered.Subject != "Risk: reject" {
		t.Fatalf("unexpected subject %q", rendered.Subject)
	}
	if strings.Contains(rendered.Body, "<script>") || !strings.Contains(rendered.Body, "&lt;script&gt;") {
		t.Fatalf("HTML body must contextually escape untrusted event values: %q", rendered.Body)
	}
	if rendered.TemplateDigest == "" || rendered.EventPayloadFingerprint != event.PayloadFingerprint {
		t.Fatalf("render result must retain immutable template and event fingerprints: %+v", rendered)
	}
}

func TestRegistryRendersPlainTextWithoutHTMLEscaping(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}
	event := testTemplateEvent(`{"message":"<b>plain text</b>"}`)
	rendered, err := registry.Render(context.Background(), event, definition.TemplateID)
	if err != nil {
		t.Fatal(err)
	}
	if rendered.Body != "<b>plain text</b>" {
		t.Fatalf("plain text format should preserve text content, got %q", rendered.Body)
	}
}

func TestRegistryRejectsUnallowlistedAndUnusedVariables(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	definition.BodyTemplate = "{{.secret}}"
	if _, err := registry.Register(definition); !errors.Is(err, ErrTemplateVariableNotAllowed) {
		t.Fatalf("expected unallowlisted variable error, got %v", err)
	}

	definition.BodyTemplate = "{{.message}}"
	definition.VariableBindings["unused"] = "/other"
	if _, err := registry.Register(definition); !errors.Is(err, ErrUnusedTemplateBinding) {
		t.Fatalf("expected unused binding error, got %v", err)
	}
}

func TestRegistryRejectsUnsupportedTemplateControlFlow(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	definition.BodyTemplate = "{{if .message}}visible{{end}}"
	if _, err := registry.Register(definition); !errors.Is(err, ErrUnsupportedTemplateSyntax) {
		t.Fatalf("expected control flow to be rejected, got %v", err)
	}
}

func TestRegistryRejectsMissingAndNonScalarBindings(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Render(context.Background(), testTemplateEvent(`{"message":"hello"}`), definition.TemplateID); err != nil {
		t.Fatal(err)
	}

	if _, err := registry.Render(context.Background(), testTemplateEvent(`{"other":"hello"}`), definition.TemplateID); !errors.Is(err, ErrTemplateBindingMissing) {
		t.Fatalf("expected missing JSON Pointer binding error, got %v", err)
	}

	definition.TemplateID = "array-template"
	definition.VariableBindings = map[string]string{"message": "/message"}
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Render(context.Background(), testTemplateEvent(`{"message":{"nested":"not-scalar"}}`), definition.TemplateID); !errors.Is(err, ErrTemplateBindingNotScalar) {
		t.Fatalf("expected non-scalar binding error, got %v", err)
	}
}

func TestRegistryEnforcesTemplateOutputAndPayloadDepthLimits(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 4, MaxPayloadDepth: 2,
	})
	definition := baseDefinition(FormatText)
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Render(context.Background(), testTemplateEvent(`{"message":"1234"}`), definition.TemplateID); err != nil {
		t.Fatalf("output exactly at byte limit should pass: %v", err)
	}
	if _, err := registry.Render(context.Background(), testTemplateEvent(`{"message":"12345"}`), definition.TemplateID); !errors.Is(err, ErrTemplateResourceLimit) {
		t.Fatalf("expected output byte limit error, got %v", err)
	}

	depthLimited := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 4, MaxPayloadDepth: 1,
	})
	if _, err := depthLimited.Register(definition); err != nil {
		t.Fatal(err)
	}
	deep := testTemplateEvent(`{"nested":{"message":"x"}}`)
	if _, err := depthLimited.Render(context.Background(), deep, definition.TemplateID); !errors.Is(err, schema.ErrEventResourceLimitExceeded) {
		t.Fatalf("expected payload depth limit error, got %v", err)
	}
}

func TestRegistryRequiresExplicitLimitsAndEnforcesTemplateImmutability(t *testing.T) {
	if _, err := NewRegistry(Limits{}); !errors.Is(err, ErrInvalidTemplateLimits) {
		t.Fatalf("expected explicit positive limits, got %v", err)
	}
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	digest, err := registry.Register(definition)
	if err != nil {
		t.Fatal(err)
	}
	if repeated, err := registry.Register(definition); err != nil || repeated != digest {
		t.Fatalf("identical immutable registration should be idempotent, digest=%q err=%v", repeated, err)
	}
	changed := definition
	changed.BodyTemplate = "changed {{.message}}"
	changedDigest, err := registry.Register(changed)
	if err != nil || changedDigest == digest {
		t.Fatalf("current template must overwrite previous definition: digest=%q err=%v", changedDigest, err)
	}
}

func TestRegistryRejectsEventSchemaAndFingerprintMismatch(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}
	event := testTemplateEvent(`{"message":"hello"}`)
	event.EventType = "unknown.event.type"
	if _, err := registry.Render(context.Background(), event, definition.TemplateID); !errors.Is(err, ErrTemplateEventMismatch) {
		t.Fatalf("expected exact event schema binding, got %v", err)
	}
	event = testTemplateEvent(`{"message":"hello"}`)
	event.Payload = json.RawMessage(`{"message":"changed"}`)
	if _, err := registry.Render(context.Background(), event, definition.TemplateID); !errors.Is(err, domain.ErrPayloadFingerprintMismatch) {
		t.Fatalf("expected payload fingerprint mismatch, got %v", err)
	}
}

func TestRegistryRejectsSubjectHeaderInjection(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	definition.SubjectTemplate = "{{.subject}}"
	definition.VariableBindings["subject"] = "/subject"
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}
	event := testTemplateEvent(`{"message":"hello","subject":"hello\r\nBcc:attacker@example.com"}`)
	if _, err := registry.Render(context.Background(), event, definition.TemplateID); !errors.Is(err, ErrInvalidTemplateSubject) {
		t.Fatalf("expected CRLF subject injection to be rejected, got %v", err)
	}
}

func TestRegistryRejectsAllUnicodeControlCharactersInSubject(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	definition.SubjectTemplate = "{{.subject}}"
	definition.VariableBindings["subject"] = "/subject"
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}

	for _, testCase := range []struct {
		name    string
		payload string
	}{
		{name: "C0 line feed", payload: `{"message":"hello","subject":"hello\nBcc:attacker@example.com"}`},
		{name: "DEL", payload: `{"message":"hello","subject":"hello\u007fheader"}`},
		{name: "C1 next line", payload: `{"message":"hello","subject":"hello\u0085header"}`},
		{name: "C1 application separator", payload: `{"message":"hello","subject":"hello\u009fheader"}`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := registry.Render(context.Background(), testTemplateEvent(testCase.payload), definition.TemplateID); !errors.Is(err, ErrInvalidTemplateSubject) {
				t.Fatalf("expected control character to be rejected, got %v", err)
			}
		})
	}
}

func TestRegistryEnforcesTemplateSourceLimit(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 16, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	if _, err := registry.Register(definition); !errors.Is(err, ErrTemplateResourceLimit) {
		t.Fatalf("expected template source byte limit error, got %v", err)
	}
}

func TestRegistryRejectsNilAndCancelledRenderContext(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 1024, MaxOutputBytes: 1024, MaxPayloadDepth: 4,
	})
	definition := baseDefinition(FormatText)
	if _, err := registry.Register(definition); err != nil {
		t.Fatal(err)
	}
	event := testTemplateEvent(`{"message":"hello"}`)
	if _, err := registry.Render(nil, event, definition.TemplateID); err == nil {
		t.Fatal("nil context must be rejected")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := registry.Render(ctx, event, definition.TemplateID); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context must be returned unchanged, got %v", err)
	}
}

type registryTemplateRepositoryStub struct {
	definition Definition
	digest     string
	found      bool
	err        error
}

func (s registryTemplateRepositoryStub) Save(context.Context, Definition) (string, bool, error) {
	return "", false, nil
}

func (s registryTemplateRepositoryStub) Get(context.Context, string) (Definition, string, bool, error) {
	return s.definition, s.digest, s.found, s.err
}

func TestRegistryLoadsExactImmutableVersionFromRepository(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 2048, MaxOutputBytes: 2048, MaxPayloadDepth: 8,
	})
	definition := baseDefinition(FormatText)
	digest, err := DefinitionDigest(definition)
	if err != nil {
		t.Fatal(err)
	}
	repository := registryTemplateRepositoryStub{definition: definition, digest: digest, found: true}
	if err := registry.LoadFromRepository(context.Background(), repository, definition.TemplateID); err != nil {
		t.Fatal(err)
	}
	if actual, found := registry.Digest(definition.TemplateID); !found || actual != digest {
		t.Fatalf("loaded registry digest mismatch: digest=%q found=%v", actual, found)
	}
	repository.found = false
	if err := registry.LoadFromRepository(context.Background(), repository, definition.TemplateID); !errors.Is(err, ErrUnknownTemplate) {
		t.Fatalf("missing exact version must not fall back: %v", err)
	}
	repository.found = true
	repository.digest = "different-digest"
	if err := registry.LoadFromRepository(context.Background(), repository, definition.TemplateID); err == nil {
		t.Fatal("repository digest mismatch must be rejected")
	}
}

func TestRegistryRepositoryLoadRejectsInvalidIdentityAndCancelledContext(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 2048, MaxOutputBytes: 2048, MaxPayloadDepth: 8,
	})
	definition := baseDefinition(FormatText)
	digest, err := DefinitionDigest(definition)
	if err != nil {
		t.Fatal(err)
	}
	repository := registryTemplateRepositoryStub{definition: definition, digest: digest, found: true}

	if err := registry.LoadFromRepository(context.Background(), nil, definition.TemplateID); !errors.Is(err, ErrRepositoryUnavailable) {
		t.Fatalf("nil repository must be rejected: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := registry.LoadFromRepository(ctx, repository, definition.TemplateID); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled load must return context error: %v", err)
	}

	wrongIdentity := definition
	wrongIdentity.TemplateID = "other-template"
	repository.definition = wrongIdentity
	if err := registry.LoadFromRepository(context.Background(), repository, definition.TemplateID); !errors.Is(err, ErrRepositoryDigestMismatch) {
		t.Fatalf("repository identity mismatch must fail closed: %v", err)
	}
	if _, found := registry.Digest(definition.TemplateID); found {
		t.Fatal("invalid repository record must not be registered")
	}
}

func TestRegistryRepositoryLoadIsIdempotentButImmutable(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 2048, MaxOutputBytes: 2048, MaxPayloadDepth: 8,
	})
	definition := baseDefinition(FormatText)
	digest, err := DefinitionDigest(definition)
	if err != nil {
		t.Fatal(err)
	}
	repository := registryTemplateRepositoryStub{definition: definition, digest: digest, found: true}
	for i := 0; i < 2; i++ {
		if err := registry.LoadFromRepository(context.Background(), repository, definition.TemplateID); err != nil {
			t.Fatalf("repeat exact-version load must be idempotent: %v", err)
		}
	}
	changed := definition
	changed.BodyTemplate = "changed {{.message}}"
	changedDigest, err := DefinitionDigest(changed)
	if err != nil {
		t.Fatal(err)
	}
	repository.definition = changed
	repository.digest = changedDigest
	if err := registry.LoadFromRepository(context.Background(), repository, definition.TemplateID); err != nil {
		t.Fatalf("current definition must overwrite previous registry entry: %v", err)
	}
	if actual, found := registry.Digest(definition.TemplateID); !found || actual != changedDigest {
		t.Fatalf("overwritten registry digest mismatch: digest=%q found=%v", actual, found)
	}
}

type registryTemplateRepositoryMap map[string]registryTemplateRepositoryStub

func (s registryTemplateRepositoryMap) Get(_ context.Context, templateID string) (Definition, string, bool, error) {
	record, _ := s[templateID]
	return record.definition, record.digest, record.found, record.err
}

func (s registryTemplateRepositoryMap) Save(context.Context, Definition) (string, bool, error) {
	return "", false, nil
}

func TestRegistryBatchRepositoryLoadIsAtomic(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 2048, MaxOutputBytes: 2048, MaxPayloadDepth: 8,
	})
	first := baseDefinition(FormatText)
	second := baseDefinition(FormatText)
	second.TemplateID = "template-2"
	firstDigest, err := DefinitionDigest(first)
	if err != nil {
		t.Fatal(err)
	}
	secondDigest, err := DefinitionDigest(second)
	if err != nil {
		t.Fatal(err)
	}
	repository := registryTemplateRepositoryMap{
		first.TemplateID:  {definition: first, digest: firstDigest, found: true},
		second.TemplateID: {definition: second, digest: "corrupt", found: true},
	}
	ids := []string{first.TemplateID, second.TemplateID}
	if err := registry.LoadIDsFromRepository(context.Background(), repository, ids); !errors.Is(err, ErrRepositoryDigestMismatch) {
		t.Fatalf("corrupt second record must fail batch: %v", err)
	}
	if _, found := registry.Digest(first.TemplateID); found {
		t.Fatal("failed batch must not leave its first template partially registered")
	}

	repository[second.TemplateID] = registryTemplateRepositoryStub{
		definition: second, digest: secondDigest, found: true,
	}
	if err := registry.LoadIDsFromRepository(context.Background(), repository, ids); err != nil {
		t.Fatalf("valid batch should load: %v", err)
	}
	if _, found := registry.Digest(first.TemplateID); !found {
		t.Fatal("first template was not loaded")
	}
	if _, found := registry.Digest(second.TemplateID); !found {
		t.Fatal("second template was not loaded")
	}
	if err := registry.LoadIDsFromRepository(context.Background(), repository, ids); err != nil {
		t.Fatalf("repeated identical batch should be idempotent: %v", err)
	}
}

func TestRegistryBatchRepositoryLoadOverwritesCurrentDefinition(t *testing.T) {
	registry := testTemplateRegistry(t, Limits{
		MaxTemplateBytes: 2048, MaxOutputBytes: 2048, MaxPayloadDepth: 8,
	})
	existing := baseDefinition(FormatText)
	if _, err := registry.Register(existing); err != nil {
		t.Fatal(err)
	}
	first := baseDefinition(FormatText)
	first.TemplateID = "template-new"
	changed := existing
	changed.BodyTemplate = "different {{.message}}"
	firstDigest, _ := DefinitionDigest(first)
	changedDigest, _ := DefinitionDigest(changed)
	repository := registryTemplateRepositoryMap{
		first.TemplateID:   {definition: first, digest: firstDigest, found: true},
		changed.TemplateID: {definition: changed, digest: changedDigest, found: true},
	}
	if err := registry.LoadIDsFromRepository(context.Background(), repository, []string{
		first.TemplateID, changed.TemplateID,
	}); err != nil {
		t.Fatalf("current batch load must overwrite existing template: %v", err)
	}
	if actual, found := registry.Digest(changed.TemplateID); !found || actual != changedDigest {
		t.Fatalf("existing template was not overwritten: digest=%q found=%v", actual, found)
	}
	if _, found := registry.Digest(first.TemplateID); !found {
		t.Fatal("new template was not registered")
	}
}
