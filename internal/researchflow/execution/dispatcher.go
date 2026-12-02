package execution

import (
	"context"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

type stageExecutorDispatcher struct {
	executors map[string]application.StageExecutor
}

// NewStageExecutorDispatcher builds a Researchflow-owned router from module registrations.
func NewStageExecutorDispatcher(registrations ...application.StageExecutorRegistration) (application.StageExecutor, error) {
	if len(registrations) == 0 {
		return nil, errors.New("Researchflow requires at least one Stage Executor registration")
	}
	executors := make(map[string]application.StageExecutor, len(registrations))
	for _, registration := range registrations {
		if registration.StageCode == "" || registration.Executor == nil {
			return nil, errors.New("Researchflow Stage Executor registration is incomplete")
		}
		if _, exists := executors[registration.StageCode]; exists {
			return nil, fmt.Errorf("duplicate Researchflow Stage Executor registration for %q", registration.StageCode)
		}
		executors[registration.StageCode] = registration.Executor
	}
	return stageExecutorDispatcher{executors: executors}, nil
}

func (dispatcher stageExecutorDispatcher) ExecuteStage(ctx context.Context, request application.StageExecutionRequest) (application.StageExecutionResult, error) {
	if dispatcher.executors == nil {
		return application.StageExecutionResult{}, errors.New("Researchflow Stage Executor dispatcher is unavailable")
	}
	executor := dispatcher.executors[request.Stage.Code]
	if executor == nil {
		return application.StageExecutionResult{}, fmt.Errorf("unsupported or unconfigured Researchflow Stage code %q", request.Stage.Code)
	}
	return executor.ExecuteStage(ctx, request)
}

var _ application.StageExecutor = stageExecutorDispatcher{}
