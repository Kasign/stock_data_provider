package bootstrap

import (
	"context"
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/notification/template"
)

type initialTemplateKey struct {
	id      string
	version int64
}

type memoryInitialTemplateRepository struct {
	definitions map[initialTemplateKey]template.Definition
	digests     map[initialTemplateKey]string
}

func newMemoryInitialTemplateRepository() *memoryInitialTemplateRepository {
	return &memoryInitialTemplateRepository{
		definitions: make(map[initialTemplateKey]template.Definition),
		digests:     make(map[initialTemplateKey]string),
	}
}

func (r *memoryInitialTemplateRepository) Create(_ context.Context, definition template.Definition) (string, bool, error) {
	digest, err := template.DefinitionDigest(definition)
	if err != nil {
		return "", false, err
	}
	key := initialTemplateKey{id: definition.TemplateID, version: definition.Version}
	if existing, ok := r.digests[key]; ok {
		if existing != digest {
			return "", false, template.ErrTemplateImmutable
		}
		return existing, true, nil
	}
	r.definitions[key] = definition
	r.digests[key] = digest
	return digest, false, nil
}

func (r *memoryInitialTemplateRepository) Get(_ context.Context, templateID string, version int64) (template.Definition, string, bool, error) {
	key := initialTemplateKey{id: templateID, version: version}
	definition, ok := r.definitions[key]
	return definition, r.digests[key], ok, nil
}

func TestPublishInitialTemplatesIsIdempotent(t *testing.T) {
	repository := newMemoryInitialTemplateRepository()
	limits := template.Limits{MaxTemplateBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxPayloadDepth: 64}
	if err := publishInitialTemplates(context.Background(), repository, limits); err != nil {
		t.Fatalf("publish initial templates: %v", err)
	}
	if len(repository.definitions) != 3 {
		t.Fatalf("published template count = %d, want 3", len(repository.definitions))
	}
	if err := publishInitialTemplates(context.Background(), repository, limits); err != nil {
		t.Fatalf("repeat initial template publication: %v", err)
	}
	if len(repository.definitions) != 3 {
		t.Fatalf("repeat publication changed template count: %d", len(repository.definitions))
	}
}

func TestPublishInitialTemplatesRejectsImmutableVersionConflict(t *testing.T) {
	repository := newMemoryInitialTemplateRepository()
	definition := defaultTemplateDefinitions()[0]
	definition.BodyTemplate += " modified"
	digest, err := template.DefinitionDigest(definition)
	if err != nil {
		t.Fatal(err)
	}
	key := initialTemplateKey{id: definition.TemplateID, version: definition.Version}
	repository.definitions[key] = definition
	repository.digests[key] = digest

	limits := template.Limits{MaxTemplateBytes: 64 << 10, MaxOutputBytes: 64 << 10, MaxPayloadDepth: 64}
	if err := publishInitialTemplates(context.Background(), repository, limits); !errors.Is(err, template.ErrTemplateImmutable) {
		t.Fatalf("different existing immutable version must fail, got %v", err)
	}
}
