package application

import (
	"errors"
	"fmt"
	"strings"

	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

var (
	ErrInvalidStageOutputRegistrySet = errors.New("invalid Researchflow Stage Output Registry set")
	ErrStageOutputRegistryNotFound   = errors.New("Researchflow Stage Output Registry fingerprint not found")
)

// StageOutputRegistrySet indexes the current immutable registries by content fingerprint.
// The set contains only the current registries; it does not retain historical versions.
type StageOutputRegistrySet struct {
	registries map[string]StageOutputRegistry
}

func NewStageOutputRegistrySet(registries ...StageOutputRegistry) (*StageOutputRegistrySet, error) {
	if len(registries) == 0 {
		return nil, ErrInvalidStageOutputRegistrySet
	}
	set := &StageOutputRegistrySet{registries: make(map[string]StageOutputRegistry, len(registries))}
	for _, registry := range registries {
		if registry == nil || strings.TrimSpace(registry.Fingerprint()) == "" {
			return nil, ErrInvalidStageOutputRegistrySet
		}
		fingerprint := registry.Fingerprint()
		if _, exists := set.registries[fingerprint]; exists {
			return nil, fmt.Errorf("%w: duplicate fingerprint %q", ErrInvalidStageOutputRegistrySet, fingerprint)
		}
		set.registries[fingerprint] = registry
	}
	return set, nil
}

func (set *StageOutputRegistrySet) Resolve(fingerprint string) (StageOutputRegistry, error) {
	if set == nil || strings.TrimSpace(fingerprint) == "" {
		return nil, ErrStageOutputRegistryNotFound
	}
	registry, exists := set.registries[fingerprint]
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrStageOutputRegistryNotFound, fingerprint)
	}
	return registry, nil
}

var _ StageOutputRegistryResolver = (*StageOutputRegistrySet)(nil)
var _ StageOutputRegistry = (*stageoutput.Registry)(nil)
