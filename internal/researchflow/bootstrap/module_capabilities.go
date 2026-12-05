package bootstrap

import (
	"context"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/execution"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// stageOutputRegistry keeps the concrete Registry implementation private to Researchflow Bootstrap.
type stageOutputRegistry = stageoutput.Registry

// moduleOutputRegistries is the private immutable Registry projection of module declarations.
type moduleOutputRegistries struct {
	byStage    map[string]*stageOutputRegistry
	registries []*stageOutputRegistry
}

// buildModuleOutputRegistries validates module declarations and builds each
// declared Output Registry exactly once. A registry containing multiple Stage
// entries is shared by all of those Stages.
func buildModuleOutputRegistries(declarations ...stageport.ModuleCapabilities) (*moduleOutputRegistries, error) {
	if err := validateModuleDeclarations(declarations); err != nil {
		return nil, err
	}
	result := &moduleOutputRegistries{
		byStage: make(map[string]*stageOutputRegistry),
	}
	for _, declaration := range declarations {
		for _, descriptor := range declaration.OutputRegistries {
			registry, err := application.BuildStageOutputRegistry(descriptor)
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
func (r *moduleOutputRegistries) forStage(stageCode string) (*stageOutputRegistry, bool) {
	if r == nil {
		return nil, false
	}
	registry, ok := r.byStage[stageCode]
	return registry, ok
}

// Registries returns a defensive slice copy for Registry Set construction.
func (r *moduleOutputRegistries) all() []*stageOutputRegistry {
	if r == nil {
		return nil
	}
	return append([]*stageOutputRegistry(nil), r.registries...)
}

// ModuleStageExecutor is an opaque handle to the module capability dispatcher.
// Its execution method and Researchflow Application request/result types remain
// private to the Researchflow Bootstrap boundary.
type ModuleStageExecutor struct {
	executor application.StageExecutor
}

// BuildModuleStageExecutorDispatcher validates declarations and adapts their
// Stage Port executors into the Researchflow application Dispatcher. The returned
// handle deliberately exposes no method that leaks Application or Domain types.
func BuildModuleStageExecutorDispatcher(declarations ...stageport.ModuleCapabilities) (*ModuleStageExecutor, error) {
	if err := validateModuleDeclarations(declarations); err != nil {
		return nil, err
	}
	registrations := make([]application.StageExecutorRegistration, 0)
	for _, declaration := range declarations {
		for _, capability := range declaration.Stages {
			registrations = append(registrations, application.StageExecutorRegistration{
				StageCode: capability.Registration.StageCode,
				Executor:  application.AdaptStagePortExecutor(capability.Registration.Executor),
			})
		}
	}
	if len(registrations) == 0 {
		return nil, errors.New("Researchflow module capability declarations contain no Stage Executors")
	}
	dispatcher, err := execution.NewStageExecutorDispatcher(registrations...)
	if err != nil {
		return nil, fmt.Errorf("build Researchflow module Stage Executor dispatcher: %w", err)
	}
	return &ModuleStageExecutor{executor: dispatcher}, nil
}

// ModuleResourcePolicies is the Researchflow-owned projection of configured
// resource inventories declared by business modules.
type ModuleResourcePolicies struct {
	registry *resourcepolicy.Registry
	resolver application.ResourcePolicyResolver
}

type moduleResourcePolicyResolver struct {
	registry                *resourcepolicy.Registry
	providerCodesByRef      map[string][]string
	sourceEndpointRefsByRef map[string][]string
	compositeByRef          map[string]compositeResourceInventory
}

type compositeResourceInventory struct {
	providerCodes      []string
	sourceEndpointRefs []string
}

// Resolve creates a Run-time immutable snapshot from the exact assembled inventory.
// An absent inventory is not treated as an empty one: it is an undeclared policy.
func (r *moduleResourcePolicyResolver) Resolve(ctx context.Context, ref string) (resourcepolicy.Snapshot, error) {
	if r == nil || r.registry == nil || ctx == nil {
		return resourcepolicy.Snapshot{}, errors.New("Researchflow module ResourcePolicy resolver is unavailable")
	}
	if err := ctx.Err(); err != nil {
		return resourcepolicy.Snapshot{}, err
	}
	if composite, exists := r.compositeByRef[ref]; exists {
		return r.registry.ResolveComposite(
			ref, append([]string(nil), composite.providerCodes...),
			append([]string(nil), composite.sourceEndpointRefs...),
		)
	}
	if refs, exists := r.sourceEndpointRefsByRef[ref]; exists {
		return r.registry.ResolveSourceEndpoints(ref, append([]string(nil), refs...))
	}
	codes, exists := r.providerCodesByRef[ref]
	if !exists {
		return resourcepolicy.Snapshot{}, fmt.Errorf("%w: %s", resourcepolicy.ErrPolicyNotFound, ref)
	}
	return r.registry.Resolve(ref, append([]string(nil), codes...))
}

// BuildModuleResourcePolicies validates declarations and aggregates their
// ResourcePolicy inventories without exposing module-specific policy assembly to Server.
func BuildModuleResourcePolicies(declarations ...stageport.ModuleCapabilities) (*ModuleResourcePolicies, error) {
	registry, err := resourcepolicy.NewRegistry()
	if err != nil {
		return nil, fmt.Errorf("create Researchflow ResourcePolicy Registry: %w", err)
	}
	if len(declarations) == 0 {
		return nil, errors.New("Researchflow module ResourcePolicy declarations are empty")
	}
	providers := make(map[string][]string)
	sources := make(map[string][]string)
	seenPolicyRefs := make(map[string]struct{})
	if err := validateModuleDeclarations(declarations); err != nil {
		return nil, err
	}
	for _, declaration := range declarations {
		for _, inventory := range declaration.ResourceInventories {
			if _, exists := seenPolicyRefs[inventory.PolicyRef]; exists {
				return nil, fmt.Errorf("multiple modules declare ResourcePolicy inventory %q", inventory.PolicyRef)
			}
			seenPolicyRefs[inventory.PolicyRef] = struct{}{}
			switch inventory.Kind {
			case stageport.ResourceInventoryProviderCodes:
				_, resolveErr := registry.Resolve(inventory.PolicyRef, append([]string(nil), inventory.Values...))
				if resolveErr != nil && !errors.Is(resolveErr, resourcepolicy.ErrNoProviders) {
					return nil, fmt.Errorf("validate %s Provider inventory %q: %w", declaration.ModuleCode, inventory.PolicyRef, resolveErr)
				}
				providers[inventory.PolicyRef] = append([]string(nil), inventory.Values...)
			case stageport.ResourceInventorySourceEndpointRefs:
				if _, resolveErr := registry.ResolveSourceEndpoints(inventory.PolicyRef, append([]string(nil), inventory.Values...)); resolveErr != nil {
					return nil, fmt.Errorf("validate %s Source/Endpoint inventory %q: %w", declaration.ModuleCode, inventory.PolicyRef, resolveErr)
				}
				sources[inventory.PolicyRef] = append([]string(nil), inventory.Values...)
			default:
				return nil, fmt.Errorf("module %q declares unsupported ResourceInventory kind %q", declaration.ModuleCode, inventory.Kind)
			}
		}
	}
	resolver := &moduleResourcePolicyResolver{
		registry: registry, providerCodesByRef: providers, sourceEndpointRefsByRef: sources,
		compositeByRef: make(map[string]compositeResourceInventory),
	}
	// A report-bearing template needs both the trusted Feed catalog and the
	// DailyBars provider set. The composite policy exists only when both module
	// inventories were actually assembled.
	if feedSources, hasFeed := sources[stageport.NewsFeedConfiguredSourcesRef]; hasFeed {
		if quantProviders, hasQuant := providers[stageport.QuantDailyBarsProvidersRef]; hasQuant {
			if _, resolveErr := registry.ResolveComposite(
				resourcepolicy.ReportResearchCompositeRef, quantProviders, feedSources,
			); resolveErr != nil {
				return nil, fmt.Errorf("validate composite report research inventory: %w", resolveErr)
			}
			resolver.compositeByRef[resourcepolicy.ReportResearchCompositeRef] = compositeResourceInventory{
				providerCodes:      append([]string(nil), quantProviders...),
				sourceEndpointRefs: append([]string(nil), feedSources...),
			}
		}
	}
	return &ModuleResourcePolicies{registry: registry, resolver: resolver}, nil
}

// validateModuleDeclarations rejects empty, invalid or repeated module declarations
// before Researchflow combines module-owned capabilities.
func validateModuleDeclarations(declarations []stageport.ModuleCapabilities) error {
	if len(declarations) == 0 {
		return errors.New("Researchflow module capability declarations are empty")
	}
	seen := make(map[string]struct{}, len(declarations))
	for _, declaration := range declarations {
		if _, exists := seen[declaration.ModuleCode]; exists {
			return fmt.Errorf("duplicate Researchflow module capability declaration %q", declaration.ModuleCode)
		}
		seen[declaration.ModuleCode] = struct{}{}
		if err := declaration.Validate(); err != nil {
			return fmt.Errorf("validate %s module capabilities: %w", declaration.ModuleCode, err)
		}
	}
	return nil
}
