package application

import (
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

type registryResolverTestRegistry struct {
	fingerprint string
}

func (registry registryResolverTestRegistry) Fingerprint() string { return registry.fingerprint }
func (registry registryResolverTestRegistry) Validate(stageoutput.Envelope, stageoutput.ValidationContext) error {
	return nil
}
func (registry registryResolverTestRegistry) Entry(string, string) (stageoutput.Entry, bool) {
	return stageoutput.Entry{}, false
}

func TestStageOutputRegistrySetResolvesCurrentRegistriesByFingerprint(t *testing.T) {
	first := registryResolverTestRegistry{fingerprint: "sha256:first"}
	second := registryResolverTestRegistry{fingerprint: "sha256:second"}
	set, err := NewStageOutputRegistrySet(first, second)
	if err != nil {
		t.Fatalf("NewStageOutputRegistrySet() error = %v", err)
	}
	for _, expected := range []registryResolverTestRegistry{first, second} {
		got, err := set.Resolve(expected.fingerprint)
		if err != nil || got.Fingerprint() != expected.fingerprint {
			t.Fatalf("Resolve(%q) = %v, %v", expected.fingerprint, got, err)
		}
	}
}

func TestStageOutputRegistrySetRejectsUnknownAndDuplicateFingerprints(t *testing.T) {
	first := registryResolverTestRegistry{fingerprint: "sha256:first"}
	second := registryResolverTestRegistry{fingerprint: "sha256:first"}
	set, err := NewStageOutputRegistrySet(first)
	if err != nil {
		t.Fatalf("NewStageOutputRegistrySet() error = %v", err)
	}
	if _, err := set.Resolve("sha256:unknown"); !errors.Is(err, ErrStageOutputRegistryNotFound) {
		t.Fatalf("Resolve(unknown) error = %v, want ErrStageOutputRegistryNotFound", err)
	}
	if _, err := NewStageOutputRegistrySet(first, second); !errors.Is(err, ErrInvalidStageOutputRegistrySet) {
		t.Fatalf("duplicate Registry fingerprint error = %v, want ErrInvalidStageOutputRegistrySet", err)
	}
	if _, err := NewStageOutputRegistrySet(nil); !errors.Is(err, ErrInvalidStageOutputRegistrySet) {
		t.Fatalf("nil Registry error = %v, want ErrInvalidStageOutputRegistrySet", err)
	}
}
