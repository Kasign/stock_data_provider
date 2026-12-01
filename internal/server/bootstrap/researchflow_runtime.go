package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverruntime "example.com/stock-analysis-flow/internal/server/runtime"
)

func newResearchflowRuntimeComponent(
	ctx context.Context,
	composition *researchflowComposition,
	capacity serverconfig.ResearchflowCapacity,
	localWorkers int,
	quantPrincipal *platformsecurity.Principal,
) (serverruntime.Component, error) {
	if ctx == nil {
		return nil, errors.New("Researchflow Runtime context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if composition == nil || composition.runRepository == nil || composition.newsStage == nil ||
		composition.clock == nil || composition.ids == nil || composition.stageExecutor == nil ||
		composition.outputRegistries == nil || !capacity.Configured || capacity.MaxWorkers <= 0 || localWorkers <= 0 {
		return nil, errors.New("Researchflow Runtime composition or capacity is invalid")
	}
	if composition.quantStage != nil && !containsQuantProviderCode(composition.quantStage.providerCodes, quantstagecontract.QuantProviderCode) {
		return nil, errors.New("Researchflow Runtime cannot register Quant SMA20 Stage without an active Eastmoney DailyBars Provider")
	}
	if composition.quantFactorStage != nil && !containsQuantProviderCode(composition.quantFactorStage.providerCodes, quantstagecontract.QuantProviderCode) {
		return nil, errors.New("Researchflow Runtime cannot register Quant Factor Stage without an active Eastmoney DailyBars Provider")
	}
	if composition.quantTrendStage != nil && !containsQuantProviderCode(composition.quantTrendStage.providerCodes, quantstagecontract.QuantProviderCode) {
		return nil, errors.New("Researchflow Runtime cannot register Quant Trend Stage without an active Eastmoney DailyBars Provider")
	}
	if requiresQuantServiceIdentity(composition) &&
		(quantPrincipal == nil || quantPrincipal.Kind != platformsecurity.IdentityService ||
			quantPrincipal.AuthMethod != platformsecurity.AuthMethodServiceBearer ||
			quantPrincipal.Subject != "quant" ||
			!containsServiceScope(quantPrincipal.Scopes, platformsecurity.ScopeDataRead)) {
		return nil, errors.New("Researchflow Runtime requires an explicit Quant service credential with data:read Scope when the Quant Stage is registered")
	}

	executor := principalStageExecutor{quantPrincipal: quantPrincipal, next: composition.stageExecutor}
	return researchflowbootstrap.NewRuntime(
		ctx,
		researchflowbootstrap.RuntimeDependencies{
			Store:            composition.runRepository,
			Clock:            composition.clock,
			IDs:              composition.ids,
			Executor:         executor,
			OutputRegistries: composition.outputRegistries,
		},
		researchflowbootstrap.RuntimeConfig{
			MaxWorkers:           capacity.MaxWorkers,
			LocalWorkers:         localWorkers,
			MaxReplans:           3,
			BatchSize:            100,
			LeaseDuration:        30 * time.Second,
			HeartbeatInterval:    10 * time.Second,
			SummarySchemaVersion: "1.0.0",
		},
	)
}

type principalStageExecutor struct {
	quantPrincipal *platformsecurity.Principal
	next           researchflowapplication.StageExecutor
}

func (e principalStageExecutor) ExecuteStage(
	ctx context.Context,
	request researchflowapplication.StageExecutionRequest,
) (researchflowapplication.StageExecutionResult, error) {
	if e.next == nil {
		return researchflowapplication.StageExecutionResult{}, errors.New("Researchflow Stage Executor is unavailable")
	}
	if isQuantStageCode(request.Stage.Code) {
		if e.quantPrincipal == nil ||
			e.quantPrincipal.Kind != platformsecurity.IdentityService ||
			e.quantPrincipal.AuthMethod != platformsecurity.AuthMethodServiceBearer ||
			e.quantPrincipal.Subject != "quant" {
			return researchflowapplication.StageExecutionResult{}, fmt.Errorf("Quant service identity is unavailable for %s Stage", request.Stage.Code)
		}
		trustedContext, err := platformsecurity.WithPrincipal(ctx, *e.quantPrincipal)
		if err != nil {
			return researchflowapplication.StageExecutionResult{}, fmt.Errorf("attach trusted Quant service identity: %w", err)
		}
		ctx = trustedContext
	}
	return e.next.ExecuteStage(ctx, request)
}

// isQuantStageCode identifies stages that consume Data snapshots under the Quant service identity.
func isQuantStageCode(code string) bool {
	switch code {
	case quantstagecontract.SMA20StageCode, quantstagecontract.FactorStageCode, quantstagecontract.TrendStageCode, quantstagecontract.RiskStageCode:
		return true
	default:
		return false
	}
}

// requiresQuantServiceIdentity keeps the service identity requirement aligned with every
// configured Quant Stage, including Risk which consumes Data PIT facts rather than DailyBars.
func requiresQuantServiceIdentity(composition *researchflowComposition) bool {
	return composition != nil && (composition.quantStage != nil ||
		composition.quantFactorStage != nil ||
		composition.quantTrendStage != nil ||
		composition.quantRiskStage != nil)
}
