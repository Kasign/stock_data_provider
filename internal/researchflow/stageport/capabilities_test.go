package stageport

import (
	"context"
	"encoding/json"
	"testing"
)

type capabilityTestExecutor struct{}

func (capabilityTestExecutor) ExecuteStage(context.Context, StageExecutionRequest) (StageExecutionResult, error) {
	return StageExecutionResult{}, nil
}

func validModuleCapabilities() ModuleCapabilities {
	return ModuleCapabilities{
		ModuleCode: "quant",
		Stages: []StageCapability{{
			Registration:       Registration{StageCode: "quant.sma20", Executor: capabilityTestExecutor{}},
			ResourcePolicyRefs: []string{QuantDailyBarsProvidersRef},
			ServiceIdentity: &ServiceIdentityRequirement{
				PrincipalRef:   "quant",
				RequiredScopes: []string{"data:read"},
			},
		}},
		OutputRegistries: []OutputRegistryDescriptor{{
			Version: "1.1.0",
			Entries: []OutputEntry{{
				StageCode: "quant.sma20", OutputType: "quant.sma20",
				SchemaVersion: "1.0.0", PayloadSchemaRef: "quant/sma20.json",
				QualitySummarySchemaRef: "quant/sma20-quality.json",
				PayloadValidator:        func(json.RawMessage) error { return nil },
				QualitySummaryValidator: func(json.RawMessage) error { return nil },
			}},
		}},
		ResourceInventories: []ResourceInventory{{
			PolicyRef: QuantDailyBarsProvidersRef,
			Kind:      ResourceInventoryProviderCodes,
			Values:    []string{"eastmoney"},
		}},
	}
}

func TestModuleCapabilitiesValidateCompleteStageContract(t *testing.T) {
	if err := validModuleCapabilities().Validate(); err != nil {
		t.Fatalf("valid module capabilities rejected: %v", err)
	}
}

func TestModuleCapabilitiesRejectInvalidComposition(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ModuleCapabilities)
	}{
		{
			name:   "empty module code",
			mutate: func(c *ModuleCapabilities) { c.ModuleCode = " " },
		},
		{
			name: "duplicate stage code",
			mutate: func(c *ModuleCapabilities) {
				c.Stages = append(c.Stages, c.Stages[0])
			},
		},
		{
			name: "missing executor",
			mutate: func(c *ModuleCapabilities) {
				c.Stages[0].Registration.Executor = nil
			},
		},
		{
			name: "output references unknown stage",
			mutate: func(c *ModuleCapabilities) {
				c.OutputRegistries[0].Entries[0].StageCode = "quant.unknown"
			},
		},
		{
			name: "duplicate output registry version",
			mutate: func(c *ModuleCapabilities) {
				c.OutputRegistries = append(c.OutputRegistries, c.OutputRegistries[0])
			},
		},
		{
			name: "missing resource inventory",
			mutate: func(c *ModuleCapabilities) {
				c.ResourceInventories = nil
			},
		},
		{
			name: "unknown resource inventory kind",
			mutate: func(c *ModuleCapabilities) {
				c.ResourceInventories[0].Kind = "unknown"
			},
		},
		{
			name: "missing identity principal reference",
			mutate: func(c *ModuleCapabilities) {
				c.Stages[0].ServiceIdentity.PrincipalRef = ""
			},
		},
		{
			name: "empty required scope",
			mutate: func(c *ModuleCapabilities) {
				c.Stages[0].ServiceIdentity.RequiredScopes = []string{" "}
			},
		},
		{
			name: "duplicate resource value",
			mutate: func(c *ModuleCapabilities) {
				c.ResourceInventories[0].Values = []string{"eastmoney", "eastmoney"}
			},
		},
		{
			name: "duplicate resource policy",
			mutate: func(c *ModuleCapabilities) {
				c.ResourceInventories = append(c.ResourceInventories, c.ResourceInventories[0])
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			capabilities := validModuleCapabilities()
			test.mutate(&capabilities)
			if err := capabilities.Validate(); err == nil {
				t.Fatal("expected invalid module capabilities to be rejected")
			}
		})
	}
}

func TestModuleCapabilitiesAllowDeclaredEmptyProviderInventory(t *testing.T) {
	capabilities := validModuleCapabilities()
	capabilities.ResourceInventories[0].Values = nil
	if err := capabilities.Validate(); err != nil {
		t.Fatalf("empty configured provider inventory must remain a valid declaration: %v", err)
	}
}
