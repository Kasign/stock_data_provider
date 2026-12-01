package bootstrap

import (
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// ModuleOutputRegistries is the Researchflow-owned immutable Output Registry
// projection of one or more business-module capability declarations.
type ModuleOutputRegistries struct {
	byStage    map[string]*StageOutputRegistry
	registries []*StageOutputRegistry
}

// BuildModuleOutputRegistries validates module declarations and builds each
// declared Output Registry exactly once. A registry containing multiple Stage
// entries is shared by all of those Stages.
func BuildModuleOutputRegistries(declarations ...stageport.ModuleCapabilities) (*ModuleOutputRegistries, error) {
	result := &ModuleOutputRegistries{
		byStage: make(map[string]*StageOutputRegistry),
	}
	for _, declaration := range declarations {
		if err := declaration.Validate(); err != nil {
			return nil, fmt.Errorf("validate %s module capabilities: %w", declaration.ModuleCode, err)
		}
		for _, descriptor := range declaration.OutputRegistries {
			registry, err := BuildStageOutputRegistry(descriptor)
			if err != nil {
				return nil, fmt.Errorf("build %s Output Registry %q: %w", declaration.ModuleCode, descriptor.Version, err)
			}
			result.registries = append(result.registries, registry)
			for _, entry := range descriptor.Entries {
				if _, exists := result.byStage[entry.StageCode]; exists {
					return nil, fmt.Errorf("multiple modules declare Output Registry for Stage %q", entry.StageCode)
				}
				result.byStage[entry.StageCode] = registry
			}
		}
	}
	if len(result.registries) == 0 {
		return nil, errors.New("Researchflow module capability declarations contain no Output Registries")
	}
	return result, nil
}

// ForStage returns the immutable Registry associated with a declared Stage.
func (r *ModuleOutputRegistries) ForStage(stageCode string) (*StageOutputRegistry, bool) {
	if r == nil {
		return nil, false
	}
	registry, ok := r.byStage[stageCode]
	return registry, ok
}

// Registries returns a defensive slice copy for Registry Set construction.
func (r *ModuleOutputRegistries) Registries() []*StageOutputRegistry {
	if r == nil {
		return nil
	}
	return append([]*StageOutputRegistry(nil), r.registries...)
}

// BuildModuleStageExecutorDispatcher validates declarations and adapts their
// Stage Port executors into the Researchflow application Dispatcher.
func BuildModuleStageExecutorDispatcher(declarations ...stageport.ModuleCapabilities) (StageExecutor, error) {
	registrations := make([]StageExecutorRegistration, 0)
	for _, declaration := range declarations {
		if err := declaration.Validate(); err != nil {
			return nil, fmt.Errorf("validate %s module capabilities: %w", declaration.ModuleCode, err)
		}
		for _, capability := range declaration.Stages {
			registrations = append(registrations, StageExecutorRegistration{
				StageCode: capability.Registration.StageCode,
				Executor:  AdaptStagePortExecutor(capability.Registration.Executor),
			})
		}
	}
	if len(registrations) == 0 {
		return nil, errors.New("Researchflow module capability declarations contain no Stage Executors")
	}
	dispatcher, err := NewStageExecutorDispatcher(registrations...)
	if err != nil {
		return nil, fmt.Errorf("build Researchflow module Stage Executor dispatcher: %w", err)
	}
	return dispatcher, nil
}
