package parameterschema

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/gowebpki/jcs"
	"github.com/santhosh-tekuri/jsonschema/v5"

	"example.com/stock-analysis-flow/internal/researchflow/template"
)

var (
	ErrSchemaNotFound         = errors.New("parameter schema not found")
	ErrInvalidSchema          = errors.New("invalid parameter schema")
	ErrInvalidParameters      = errors.New("invalid template parameters")
	ErrImmutableSchemaChanged = errors.New("immutable parameter schema changed")
)

type Definition struct {
	Ref      string
	Version  string
	Document json.RawMessage
}

// parameterSchemaURLPrefix is the only URL namespace a schema may reference.
// References are resolved from the same immutable Registry, never the network.
const parameterSchemaURLPrefix = "https://researchflow.invalid/parameter-schemas/"

var parameterSchemaRefRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// validParameterSchemaRef accepts registry identifiers and repository-relative
// schema paths, but rejects URL schemes and path traversal.
func validParameterSchemaRef(ref string) bool {
	if !parameterSchemaRefRE.MatchString(ref) {
		return false
	}
	return !strings.Contains(ref, "..") && !strings.Contains(ref, "//")
}

type Registry interface {
	Get(context.Context, string) (Definition, error)
}

type Validator struct {
	registry Registry
	mu       sync.RWMutex
	compiled map[string]compiledSchema
}

type compiledSchema struct {
	version     string
	fingerprint string
	schema      *jsonschema.Schema
}

func NewValidator(registry Registry) (*Validator, error) {
	if registry == nil {
		return nil, fmt.Errorf("%w: registry is required", ErrInvalidSchema)
	}
	return &Validator{registry: registry, compiled: make(map[string]compiledSchema)}, nil
}

func (v *Validator) Validate(ctx context.Context, ref string, parameters json.RawMessage) (template.ParameterSchemaSnapshot, error) {
	if strings.TrimSpace(ref) == "" {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: schema ref is empty", ErrInvalidSchema)
	}
	if !validParameterSchemaRef(ref) {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: schema ref %q is not a valid identifier", ErrInvalidSchema, ref)
	}
	trimmed := bytes.TrimSpace(parameters)
	if len(trimmed) == 0 || !json.Valid(trimmed) || trimmed[0] != '{' {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: parameters must be a JSON object", ErrInvalidParameters)
	}
	if _, err := jcs.Transform(trimmed); err != nil {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: parameters are not canonicalizable JSON: %v", ErrInvalidParameters, err)
	}
	definition, err := v.registry.Get(ctx, ref)
	if err != nil {
		if errors.Is(err, ErrSchemaNotFound) {
			return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: %s", ErrSchemaNotFound, ref)
		}
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("load parameter schema %q: %w", ref, err)
	}
	if definition.Ref != ref || strings.TrimSpace(definition.Version) == "" {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: registry returned mismatched ref or empty version", ErrInvalidSchema)
	}
	document := bytes.TrimSpace(definition.Document)
	if len(document) == 0 || !json.Valid(document) {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: schema document must be valid JSON", ErrInvalidSchema)
	}
	canonical, err := jcs.Transform(document)
	if err != nil {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: canonicalize schema: %v", ErrInvalidSchema, err)
	}
	sum := sha256.Sum256(canonical)
	fingerprint := hex.EncodeToString(sum[:])
	if err := validateRootSchema(document); err != nil {
		return template.ParameterSchemaSnapshot{}, err
	}

	v.mu.RLock()
	cached, exists := v.compiled[ref]
	v.mu.RUnlock()
	if exists {
		if cached.version != definition.Version || cached.fingerprint != fingerprint {
			return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: %s", ErrImmutableSchemaChanged, ref)
		}
		return v.validateInstance(ref, fingerprint, cached, trimmed)
	}

	schema, err := compileSchema(ctx, v.registry, ref, document)
	if err != nil {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: %s: %v", ErrInvalidSchema, ref, err)
	}
	candidate := compiledSchema{version: definition.Version, fingerprint: fingerprint, schema: schema}
	v.mu.Lock()
	if previous, ok := v.compiled[ref]; ok {
		if previous.version != definition.Version || previous.fingerprint != fingerprint {
			v.mu.Unlock()
			return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: %s", ErrImmutableSchemaChanged, ref)
		}
		candidate = previous
	} else {
		v.compiled[ref] = candidate
	}
	v.mu.Unlock()
	return v.validateInstance(ref, fingerprint, candidate, trimmed)
}

func (v *Validator) validateInstance(ref, fingerprint string, compiled compiledSchema, parameters []byte) (template.ParameterSchemaSnapshot, error) {
	decoder := json.NewDecoder(bytes.NewReader(parameters))
	decoder.UseNumber()
	var instance any
	if err := decoder.Decode(&instance); err != nil {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: decode parameters: %v", ErrInvalidParameters, err)
	}
	if err := compiled.schema.Validate(instance); err != nil {
		return template.ParameterSchemaSnapshot{}, fmt.Errorf("%w: %v", ErrInvalidParameters, err)
	}
	return template.ParameterSchemaSnapshot{Ref: ref, Version: compiled.version, Fingerprint: fingerprint}, nil
}

func compileSchema(ctx context.Context, registry Registry, ref string, document []byte) (*jsonschema.Schema, error) {
	schemaURL := parameterSchemaURLPrefix + ref
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	compiler.AssertFormat = true
	// Only same-Registry references are allowed. Network or arbitrary external
	// URLs remain disabled, so a published template cannot pull remote schemas.
	compiler.LoadURL = func(uri string) (io.ReadCloser, error) {
		if !strings.HasPrefix(uri, parameterSchemaURLPrefix) {
			return nil, fmt.Errorf("%w: external schema reference is disabled: %s", ErrInvalidSchema, uri)
		}
		referenced := strings.TrimPrefix(uri, parameterSchemaURLPrefix)
		if !validParameterSchemaRef(referenced) {
			return nil, fmt.Errorf("%w: invalid referenced schema %q", ErrInvalidSchema, referenced)
		}
		definition, err := registry.Get(ctx, referenced)
		if err != nil {
			return nil, fmt.Errorf("%w: referenced schema %q: %v", ErrInvalidSchema, referenced, err)
		}
		referencedDocument := bytes.TrimSpace(definition.Document)
		if definition.Ref != referenced || strings.TrimSpace(definition.Version) == "" ||
			len(referencedDocument) == 0 || !json.Valid(referencedDocument) {
			return nil, fmt.Errorf("%w: referenced schema %q identity is invalid", ErrInvalidSchema, referenced)
		}
		if err := validateRootSchema(referencedDocument); err != nil {
			return nil, fmt.Errorf("%w: referenced schema %q: %v", ErrInvalidSchema, referenced, err)
		}
		return io.NopCloser(bytes.NewReader(referencedDocument)), nil
	}
	if err := compiler.AddResource(schemaURL, bytes.NewReader(document)); err != nil {
		return nil, err
	}
	return compiler.Compile(schemaURL)
}

func validateRootSchema(document []byte) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(document, &root); err != nil {
		return fmt.Errorf("%w: decode schema root: %v", ErrInvalidSchema, err)
	}
	var rootType string
	if err := json.Unmarshal(root["type"], &rootType); err != nil || rootType != "object" {
		return fmt.Errorf("%w: root type must be object", ErrInvalidSchema)
	}
	var additionalProperties bool
	if err := json.Unmarshal(root["additionalProperties"], &additionalProperties); err != nil || additionalProperties {
		return fmt.Errorf("%w: root additionalProperties must be false", ErrInvalidSchema)
	}
	return nil
}
