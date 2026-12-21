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
// NewStageExecutorDispatcher 根据 Stage Code 建立执行器查找表。
// 比如请求执行 quant.sma20，就找到注册给 quant.sma20 的 Quant 执行器。
// 这里仅负责“分发给谁”，不负责决定 Stage 是否可执行；依赖和状态由 Scheduler/Worker 检查。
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

// ExecuteStage 按当前 Stage 的代码找到对应模块执行器，并把请求原样交给它。
// 找不到注册项说明部署没有装配这项能力，必须返回错误，不能随便调用另一个模块代替。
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
