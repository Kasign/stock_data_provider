package parameterschema

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type memoryRegistry struct {
	definition Definition
	err        error
}

func (r memoryRegistry) Get(_ context.Context, _ string) (Definition, error) {
	if r.err != nil {
		return Definition{}, r.err
	}
	return r.definition, nil
}

func testDefinition() Definition {
	return Definition{
		Ref: "stock-research-params", Version: "1",
		Document: json.RawMessage("{\"$schema\":\"https://json-schema.org/draft/2020-12/schema\",\"type\":\"object\",\"properties\":{\"symbol\":{\"type\":\"string\",\"minLength\":6,\"maxLength\":6},\"lookback_days\":{\"type\":\"integer\",\"minimum\":1,\"maximum\":250}},\"required\":[\"symbol\"],\"additionalProperties\":false}"),
	}
}

func TestValidatorAcceptsTypedParametersAndReturnsImmutableSnapshot(t *testing.T) {
	validator, err := NewValidator(memoryRegistry{definition: testDefinition()})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := validator.Validate(context.Background(), "stock-research-params", json.RawMessage("{\"symbol\":\"600000\",\"lookback_days\":60}"))
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Ref != "stock-research-params" || snapshot.Fingerprint != "7b82c379f72297871193074939a937b5a4d61ceab879df392d277cd623e0c2c4" {
		t.Fatalf("unexpected schema snapshot: %#v", snapshot)
	}
}

func TestValidatorRejectsMissingWrongTypeAndUnknownFields(t *testing.T) {
	validator, _ := NewValidator(memoryRegistry{definition: testDefinition()})
	cases := []string{
		"{\"lookback_days\":60}",
		"{\"symbol\":600000}",
		"{\"symbol\":\"600000\",\"unknown\":true}",
		"{\"symbol\":\"600000\",\"lookback_days\":0}",
	}
	for _, input := range cases {
		if _, err := validator.Validate(context.Background(), "stock-research-params", json.RawMessage(input)); !errors.Is(err, ErrInvalidParameters) {
			t.Errorf("expected invalid parameters for %s, got %v", input, err)
		}
	}
}

func TestValidatorRejectsMalformedAndOpenRootSchema(t *testing.T) {
	for _, document := range []string{
		"{\"type\":\"object\",\"additionalProperties\":false,\"properties\":",
		"{\"type\":\"object\",\"properties\":{\"symbol\":{\"type\":\"string\"}}}",
		"{\"type\":\"array\",\"additionalProperties\":false}",
	} {
		validator, _ := NewValidator(memoryRegistry{definition: Definition{Ref: "schema", Document: json.RawMessage(document)}})
		if _, err := validator.Validate(context.Background(), "schema", json.RawMessage("{}")); !errors.Is(err, ErrInvalidSchema) {
			t.Errorf("expected invalid schema for %s, got %v", document, err)
		}
	}
}

func TestValidatorRejectsRegistryIdentityMismatch(t *testing.T) {
	validator, _ := NewValidator(memoryRegistry{definition: Definition{Ref: "other", Document: testDefinition().Document}})
	if _, err := validator.Validate(context.Background(), "stock-research-params", json.RawMessage("{\"symbol\":\"600000\"}")); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("expected registry identity mismatch, got %v", err)
	}
}

func TestValidatorRejectsMutationOfImmutableRef(t *testing.T) {
	registry := mutableRegistry{definition: testDefinition()}
	validator, _ := NewValidator(&registry)
	if _, err := validator.Validate(context.Background(), "stock-research-params", json.RawMessage("{\"symbol\":\"600000\"}")); err != nil {
		t.Fatal(err)
	}
	registry.definition.Document = json.RawMessage(`{"type":"object","additionalProperties":false}`)
	if _, err := validator.Validate(context.Background(), "stock-research-params", json.RawMessage("{\"symbol\":\"600000\"}")); !errors.Is(err, ErrImmutableSchemaChanged) {
		t.Fatalf("expected immutable schema change rejection, got %v", err)
	}
}

type mutableRegistry struct{ definition Definition }

func (r *mutableRegistry) Get(_ context.Context, _ string) (Definition, error) {
	return r.definition, nil
}

func TestValidatorRejectsRemoteRefs(t *testing.T) {
	definition := testDefinition()
	definition.Document = json.RawMessage("{\"$schema\":\"https://json-schema.org/draft/2020-12/schema\",\"type\":\"object\",\"properties\":{\"nested\":{\"$ref\":\"https://example.com/schema.json\"}},\"additionalProperties\":false}")
	validator, _ := NewValidator(memoryRegistry{definition: definition})
	if _, err := validator.Validate(context.Background(), definition.Ref, json.RawMessage("{}")); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("expected external ref rejection, got %v", err)
	}
}

func TestValidatorRejectsDuplicateKeysAndNonObjectParameters(t *testing.T) {
	validator, _ := NewValidator(memoryRegistry{definition: testDefinition()})
	for _, input := range []string{
		"{\"symbol\":\"600000\",\"symbol\":\"000001\"}",
		"[]",
		"null",
		"",
	} {
		if _, err := validator.Validate(context.Background(), "stock-research-params", json.RawMessage(input)); !errors.Is(err, ErrInvalidParameters) {
			t.Errorf("expected invalid parameters for %q, got %v", input, err)
		}
	}
}

func TestValidatorPreservesRegistryAvailabilityError(t *testing.T) {
	registryErr := errors.New("registry temporarily unavailable")
	validator, _ := NewValidator(memoryRegistry{err: registryErr})
	if _, err := validator.Validate(context.Background(), "stock-research-params", json.RawMessage("{\"symbol\":\"600000\"}")); !errors.Is(err, registryErr) {
		t.Fatalf("registry availability error was not preserved: %v", err)
	}
}

type mapRegistry map[string]Definition

func (r mapRegistry) Get(_ context.Context, ref string) (Definition, error) {
	if definition, ok := r[ref]; ok {
		return definition, nil
	}
	return Definition{}, ErrSchemaNotFound
}

func referencedSchemas() mapRegistry {
	refPrefix := "https://researchflow.invalid/parameter-schemas/"
	return mapRegistry{
		"parent-params": {
			Ref: "parent-params", Version: "1",
			Document: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"properties":{"stages":{"$ref":"` + refPrefix + `child-params"}},"required":["stages"]}`),
		},
		"child-params": {
			Ref: "child-params", Version: "1",
			Document: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"properties":{"symbol":{"type":"string","minLength":6}},"required":["symbol"]}`),
		},
	}
}

func TestValidatorResolvesSameRegistrySchemaReferences(t *testing.T) {
	validator, err := NewValidator(referencedSchemas())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), "parent-params", json.RawMessage(`{"stages":{"symbol":"600000"}}`)); err != nil {
		t.Fatalf("same-registry reference must resolve: %v", err)
	}
	if _, err := validator.Validate(context.Background(), "parent-params", json.RawMessage(`{"stages":{"symbol":"6"}}`)); !errors.Is(err, ErrInvalidParameters) {
		t.Fatalf("referenced schema constraints must apply, got %v", err)
	}
}

func TestValidatorRejectsExternalSchemaReferences(t *testing.T) {
	registry := mapRegistry{
		"parent-params": {
			Ref: "parent-params", Version: "1",
			Document: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"properties":{"stages":{"$ref":"https://example.invalid/schema.json"}},"required":["stages"]}`),
		},
	}
	validator, _ := NewValidator(registry)
	if _, err := validator.Validate(context.Background(), "parent-params", json.RawMessage(`{"stages":{}}`)); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("external schema URL must be rejected, got %v", err)
	}
}

func TestValidatorRejectsMissingReferencedSchema(t *testing.T) {
	registry := referencedSchemas()
	delete(registry, "child-params")
	validator, _ := NewValidator(registry)
	if _, err := validator.Validate(context.Background(), "parent-params", json.RawMessage(`{"stages":{"symbol":"600000"}}`)); !errors.Is(err, ErrInvalidSchema) {
		t.Fatalf("missing referenced schema must fail closed, got %v", err)
	}
}

// Recursive $ref is legal in JSON Schema; the point is that same-registry
// resolution terminates instead of walking the network or hanging.
func TestValidatorHandlesRecursiveSchemaReferencesWithoutHanging(t *testing.T) {
	refPrefix := "https://researchflow.invalid/parameter-schemas/"
	registry := mapRegistry{
		"a-params": {
			Ref: "a-params", Version: "1",
			Document: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"properties":{"next":{"$ref":"` + refPrefix + `b-params"}}}`),
		},
		"b-params": {
			Ref: "b-params", Version: "1",
			Document: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"properties":{"next":{"$ref":"` + refPrefix + `a-params"}}}`),
		},
	}
	validator, _ := NewValidator(registry)
	if _, err := validator.Validate(context.Background(), "a-params", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("recursive schema must compile without hanging: %v", err)
	}
}
