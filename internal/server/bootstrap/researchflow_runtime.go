package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverruntime "example.com/stock-analysis-flow/internal/server/runtime"
)

func newResearchflowRuntimeComponent(
	ctx context.Context,
	composition *researchflowComposition,
	capacity serverconfig.ResearchflowCapacity,
	localWorkers int,
	servicePrincipal *platformsecurity.Principal,
) (serverruntime.Component, error) {
	if ctx == nil {
		return nil, errors.New("Researchflow Runtime context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if composition == nil || composition.runRepository == nil || composition.runtimeStore == nil || composition.newsCapabilities == nil ||
		composition.clock == nil || composition.ids == nil || composition.stageExecutor == nil ||
		composition.outputRegistries == nil || !capacity.Configured || capacity.MaxWorkers <= 0 || localWorkers <= 0 {
		return nil, errors.New("Researchflow Runtime composition or capacity is invalid")
	}

	identityRequirements := make(map[string]stageport.ServiceIdentityRequirement)
	if composition.quantCapabilities != nil {
		declaration := composition.quantCapabilities.Declaration()
		if err := declaration.Validate(); err != nil {
			return nil, fmt.Errorf("validate Quant Stage identity declarations: %w", err)
		}
		for _, capability := range declaration.Stages {
			if capability.ServiceIdentity == nil {
				continue
			}
			requirement := *capability.ServiceIdentity
			requirement.RequiredScopes = append([]string(nil), capability.ServiceIdentity.RequiredScopes...)
			identityRequirements[capability.Registration.StageCode] = requirement
		}
	}
	if err := validateDeclaredServicePrincipal(servicePrincipal, identityRequirements); err != nil {
		return nil, err
	}

	executor := principalStageExecutor{
		principal: servicePrincipal, requirements: identityRequirements, next: composition.stageExecutor,
	}
	return researchflowbootstrap.NewRuntime(
		ctx,
		researchflowbootstrap.RuntimeDependencies{
			Store: composition.runtimeStore, Clock: composition.clock, IDs: composition.ids,
			Executor: executor, OutputRegistries: composition.outputRegistries,
		},
		researchflowbootstrap.RuntimeConfig{
			MaxWorkers: capacity.MaxWorkers, LocalWorkers: localWorkers, MaxReplans: 3,
			BatchSize: 100, LeaseDuration: 30 * time.Second,
			HeartbeatInterval: 10 * time.Second, SummarySchemaVersion: "1.0.0",
		},
	)
}

func validateDeclaredServicePrincipal(
	principal *platformsecurity.Principal,
	requirements map[string]stageport.ServiceIdentityRequirement,
) error {
	if len(requirements) == 0 {
		return nil
	}
	if principal == nil || principal.Kind != platformsecurity.IdentityService ||
		principal.AuthMethod != platformsecurity.AuthMethodServiceBearer {
		return errors.New("Researchflow Runtime requires a trusted service credential declared by a registered module")
	}
	for stageCode, requirement := range requirements {
		if principal.Subject != requirement.PrincipalRef {
			return fmt.Errorf("Researchflow Runtime Stage %q requires service Principal %q", stageCode, requirement.PrincipalRef)
		}
		for _, scope := range requirement.RequiredScopes {
			if !containsServiceScope(principal.Scopes, scope) {
				return fmt.Errorf("Researchflow Runtime Stage %q requires service Scope %q", stageCode, scope)
			}
		}
	}
	return nil
}

type principalStageExecutor struct {
	principal    *platformsecurity.Principal
	requirements map[string]stageport.ServiceIdentityRequirement
	next         researchflowapplication.StageExecutor
}

func (e principalStageExecutor) ExecuteStage(
	ctx context.Context,
	request researchflowapplication.StageExecutionRequest,
) (researchflowapplication.StageExecutionResult, error) {
	if e.next == nil {
		return researchflowapplication.StageExecutionResult{}, errors.New("Researchflow Stage Executor is unavailable")
	}
	if requirement, required := e.requirements[request.Stage.Code]; required {
		if e.principal == nil || e.principal.Subject != requirement.PrincipalRef ||
			e.principal.Kind != platformsecurity.IdentityService ||
			e.principal.AuthMethod != platformsecurity.AuthMethodServiceBearer {
			return researchflowapplication.StageExecutionResult{}, fmt.Errorf(
				"trusted service identity %q is unavailable for Stage %s",
				requirement.PrincipalRef, request.Stage.Code,
			)
		}
		for _, scope := range requirement.RequiredScopes {
			if !containsServiceScope(e.principal.Scopes, scope) {
				return researchflowapplication.StageExecutionResult{}, fmt.Errorf(
					"trusted service identity %q lacks required Scope %q for Stage %s",
					requirement.PrincipalRef, scope, request.Stage.Code,
				)
			}
		}
		trustedContext, err := platformsecurity.WithPrincipal(ctx, *e.principal)
		if err != nil {
			return researchflowapplication.StageExecutionResult{}, fmt.Errorf("attach trusted service identity: %w", err)
		}
		ctx = trustedContext
	}
	return e.next.ExecuteStage(ctx, request)
}
