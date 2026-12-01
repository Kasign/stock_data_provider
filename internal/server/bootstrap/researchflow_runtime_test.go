package bootstrap

import (
	"context"
	"testing"

	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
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

func TestRequiresQuantServiceIdentityForEveryQuantStage(t *testing.T) {
	tests := []struct {
		name        string
		composition *researchflowComposition
		want        bool
	}{
		{name: "nil composition", composition: nil, want: false},
		{name: "no Quant stages", composition: &researchflowComposition{}, want: false},
		{name: "SMA20", composition: &researchflowComposition{quantStage: &quantSMA20StageComposition{}}, want: true},
		{name: "Factor", composition: &researchflowComposition{quantFactorStage: &quantFactorStageComposition{}}, want: true},
		{name: "Trend", composition: &researchflowComposition{quantTrendStage: &quantTrendStageComposition{}}, want: true},
		{name: "Risk", composition: &researchflowComposition{quantRiskStage: &quantRiskStageComposition{}}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := requiresQuantServiceIdentity(test.composition); got != test.want {
				t.Fatalf("requiresQuantServiceIdentity() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestPrincipalStageExecutorInjectsQuantIdentityOnlyForQuantStage(t *testing.T) {
	secret := platformconfig.NewEnvWithLookup(func(string) (string, bool) {
		return "0123456789abcdef0123456789abcdef", true
	}).Secret("TOKEN")
	principal, err := platformsecurity.PrincipalFromServiceCredential(platformsecurity.ServiceCredential{
		Name: "quant", Secret: secret, Scopes: []string{platformsecurity.ScopeDataRead},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	executor := principalStageExecutor{
		quantPrincipal: &principal,
		next: runtimeStageExecutorFunc(func(ctx context.Context, request researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
			calls++
			got, ok := platformsecurity.PrincipalFromContextValue(ctx)
			if isQuantStageCode(request.Stage.Code) {
				if !ok || got.Subject != "quant" || !containsServiceScope(got.Scopes, platformsecurity.ScopeDataRead) {
					t.Fatalf("Quant Stage %s missing its Data-scoped Principal: %+v, ok=%t", request.Stage.Code, got, ok)
				}
			} else if ok {
				t.Fatalf("non-Quant Stage unexpectedly inherited service Principal: %+v", got)
			}
			return researchflowapplication.StageExecutionResult{}, nil
		}),
	}
	stageCodes := []string{
		"news.search_candidates",
		quantstage.SMA20StageCode,
		quantstage.FactorStageCode,
		quantstage.TrendStageCode,
		quantstage.RiskStageCode,
	}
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

func TestPrincipalStageExecutorFailsClosedWhenQuantIdentityMissing(t *testing.T) {
	executor := principalStageExecutor{
		next: runtimeStageExecutorFunc(func(context.Context, researchflowapplication.StageExecutionRequest) (researchflowapplication.StageExecutionResult, error) {
			t.Fatal("Quant Stage must not execute without its Data service identity")
			return researchflowapplication.StageExecutionResult{}, nil
		}),
	}
	// 每个消费 Data Snapshot 的 Quant Stage 都必须 fail closed：
	// 只覆盖 SMA20 会让 quant.factor/quant.trend 在生产 Worker 中被 Data 拒绝。
	for _, code := range []string{
		quantstage.SMA20StageCode,
		quantstage.FactorStageCode,
		quantstage.TrendStageCode,
		quantstage.RiskStageCode,
	} {
		if _, err := executor.ExecuteStage(context.Background(), researchflowapplication.StageExecutionRequest{
			Stage: researchflowdomain.Stage{Code: code},
		}); err == nil {
			t.Fatalf("Quant Stage %s executed without a Quant service Principal", code)
		}
	}
}
