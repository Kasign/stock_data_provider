package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type stageOutputGetRunStub struct {
	result researchflowbootstrap.CreateRunResult
	err    error
	calls  int
}

func (stub *stageOutputGetRunStub) GetRun(context.Context, string) (researchflowbootstrap.CreateRunResult, error) {
	stub.calls++
	return stub.result, stub.err
}

type stageOutputAssociationReaderStub struct {
	resource    researchflowbootstrap.StageOutputResource
	err         error
	calls       int
	expectation researchflowbootstrap.StageOutputExpectation
	runRef      string
}

func (stub *stageOutputAssociationReaderStub) Read(
	_ context.Context, runRef string, expectation researchflowbootstrap.StageOutputExpectation,
) (researchflowbootstrap.StageOutputResource, error) {
	stub.calls++
	stub.runRef = runRef
	stub.expectation = expectation
	return stub.resource, stub.err
}

func TestResearchflowStageOutputReadAuthorizesRunAndReadsPersistedStrategyOutput(t *testing.T) {
	outputRef, qualityRef := "output_strategy", "quality_strategy"
	runs := &stageOutputGetRunStub{result: researchflowbootstrap.CreateRunResult{
		Run: researchflowbootstrap.RunSnapshot{RunRef: "run_strategy"},
		Stages: []researchflowbootstrap.StageSnapshot{{
			RunRef: "run_strategy", StageRef: "stage_strategy", StageCode: "quant.strategy.evaluate",
			Status: researchflowbootstrap.StageStatusDegraded, OutputRef: &outputRef, QualitySummaryRef: &qualityRef,
		}},
	}}
	reader := &stageOutputAssociationReaderStub{resource: researchflowbootstrap.StageOutputResource{
		Ref: outputRef, RunRef: "run_strategy", StageRef: "stage_strategy",
		Content: []byte(`{"status":"not_evaluable"}`),
	}}
	entry := stageport.OutputEntry{
		StageCode: "quant.strategy.evaluate", OutputType: "quant.strategy_evaluation",
		SchemaVersion: "1.0.0", PayloadSchemaRef: "strategy-output.schema.json",
		QualitySummarySchemaRef: "strategy-quality.schema.json",
		PayloadValidator: func(raw json.RawMessage) error {
			if !json.Valid(raw) {
				return errors.New("invalid payload")
			}
			return nil
		},
		QualitySummaryValidator: func(raw json.RawMessage) error {
			if !json.Valid(raw) {
				return errors.New("invalid quality summary")
			}
			return nil
		},
	}
	service, err := newResearchflowRunStageOutputReadService(runs, reader, entry)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.ReadStageOutput(context.Background(), "run_strategy", "quant.strategy.evaluate")
	if err != nil {
		t.Fatalf("ReadStageOutput() error = %v", err)
	}
	if runs.calls != 1 || reader.calls != 1 || reader.runRef != "run_strategy" ||
		reader.expectation.ExpectedStageRef != "stage_strategy" ||
		reader.expectation.ExpectedOutputRef != outputRef ||
		reader.expectation.ExpectedQualitySummaryRef != qualityRef {
		t.Fatalf("Run/Stage association was not used for the read: runs=%+v reader=%+v", runs, reader)
	}
	if result.RunRef != "run_strategy" || result.StageCode != entry.StageCode ||
		result.OutputType != entry.OutputType || result.SchemaVersion != entry.SchemaVersion ||
		string(result.Payload) != `{"status":"not_evaluable"}` {
		t.Fatalf("Stage Output projection = %+v", result)
	}
}

func TestResearchflowStageOutputReadDoesNotReadBeforeOwnerRunAuthorization(t *testing.T) {
	runs := &stageOutputGetRunStub{err: researchflowbootstrap.ErrRunAccessDenied}
	reader := &stageOutputAssociationReaderStub{}
	service, err := newResearchflowRunStageOutputReadService(runs, reader, stageport.OutputEntry{
		StageCode: "quant.strategy.evaluate", OutputType: "quant.strategy_evaluation",
		SchemaVersion: "1.0.0", PayloadSchemaRef: "payload", QualitySummarySchemaRef: "quality",
		PayloadValidator:        func(json.RawMessage) error { return nil },
		QualitySummaryValidator: func(json.RawMessage) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadStageOutput(context.Background(), "run_other_owner", "quant.strategy.evaluate"); !errors.Is(err, researchflowbootstrap.ErrRunAccessDenied) {
		t.Fatalf("ReadStageOutput() error = %v, want Run access denied", err)
	}
	if runs.calls != 1 || reader.calls != 0 {
		t.Fatalf("Stage Output reader was touched before Owner authorization: runs=%d reader=%d", runs.calls, reader.calls)
	}
}

func TestResearchflowStageOutputReadRejectsUnknownStageAndMissingOutput(t *testing.T) {
	outputRef, qualityRef := "output_strategy", "quality_strategy"
	for _, testCase := range []struct {
		name      string
		stageCode string
		stage     researchflowbootstrap.StageSnapshot
		wantErr   error
	}{
		{name: "unknown stage", stageCode: "quant.risk", wantErr: errResearchflowStageOutputNotExposed},
		{name: "output not ready", stageCode: "quant.strategy.evaluate", stage: researchflowbootstrap.StageSnapshot{
			StageRef: "stage_strategy", StageCode: "quant.strategy.evaluate",
			Status: researchflowbootstrap.StageStatusRunning,
		}, wantErr: errResearchflowStageOutputNotReady},
		{name: "output refs missing", stageCode: "quant.strategy.evaluate", stage: researchflowbootstrap.StageSnapshot{
			StageRef: "stage_strategy", StageCode: "quant.strategy.evaluate",
			Status: researchflowbootstrap.StageStatusSucceeded,
		}, wantErr: errResearchflowStageOutputNotReady},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runs := &stageOutputGetRunStub{result: researchflowbootstrap.CreateRunResult{
				Run:    researchflowbootstrap.RunSnapshot{RunRef: "run_strategy"},
				Stages: []researchflowbootstrap.StageSnapshot{testCase.stage},
			}}
			reader := &stageOutputAssociationReaderStub{}
			service, err := newResearchflowRunStageOutputReadService(runs, reader, stageport.OutputEntry{
				StageCode: "quant.strategy.evaluate", OutputType: "quant.strategy_evaluation",
				SchemaVersion: "1.0.0", PayloadSchemaRef: "payload", QualitySummarySchemaRef: "quality",
				PayloadValidator:        func(json.RawMessage) error { return nil },
				QualitySummaryValidator: func(json.RawMessage) error { return nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = service.ReadStageOutput(context.Background(), "run_strategy", testCase.stageCode)
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("ReadStageOutput() error = %v, want %v", err, testCase.wantErr)
			}
			if reader.calls != 0 {
				t.Fatalf("Stage Output Reader calls = %d, want 0", reader.calls)
			}
			_ = outputRef
			_ = qualityRef
		})
	}
}
