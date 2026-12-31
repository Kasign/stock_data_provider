package bootstrap

import (
	"context"
	"testing"

	"example.com/stock-analysis-flow/internal/notification/template"
)

type memoryCurrentTemplateRepository struct {
	definitions map[string]template.Definition
	digests     map[string]string
}

func newMemoryCurrentTemplateRepository() *memoryCurrentTemplateRepository {
	return &memoryCurrentTemplateRepository{
		definitions: make(map[string]template.Definition),
		digests:     make(map[string]string),
	}
}

func (r *memoryCurrentTemplateRepository) Save(_ context.Context, definition template.Definition) (string, bool, error) {
	digest, err := template.DefinitionDigest(definition)
	if err != nil {
		return "", false, err
	}
	if existing, ok := r.digests[definition.TemplateID]; ok && existing == digest {
		return existing, true, nil
	}
	r.definitions[definition.TemplateID] = definition
	r.digests[definition.TemplateID] = digest
	return digest, false, nil
}

func (r *memoryCurrentTemplateRepository) Get(_ context.Context, templateID string) (template.Definition, string, bool, error) {
	definition, ok := r.definitions[templateID]
	return definition, r.digests[templateID], ok, nil
}

func TestPublishCurrentTemplatesIsIdempotent(t *testing.T) {
	repository := newMemoryCurrentTemplateRepository()
	limits := template.Limits{MaxTemplateBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxPayloadDepth: 64}
	if err := publishCurrentTemplates(context.Background(), repository, limits); err != nil {
		t.Fatalf("publish current templates: %v", err)
	}
	if len(repository.definitions) != 3 {
		t.Fatalf("published template count = %d, want 3", len(repository.definitions))
	}
	if err := publishCurrentTemplates(context.Background(), repository, limits); err != nil {
		t.Fatalf("repeat current template publication: %v", err)
	}
	if len(repository.definitions) != 3 {
		t.Fatalf("repeat publication changed template count: %d", len(repository.definitions))
	}
}

func TestPublishCurrentTemplatesOverwritesExistingDefinition(t *testing.T) {
	repository := newMemoryCurrentTemplateRepository()
	definition := defaultTemplateDefinitions()[0]
	definition.BodyTemplate += " modified"
	digest, err := template.DefinitionDigest(definition)
	if err != nil {
		t.Fatal(err)
	}
	repository.definitions[definition.TemplateID] = definition
	repository.digests[definition.TemplateID] = digest

	limits := template.Limits{MaxTemplateBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxPayloadDepth: 64}
	if err := publishCurrentTemplates(context.Background(), repository, limits); err != nil {
		t.Fatalf("current code must overwrite existing template: %v", err)
	}
	loaded, loadedDigest, found, err := repository.Get(context.Background(), definition.TemplateID)
	if err != nil || !found {
		t.Fatalf("load overwritten template: found=%v err=%v", found, err)
	}
	expected := defaultTemplateDefinitions()[0]
	expectedDigest, err := template.DefinitionDigest(expected)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.BodyTemplate != expected.BodyTemplate || loadedDigest != expectedDigest {
		t.Fatalf("startup must persist current template definition: %+v digest=%q", loaded, loadedDigest)
	}
}
