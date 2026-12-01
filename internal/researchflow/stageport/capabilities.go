package stageport

import (
	"errors"
	"fmt"
	"strings"
)

var ErrInvalidModuleCapabilities = errors.New("invalid Researchflow module Stage capabilities")

type ResourceInventoryKind string

const (
	ResourceInventoryProviderCodes      ResourceInventoryKind = "provider_codes"
	ResourceInventorySourceEndpointRefs ResourceInventoryKind = "source_endpoint_refs"
)

// ResourceInventory is the module-owned, successfully assembled inventory
// from which Researchflow creates an immutable Run ResourcePolicy snapshot.
// Empty Values is valid: it records that the resource policy is declared but
// the module currently has no configured resource of that kind.
type ResourceInventory struct {
	PolicyRef string
	Kind      ResourceInventoryKind
	Values    []string
}

// ServiceIdentityRequirement describes trusted service identity metadata
// without depending on Platform's concrete Principal type.
type ServiceIdentityRequirement struct {
	PrincipalRef   string
	RequiredScopes []string
}

// StageCapability combines one public Stage executor registration with the
// resources and trusted service identity required by that Stage.
type StageCapability struct {
	Registration       Registration
	ResourcePolicyRefs []string
	ServiceIdentity    *ServiceIdentityRequirement
}

// ModuleCapabilities is the complete Researchflow-facing Stage capability
// declaration owned and assembled by one business module.
type ModuleCapabilities struct {
	ModuleCode         string
	Stages             []StageCapability
	OutputRegistries   []OutputRegistryDescriptor
	ResourceInventories []ResourceInventory
}

// Validate rejects incomplete or ambiguous capability declarations before
// Researchflow publishes templates or starts the Runtime.
func (c ModuleCapabilities) Validate() error {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{}, args...)...)
	}
	if strings.TrimSpace(c.ModuleCode) == "" || c.ModuleCode != strings.TrimSpace(c.ModuleCode) {
		return invalid("ModuleCode is required and must be trimmed")
	}
	if len(c.Stages) == 0 {
		return invalid("module %q declares no Stage capabilities", c.ModuleCode)
	}

	stages := make(map[string]struct{}, len(c.Stages))
	for index, capability := range c.Stages {
		code := capability.Registration.StageCode
		if strings.TrimSpace(code) == "" || code != strings.TrimSpace(code) {
			return invalid("module %q Stage[%d] has an invalid Stage Code", c.ModuleCode, index)
		}
		if capability.Registration.Executor == nil {
			return invalid("module %q Stage %q has no Executor", c.ModuleCode, code)
		}
		if _, exists := stages[code]; exists {
			return invalid("module %q declares duplicate Stage Code %q", c.ModuleCode, code)
		}
		stages[code] = struct{}{}

		resourceRefs := make(map[string]struct{}, len(capability.ResourcePolicyRefs))
		for _, ref := range capability.ResourcePolicyRefs {
			if strings.TrimSpace(ref) == "" || ref != strings.TrimSpace(ref) {
				return invalid("module %q Stage %q has an invalid ResourcePolicy ref", c.ModuleCode, code)
			}
			if _, exists := resourceRefs[ref]; exists {
				return invalid("module %q Stage %q repeats ResourcePolicy ref %q", c.ModuleCode, code, ref)
			}
			resourceRefs[ref] = struct{}{}
		}
		if identity := capability.ServiceIdentity; identity != nil {
			if strings.TrimSpace(identity.PrincipalRef) == "" || identity.PrincipalRef != strings.TrimSpace(identity.PrincipalRef) {
				return invalid("module %q Stage %q has an invalid service Principal ref", c.ModuleCode, code)
			}
			if len(identity.RequiredScopes) == 0 {
				return invalid("module %q Stage %q service identity declares no required Scope", c.ModuleCode, code)
			}
			scopes := make(map[string]struct{}, len(identity.RequiredScopes))
			for _, scope := range identity.RequiredScopes {
				if strings.TrimSpace(scope) == "" || scope != strings.TrimSpace(scope) {
					return invalid("module %q Stage %q has an invalid required Scope", c.ModuleCode, code)
				}
				if _, exists := scopes[scope]; exists {
					return invalid("module %q Stage %q repeats required Scope %q", c.ModuleCode, code, scope)
				}
				scopes[scope] = struct{}{}
			}
		}
	}

	inventories := make(map[string]ResourceInventory, len(c.ResourceInventories))
	for index, inventory := range c.ResourceInventories {
		if strings.TrimSpace(inventory.PolicyRef) == "" || inventory.PolicyRef != strings.TrimSpace(inventory.PolicyRef) {
			return invalid("module %q ResourceInventory[%d] has an invalid PolicyRef", c.ModuleCode, index)
		}
		if _, exists := inventories[inventory.PolicyRef]; exists {
			return invalid("module %q repeats ResourceInventory %q", c.ModuleCode, inventory.PolicyRef)
		}
		switch inventory.Kind {
		case ResourceInventoryProviderCodes:
			for _, value := range inventory.Values {
				if !providerCodePattern.MatchString(value) {
					return invalid("module %q ResourceInventory %q has an invalid Provider Code", c.ModuleCode, inventory.PolicyRef)
				}
			}
		case ResourceInventorySourceEndpointRefs:
			for _, value := range inventory.Values {
				if !sourceEndpointRefPattern.MatchString(value) {
					return invalid("module %q ResourceInventory %q has an invalid Source/Endpoint ref", c.ModuleCode, inventory.PolicyRef)
				}
			}
		default:
			return invalid("module %q ResourceInventory %q has an unsupported kind %q", c.ModuleCode, inventory.PolicyRef, inventory.Kind)
		}
		values := make(map[string]struct{}, len(inventory.Values))
		for _, value := range inventory.Values {
			if _, exists := values[value]; exists {
				return invalid("module %q ResourceInventory %q contains duplicate value %q", c.ModuleCode, inventory.PolicyRef, value)
			}
			values[value] = struct{}{}
		}
		inventories[inventory.PolicyRef] = inventory
	}

	referencedInventories := make(map[string]struct{}, len(inventories))
	for _, capability := range c.Stages {
		for _, ref := range capability.ResourcePolicyRefs {
			if _, exists := inventories[ref]; !exists {
				return invalid("module %q Stage %q references undeclared ResourcePolicy inventory %q", c.ModuleCode, capability.Registration.StageCode, ref)
			}
			referencedInventories[ref] = struct{}{}
		}
	}
	if len(referencedInventories) != len(inventories) {
		return invalid("module %q declares an unused ResourceInventory", c.ModuleCode)
	}

	versions := make(map[string]struct{}, len(c.OutputRegistries))
	outputStages := make(map[string]struct{}, len(stages))
	for index, descriptor := range c.OutputRegistries {
		version := descriptor.Version
		if strings.TrimSpace(version) == "" || version != strings.TrimSpace(version) || len(descriptor.Entries) == 0 {
			return invalid("module %q OutputRegistry[%d] has an invalid version or no entries", c.ModuleCode, index)
		}
		if _, exists := versions[version]; exists {
			return invalid("module %q repeats OutputRegistry version %q", c.ModuleCode, version)
		}
		versions[version] = struct{}{}
		entries := make(map[string]struct{}, len(descriptor.Entries))
		for _, entry := range descriptor.Entries {
			if _, exists := stages[entry.StageCode]; !exists {
				return invalid("module %q OutputRegistry %q references unknown Stage %q", c.ModuleCode, version, entry.StageCode)
			}
			if _, exists := entries[entry.StageCode]; exists {
				return invalid("module %q OutputRegistry %q repeats Stage %q", c.ModuleCode, version, entry.StageCode)
			}
			if strings.TrimSpace(entry.OutputType) == "" || strings.TrimSpace(entry.SchemaVersion) == "" ||
				strings.TrimSpace(entry.PayloadSchemaRef) == "" || strings.TrimSpace(entry.QualitySummarySchemaRef) == "" ||
				entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
				return invalid("module %q OutputRegistry %q Stage %q has an incomplete output contract", c.ModuleCode, version, entry.StageCode)
			}
			entries[entry.StageCode] = struct{}{}
			outputStages[entry.StageCode] = struct{}{}
		}
	}
	for code := range stages {
		if _, exists := outputStages[code]; !exists {
			return invalid("module %q Stage %q has no OutputRegistry descriptor", c.ModuleCode, code)
		}
	}
	return nil
}
