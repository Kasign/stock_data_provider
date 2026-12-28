package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type factorResearchExecutorCapture struct {
	request quantstage.FactorResearchStageRequest
	err     error
}

func (f *factorResearchExecutorCapture) Execute(_ context.Context, request quantstage.FactorResearchStageRequest) (quantstage.FactorResearchStageOutput, quantstage.FactorResearchQualitySummary, error) {
	f.request = request
	return quantstage.FactorResearchStageOutput{}, quantstage.FactorResearchQualitySummary{}, f.err
}

type factorResearchSeriesExecutorCapture struct {
	request quantstage.FactorResearchSeriesStageRequest
	err     error
}

func (f *factorResearchSeriesExecutorCapture) Execute(_ context.Context, request quantstage.FactorResearchSeriesStageRequest) (quantstage.FactorResearchSeriesStageOutput, quantstage.FactorResearchSeriesQualitySummary, error) {
	f.request = request
	return quantstage.FactorResearchSeriesStageOutput{}, quantstage.FactorResearchSeriesQualitySummary{}, f.err
}

func factorResearchStageExecutionRequest(stageCode string, parameters string, systemAsOf time.Time) stageport.StageExecutionRequest {
	return stageport.StageExecutionRequest{
		RunRef: "run_test", StageCode: stageCode, Parameters: json.RawMessage(parameters), SystemAsOf: systemAsOf,
		ResourcePolicy: stageport.ResourcePolicySnapshot{
			PolicyRef:            stageport.QuantDailyBarsProvidersRef,
			PolicyFingerprint:    strings.Repeat("a", 64),
			AllowedProviderCodes: []string{"eastmoney"},
		},
	}
}

func TestFactorResearchStageExecutorBindsRunSystemAsOfAndProviderPolicy(t *testing.T) {
	runSystemAsOf := time.Date(2026, 12, 28, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	capture := &factorResearchExecutorCapture{err: errors.New("stop after capture")}
	executor, err := newQuantFactorResearchStageExecutor(capture)
	if err != nil {
		t.Fatal(err)
	}
	request := factorResearchStageExecutionRequest(
		quantstage.FactorResearchStageCode,
		`{"factor_code":"momentum_5d","group_count":3,"snapshot_request":{"decision_date":"2026-10-30","research_system_as_of":"2000-01-01T00:00:00Z","allowed_provider_codes":["untrusted"]}}`,
		runSystemAsOf,
	)
	if _, err := executor.ExecuteStage(context.Background(), request); err != nil {
		t.Fatalf("ExecuteStage() error = %v", err)
	}
	if !capture.request.SnapshotRequest.ResearchSystemAsOf.Equal(runSystemAsOf.UTC()) {
		t.Fatalf("ResearchSystemAsOf = %s, want frozen Run cutoff %s", capture.request.SnapshotRequest.ResearchSystemAsOf, runSystemAsOf.UTC())
	}
	if !reflect.DeepEqual(capture.request.SnapshotRequest.AllowedProviderCodes, []string{"eastmoney"}) {
		t.Fatalf("AllowedProviderCodes = %v, want ResourcePolicy snapshot", capture.request.SnapshotRequest.AllowedProviderCodes)
	}
}

func TestFactorResearchSeriesStageExecutorBindsRunSystemAsOfAndProviderPolicy(t *testing.T) {
	runSystemAsOf := time.Date(2026, 12, 28, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	capture := &factorResearchSeriesExecutorCapture{err: errors.New("stop after capture")}
	executor, err := newQuantFactorResearchSeriesStageExecutor(capture)
	if err != nil {
		t.Fatal(err)
	}
	request := factorResearchStageExecutionRequest(
		quantstage.FactorResearchSeriesStageCode,
		`{"factor_code":"momentum_5d","group_count":3,"snapshot_batch_request":{"requests":[{"decision_date":"2026-10-29","research_system_as_of":"2000-01-01T00:00:00Z","allowed_provider_codes":["untrusted"]},{"decision_date":"2026-10-30","research_system_as_of":"2000-01-01T00:00:00Z","allowed_provider_codes":["untrusted"]}]}}`,
		runSystemAsOf,
	)
	if _, err := executor.ExecuteStage(context.Background(), request); err != nil {
		t.Fatalf("ExecuteStage() error = %v", err)
	}
	for index, snapshotRequest := range capture.request.SnapshotBatchRequest.Requests {
		if !snapshotRequest.ResearchSystemAsOf.Equal(runSystemAsOf.UTC()) {
			t.Fatalf("Requests[%d].ResearchSystemAsOf = %s, want frozen Run cutoff %s", index, snapshotRequest.ResearchSystemAsOf, runSystemAsOf.UTC())
		}
		if !reflect.DeepEqual(snapshotRequest.AllowedProviderCodes, []string{"eastmoney"}) {
			t.Fatalf("Requests[%d].AllowedProviderCodes = %v, want ResourcePolicy snapshot", index, snapshotRequest.AllowedProviderCodes)
		}
	}
}
