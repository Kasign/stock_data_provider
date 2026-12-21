package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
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
	if composition == nil || composition.persistence == nil || composition.workflowSet == nil || composition.clock == nil || composition.ids == nil ||
		len(composition.moduleCapabilities) == 0 ||
		!capacity.Configured || capacity.MaxWorkers <= 0 || localWorkers <= 0 {
		return nil, errors.New("Researchflow Runtime composition or capacity is invalid")
	}

	declarations, err := applyDeclaredServicePrincipal(composition.moduleCapabilities, servicePrincipal)
	if err != nil {
		return nil, err
	}
	executor, err := researchflowbootstrap.BuildModuleStageExecutorDispatcher(declarations...)
	if err != nil {
		return nil, fmt.Errorf("create Researchflow Stage Executor dispatcher: %w", err)
	}
	return researchflowbootstrap.NewRuntime(
		ctx,
		researchflowbootstrap.RuntimeDependencies{
			Persistence: composition.persistence, WorkflowSet: composition.workflowSet,
			Clock: composition.clock, IDs: composition.ids, Executor: executor,
			Projector: composition.projector,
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
	declarations []stageport.ModuleCapabilities,
) error {
	for _, declaration := range declarations {
		if err := declaration.Validate(); err != nil {
			return fmt.Errorf("validate %s Stage identity declarations: %w", declaration.ModuleCode, err)
		}
		for _, capability := range declaration.Stages {
			requirement := capability.ServiceIdentity
			if requirement == nil {
				continue
			}
			stageCode := capability.Registration.StageCode
			if principal == nil || principal.Kind != platformsecurity.IdentityService ||
				principal.AuthMethod != platformsecurity.AuthMethodServiceBearer {
				return fmt.Errorf("Researchflow Stage %q requires a trusted service credential declared by its module", stageCode)
			}
			if principal.Subject != requirement.PrincipalRef {
				return fmt.Errorf("Researchflow Stage %q requires service Principal %q", stageCode, requirement.PrincipalRef)
			}
			for _, scope := range requirement.RequiredScopes {
				if !containsServiceScope(principal.Scopes, scope) {
					return fmt.Errorf("Researchflow Stage %q requires service Scope %q", stageCode, scope)
				}
			}
		}
	}
	return nil
}

// applyDeclaredServicePrincipal decorates only module-declared Stage Ports.
// The Server sees the public StageCode and identity requirement DTO; it never
// reads Researchflow Domain Run/Stage/Attempt objects.
func applyDeclaredServicePrincipal(
	declarations []stageport.ModuleCapabilities,
	principal *platformsecurity.Principal,
) ([]stageport.ModuleCapabilities, error) {
	if len(declarations) == 0 {
		return nil, errors.New("Researchflow module capability declarations are required")
	}
	if err := validateDeclaredServicePrincipal(principal, declarations); err != nil {
		return nil, err
	}
	result := append([]stageport.ModuleCapabilities(nil), declarations...)
	for moduleIndex := range result {
		result[moduleIndex].Stages = append([]stageport.StageCapability(nil), declarations[moduleIndex].Stages...)
	}
	var principalCopy platformsecurity.Principal
	if principal != nil {
		principalCopy = *principal
		principalCopy.Scopes = append([]string(nil), principal.Scopes...)
	}
	for moduleIndex := range result {
		for stageIndex := range result[moduleIndex].Stages {
			capability := result[moduleIndex].Stages[stageIndex]
			if capability.ServiceIdentity == nil {
				continue
			}
			requirement := *capability.ServiceIdentity
			requirement.RequiredScopes = append([]string(nil), capability.ServiceIdentity.RequiredScopes...)
			result[moduleIndex].Stages[stageIndex].ServiceIdentity = &requirement
			result[moduleIndex].Stages[stageIndex].Registration.Executor = principalStagePortExecutor{
				stageCode:   capability.Registration.StageCode,
				principal:   principalCopy,
				requirement: requirement,
				next:        capability.Registration.Executor,
			}
		}
	}
	return result, nil
}

type principalStagePortExecutor struct {
	stageCode   string
	principal   platformsecurity.Principal
	requirement stageport.ServiceIdentityRequirement
	next        stageport.Executor
}

func (e principalStagePortExecutor) ExecuteStage(
	ctx context.Context,
	request stageport.StageExecutionRequest,
) (stageport.StageExecutionResult, error) {
	if ctx == nil || e.next == nil || request.StageCode != e.stageCode {
		return stageport.StageExecutionResult{}, errors.New("Researchflow Stage Port identity binding is invalid")
	}
	if e.principal.Subject != e.requirement.PrincipalRef ||
		e.principal.Kind != platformsecurity.IdentityService ||
		e.principal.AuthMethod != platformsecurity.AuthMethodServiceBearer {
		return stageport.StageExecutionResult{}, fmt.Errorf(
			"trusted service identity %q is unavailable for Stage %s",
			e.requirement.PrincipalRef, e.stageCode,
		)
	}
	for _, scope := range e.requirement.RequiredScopes {
		if !containsServiceScope(e.principal.Scopes, scope) {
			return stageport.StageExecutionResult{}, fmt.Errorf(
				"trusted service identity %q lacks required Scope %q for Stage %s",
				e.requirement.PrincipalRef, scope, e.stageCode,
			)
		}
	}
	trustedContext, err := platformsecurity.WithPrincipal(ctx, e.principal)
	if err != nil {
		return stageport.StageExecutionResult{}, fmt.Errorf("attach trusted service identity: %w", err)
	}
	return e.next.ExecuteStage(trustedContext, request)
}

var _ stageport.Executor = principalStagePortExecutor{}
