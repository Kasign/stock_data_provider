package execution

import (
	"context"
	"testing"

	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

type recordingStageExecutor struct {
	name  string
	calls int
}

func (e *recordingStageExecutor) ExecuteStage(context.Context, application.StageExecutionRequest) (application.StageExecutionResult, error) {
	e.calls++
	return application.StageExecutionResult{QualityStatus: e.name}, nil
}

func TestStageExecutorDispatcherRoutesRegisteredCodes(t *testing.T) {
	executors := StageExecutors{
		NewsSearch:  &recordingStageExecutor{name: "news-search"},
		NewsFeed:    &recordingStageExecutor{name: "news-feed"},
		QuantSMA20:  &recordingStageExecutor{name: "quant-sma20"},
		QuantFactor: &recordingStageExecutor{name: "quant-factor"},
		QuantTrend:  &recordingStageExecutor{name: "quant-trend"},
		QuantRisk:   &recordingStageExecutor{name: "quant-risk"},
	}
	dispatcher, err := NewStageExecutorDispatcher(executors)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		code string
		want string
	}{
		{newsstage.SearchCandidatesStageCode, "news-search"},
		{newsstage.CollectFeedsStageCode, "news-feed"},
		{quantstage.SMA20StageCode, "quant-sma20"},
		{quantstage.FactorStageCode, "quant-factor"},
		{quantstage.TrendStageCode, "quant-trend"},
		{quantstage.RiskStageCode, "quant-risk"},
	}
	for _, tc := range cases {
		result, err := dispatcher.ExecuteStage(context.Background(), application.StageExecutionRequest{
			Stage: domain.Stage{Code: tc.code},
		})
		if err != nil {
			t.Fatalf("ExecuteStage(%q) error = %v", tc.code, err)
		}
		if result.QualityStatus != tc.want {
			t.Fatalf("ExecuteStage(%q) routed to %q, want %q", tc.code, result.QualityStatus, tc.want)
		}
	}
	for name, executor := range map[string]*recordingStageExecutor{
		"news-search": executors.NewsSearch.(*recordingStageExecutor),
		"news-feed": executors.NewsFeed.(*recordingStageExecutor),
		"quant-sma20": executors.QuantSMA20.(*recordingStageExecutor),
		"quant-factor": executors.QuantFactor.(*recordingStageExecutor),
		"quant-trend": executors.QuantTrend.(*recordingStageExecutor),
		"quant-risk": executors.QuantRisk.(*recordingStageExecutor),
	} {
		if executor.calls != 1 {
			t.Fatalf("%s executor calls = %d, want 1", name, executor.calls)
		}
	}
}

func TestNewStageExecutorDispatcherRequiresNewsSearch(t *testing.T) {
	if _, err := NewStageExecutorDispatcher(StageExecutors{}); err == nil {
		t.Fatal("dispatcher accepted missing required News Search executor")
	}
}

func TestStageExecutorDispatcherRejectsUnconfiguredOptionalStage(t *testing.T) {
	dispatcher, err := NewStageExecutorDispatcher(StageExecutors{
		NewsSearch: &recordingStageExecutor{name: "news-search"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = dispatcher.ExecuteStage(context.Background(), application.StageExecutionRequest{
		Stage: domain.Stage{Code: quantstage.RiskStageCode},
	})
	if err == nil {
		t.Fatal("dispatcher accepted an unconfigured optional Stage")
	}
}

func TestStageExecutorDispatcherRejectsUnknownStage(t *testing.T) {
	dispatcher, err := NewStageExecutorDispatcher(StageExecutors{
		NewsSearch: &recordingStageExecutor{name: "news-search"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = dispatcher.ExecuteStage(context.Background(), application.StageExecutionRequest{
		Stage: domain.Stage{Code: "unknown.stage"},
	})
	if err == nil {
		t.Fatal("dispatcher accepted an unknown Stage Code")
	}
}
