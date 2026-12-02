package bootstrap

import (
	"context"
	"testing"

	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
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

type runtimeStageExecutorFunc func(context.Context, researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error)

func (f runtimeStageExecutorFunc) ExecuteStage(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
	return f(ctx, request)
}

func quantIdentityRequirements() map[string]stageport.ServiceIdentityRequirement {
	requirement := stageport.ServiceIdentityRequirement{
		PrincipalRef: "quant", RequiredScopes: []string{platformsecurity.ScopeDataRead},
	}
	return map[string]stageport.ServiceIdentityRequirement{
		quantstage.SMA20StageCode:  requirement,
		quantstage.FactorStageCode: requirement,
		quantstage.TrendStageCode:  requirement,
		quantstage.RiskStageCode:   requirement,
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
	if err := validateDeclaredServicePrincipal(&principal, quantIdentityRequirements()); err != nil {
		t.Fatalf("valid declared service principal rejected: %v", err)
	}
	if err := validateDeclaredServicePrincipal(nil, quantIdentityRequirements()); err == nil {
		t.Fatal("missing service principal was accepted")
	}
	principal.Subject = "another-service"
	if err := validateDeclaredServicePrincipal(&principal, quantIdentityRequirements()); err == nil {
		t.Fatal("principal with the wrong declared identity was accepted")
	}
}

func TestPrincipalStageExecutorInjectsIdentityOnlyForDeclaredStages(t *testing.T) {
	secret := platformconfig.NewEnvWithLookup(func(string) (string, bool) {
		return "0123456789abcdef0123456789abcdef", true
	}).Secret("TOKEN")
	principal, err := platformsecurity.PrincipalFromServiceCredential(platformsecurity.ServiceCredential{
		Name: "quant", Secret: secret, Scopes: []string{platformsecurity.ScopeDataRead},
	})
	if err != nil {
		t.Fatal(err)
	}
	requirements := quantIdentityRequirements()
	calls := 0
	executor := principalStageExecutor{
		principal: &principal, requirements: requirements,
		next: runtimeStageExecutorFunc(func(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
			calls++
			got, ok := platformsecurity.PrincipalFromContextValue(ctx)
			if _, required := requirements[request.Stage.Code]; required {
				if !ok || got.Subject != "quant" || !containsServiceScope(got.Scopes, platformsecurity.ScopeDataRead) {
					t.Fatalf("declared Stage %s missing its service Principal: %+v, ok=%t", request.Stage.Code, got, ok)
				}
			} else if ok {
				t.Fatalf("undeclared Stage unexpectedly inherited service Principal: %+v", got)
			}
			return researchflowapplication.StageExecutionResult{}, nil
		}),
	}
	stageCodes := []string{"news.search_candidates", quantstage.SMA20StageCode,
		quantstage.FactorStageCode, quantstage.TrendStageCode, quantstage.RiskStageCode}
	for _, code := range stageCodes {
		if _, err := executor.ExecuteStage(context.Background(), researchflowapplication.StageExecutionRequest{
			Stage: researchflowdomain.Stage{Code: code},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if calls != len(stageCodes) {
		t.Fatalf("Stage Executor calls = %d, want %d", calls, len(stageCodes))
	}
}

func TestPrincipalStageExecutorFailsClosedForDeclaredIdentity(t *testing.T) {
	executor := principalStageExecutor{
		requirements: quantIdentityRequirements(),
		next: runtimeStageExecutorFunc(func(context.Context, researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
			t.Fatal("Stage must not execute without its declared service identity")
			return researchflowapplication.StageExecutionResult{}, nil
		}),
	}
	for code := range quantIdentityRequirements() {
		if _, err := executor.ExecuteStage(context.Background(), researchflowapplication.StageExecutionRequest{
			Stage: researchflowdomain.Stage{Code: code},
		}); err == nil {
			t.Fatalf("Stage %s executed without its declared service Principal", code)
		}
	}
}
