package execution

import (
	"context"
	"testing"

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
	cases := []struct{ code, want string }{
		{"news.search_candidates", "news-search"}, {"news.collect_feeds", "news-feed"},
		{"quant.sma20", "quant-sma20"}, {"quant.factor", "quant-factor"},
		{"quant.trend", "quant-trend"}, {"quant.risk", "quant-risk"},
	}
	registrations := make([]application.StageExecutorRegistration, 0, len(cases))
	executors := make(map[string]*recordingStageExecutor, len(cases))
	for _, tc := range cases {
		executor := &recordingStageExecutor{name: tc.want}
		executors[tc.code] = executor
		registrations = append(registrations, application.StageExecutorRegistration{StageCode: tc.code, Executor: executor})
	}
	dispatcher, err := NewStageExecutorDispatcher(registrations...)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		result, err := dispatcher.ExecuteStage(context.Background(), application.StageExecutionRequest{Stage: domain.Stage{Code: tc.code}})
		if err != nil {
			t.Fatalf("ExecuteStage(%q) error = %v", tc.code, err)
		}
		if result.QualityStatus != tc.want {
			t.Fatalf("ExecuteStage(%q) routed to %q, want %q", tc.code, result.QualityStatus, tc.want)
		}
		if executors[tc.code].calls != 1 {
			t.Fatalf("%s executor calls = %d, want 1", tc.code, executors[tc.code].calls)
		}
	}
}

func TestNewStageExecutorDispatcherRejectsInvalidRegistrations(t *testing.T) {
	executor := &recordingStageExecutor{name: "test"}
	cases := [][]application.StageExecutorRegistration{
		nil, {{StageCode: "test.stage"}}, {{Executor: executor}},
		{{StageCode: "test.stage", Executor: executor}, {StageCode: "test.stage", Executor: executor}},
	}
	for _, registrations := range cases {
		if _, err := NewStageExecutorDispatcher(registrations...); err == nil {
			t.Fatalf("dispatcher accepted invalid registrations: %#v", registrations)
		}
	}
}

func TestStageExecutorDispatcherRejectsUnknownStage(t *testing.T) {
	dispatcher, err := NewStageExecutorDispatcher(application.StageExecutorRegistration{StageCode: "known.stage", Executor: &recordingStageExecutor{name: "known"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = dispatcher.ExecuteStage(context.Background(), application.StageExecutionRequest{Stage: domain.Stage{Code: "unknown.stage"}})
	if err == nil {
		t.Fatal("dispatcher accepted an unknown Stage Code")
	}
}
