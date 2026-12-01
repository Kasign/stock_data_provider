// Package execution owns Researchflow Stage Code routing between injected module executors.
package execution

import (
	"context"
	"errors"
	"fmt"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/application"
)

type StageExecutors struct {
	NewsSearch  application.StageExecutor
	NewsFeed    application.StageExecutor
	QuantSMA20  application.StageExecutor
	QuantFactor application.StageExecutor
	QuantTrend  application.StageExecutor
	QuantRisk   application.StageExecutor
}

type stageExecutorDispatcher struct {
	executors StageExecutors
}

// NewStageExecutorDispatcher creates the Researchflow-owned Stage Code router.
// The Root supplies concrete executors; it does not need to know their Stage Codes.
func NewStageExecutorDispatcher(executors StageExecutors) (application.StageExecutor, error) {
	if executors.NewsSearch == nil {
		return nil, errors.New("Researchflow requires the News Search Stage Executor")
	}
	return stageExecutorDispatcher{executors: executors}, nil
}

func (dispatcher stageExecutorDispatcher) ExecuteStage(
	ctx context.Context,
	request application.StageExecutionRequest,
) (application.StageExecutionResult, error) {
	var executor application.StageExecutor
	switch request.Stage.Code {
	case newsstage.SearchCandidatesStageCode:
		executor = dispatcher.executors.NewsSearch
	case newsstage.CollectFeedsStageCode:
		executor = dispatcher.executors.NewsFeed
	case quantstage.SMA20StageCode:
		executor = dispatcher.executors.QuantSMA20
	case quantstage.FactorStageCode:
		executor = dispatcher.executors.QuantFactor
	case quantstage.TrendStageCode:
		executor = dispatcher.executors.QuantTrend
	case quantstage.RiskStageCode:
		executor = dispatcher.executors.QuantRisk
	default:
		return application.StageExecutionResult{}, fmt.Errorf("unsupported Researchflow Stage code %q", request.Stage.Code)
	}
	if executor == nil {
		return application.StageExecutionResult{}, fmt.Errorf("Researchflow Stage Executor for %q is not configured", request.Stage.Code)
	}
	return executor.ExecuteStage(ctx, request)
}

var _ application.StageExecutor = stageExecutorDispatcher{}
