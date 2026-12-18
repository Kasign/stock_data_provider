package bootstrap

import (
	"context"
	"encoding/json"
	"testing"

	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
)

func TestResearchflowRuntimeRejectsCancelledStartupContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newResearchflowRuntimeComponent(
		ctx, nil, serverconfig.ResearchflowCapacity{Configured: true, MaxWorkers: 1}, 1, nil,
	); err != context.Canceled {
		t.Fatalf("cancelled startup context was ignored: %v", err)
	}
}

type runtimeStagePortExecutorFunc func(context.Context, stageport.StageExecutionRequest) (stageport.StageExecutionResult, error)

func (f runtimeStagePortExecutorFunc) ExecuteStage(ctx context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
	return f(ctx, request)
}

func runtimeTestCapability(
	moduleCode, stageCode string,
	executor stageport.Executor,
	requirement *stageport.ServiceIdentityRequirement,
) stageport.ModuleCapabilities {
	validator := stageport.PayloadValidator(func(json.RawMessage) error { return nil })
	return stageport.ModuleCapabilities{
		ModuleCode: moduleCode,
		Stages: []stageport.StageCapability{{
			Registration:    stageport.Registration{StageCode: stageCode, Executor: executor},
			ServiceIdentity: requirement,
		}},
		OutputRegistries: []stageport.OutputRegistryDescriptor{{
			Version: "1.0.0",
			Entries: []stageport.OutputEntry{{
				StageCode: stageCode, OutputType: stageCode + ".output", SchemaVersion: "1.0.0",
				PayloadSchemaRef: stageCode + ".payload", QualitySummarySchemaRef: stageCode + ".quality",
				PayloadValidator: validator, QualitySummaryValidator: validator,
			}},
		}},
	}
}

func declaredIdentityCapabilities(executor stageport.Executor) []stageport.ModuleCapabilities {
	requirement := &stageport.ServiceIdentityRequirement{
		PrincipalRef: "quant", RequiredScopes: []string{platformsecurity.ScopeDataRead},
	}
	return []stageport.ModuleCapabilities{
		runtimeTestCapability("quant", "quant.sample", executor, requirement),
	}
}

func TestDeclaredServicePrincipalValidationRequiresAllDeclaredScopes(t *testing.T) {
	secret := platformconfig.NewEnvWithLookup(func(string) (string, bool) {
		return "0123456789abcdef0123456789abcdef", true
	}).Secret("TOKEN")
	principal, err := platformsecurity.PrincipalFromServiceCredential(platformsecurity.ServiceCredential{
		Name: "quant", Secret: secret, Scopes: []string{platformsecurity.ScopeDataRead},
	})
	if err != nil {
		t.Fatal(err)
	}
	executor := runtimeStagePortExecutorFunc(func(context.Context, stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
		return stageport.StageExecutionResult{}, nil
	})
	declarations := declaredIdentityCapabilities(executor)
	if err := validateDeclaredServicePrincipal(&principal, declarations); err != nil {
		t.Fatalf("valid declared service principal rejected: %v", err)
	}
	if err := validateDeclaredServicePrincipal(nil, declarations); err == nil {
		t.Fatal("missing service principal was accepted")
	}
	principal.Subject = "another-service"
	if err := validateDeclaredServicePrincipal(&principal, declarations); err == nil {
		t.Fatal("principal with the wrong declared identity was accepted")
	}
	principal.Subject = "quant"
	declarations[0].Stages[0].ServiceIdentity.RequiredScopes = []string{platformsecurity.ScopeDataRead, "data:quality"}
	if err := validateDeclaredServicePrincipal(&principal, declarations); err == nil {
		t.Fatal("principal missing one declared scope was accepted")
	}
}

func TestPrincipalStagePortExecutorInjectsIdentityOnlyForDeclaredStages(t *testing.T) {
	secret := platformconfig.NewEnvWithLookup(func(string) (string, bool) {
		return "0123456789abcdef0123456789abcdef", true
	}).Secret("TOKEN")
	principal, err := platformsecurity.PrincipalFromServiceCredential(platformsecurity.ServiceCredential{
		Name: "quant", Secret: secret, Scopes: []string{platformsecurity.ScopeDataRead},
	})
	if err != nil {
		t.Fatal(err)
	}
	quantCalls, newsCalls := 0, 0
	quantRequirement := &stageport.ServiceIdentityRequirement{
		PrincipalRef: "quant", RequiredScopes: []string{platformsecurity.ScopeDataRead},
	}
	declarations := []stageport.ModuleCapabilities{
		runtimeTestCapability("quant", "quant.sample", runtimeStagePortExecutorFunc(func(ctx context.Context, _ stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
			quantCalls++
			got, ok := platformsecurity.PrincipalFromContextValue(ctx)
			if !ok || got.Subject != "quant" || !containsServiceScope(got.Scopes, platformsecurity.ScopeDataRead) {
				t.Fatalf("declared Stage missing its service Principal: %+v, ok=%t", got, ok)
			}
			return stageport.StageExecutionResult{}, nil
		}), quantRequirement),
		runtimeTestCapability("news", "news.sample", runtimeStagePortExecutorFunc(func(ctx context.Context, _ stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
			newsCalls++
			if _, ok := platformsecurity.PrincipalFromContextValue(ctx); ok {
				t.Fatal("undeclared Stage unexpectedly inherited service Principal")
			}
			return stageport.StageExecutionResult{}, nil
		}), nil),
	}
	decorated, err := applyDeclaredServicePrincipal(declarations, &principal)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decorated[0].Stages[0].Registration.Executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{StageCode: "quant.sample"}); err != nil {
		t.Fatal(err)
	}
	if _, err := decorated[1].Stages[0].Registration.Executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{StageCode: "news.sample"}); err != nil {
		t.Fatal(err)
	}
	if quantCalls != 1 || newsCalls != 1 {
		t.Fatalf("Executor calls: quant=%d news=%d, want 1 each", quantCalls, newsCalls)
	}
}

func TestPrincipalStagePortExecutorRejectsMismatchedStageCode(t *testing.T) {
	calls := 0
	executor := principalStagePortExecutor{
		stageCode: "quant.sample",
		requirement: stageport.ServiceIdentityRequirement{
			PrincipalRef: "quant", RequiredScopes: []string{platformsecurity.ScopeDataRead},
		},
		principal: platformsecurity.Principal{
			Subject: "quant", Kind: platformsecurity.IdentityService,
			AuthMethod: platformsecurity.AuthMethodServiceBearer, Scopes: []string{platformsecurity.ScopeDataRead},
		},
		next: runtimeStagePortExecutorFunc(func(context.Context, stageport.StageExecutionRequest) (stageport.StageExecutionResult, error) {
			calls++
			return stageport.StageExecutionResult{}, nil
		}),
	}
	if _, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{StageCode: "news.sample"}); err == nil {
		t.Fatal("executor accepted a request for a different Stage Code")
	}
	if calls != 0 {
		t.Fatalf("underlying Executor calls = %d, want 0", calls)
	}
}
