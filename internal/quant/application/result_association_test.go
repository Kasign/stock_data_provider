package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/quant/result"
)

type associationRunStageReader struct {
	set RunStageSet
	err error
}

func (r associationRunStageReader) GetRunStages(context.Context, string) (RunStageSet, error) {
	return r.set, r.err
}

type associationStageOutputReader struct {
	resources    map[string]StageOutputResource
	expectations []StageOutputExpectation
	err          error
}

func (r *associationStageOutputReader) Read(_ context.Context, _ string, expectation StageOutputExpectation) (StageOutputResource, error) {
	r.expectations = append(r.expectations, expectation)
	if r.err != nil {
		return StageOutputResource{}, r.err
	}
	return r.resources[expectation.ExpectedOutputRef], nil
}

type associationResultReader struct {
	envelopes map[string]result.Envelope
	reads     []string
	err       error
}

func (r *associationResultReader) Read(_ context.Context, _, resultID string) (result.Envelope, error) {
	r.reads = append(r.reads, resultID)
	if r.err != nil {
		return result.Envelope{}, r.err
	}
	return r.envelopes[resultID], nil
}

func associationContract() ResultOutputContract {
	return associationContractFor("quant.sma20")
}

func associationContractFor(stageCode string) ResultOutputContract {
	return ResultOutputContract{
		StageCode: stageCode, OutputType: stageCode + ".output", SchemaVersion: "1.0.0",
		PayloadSchemaRef: stageCode + ".payload", QualitySummarySchemaRef: stageCode + ".quality",
		PayloadValidator:        func(json.RawMessage) error { return nil },
		QualitySummaryValidator: func(json.RawMessage) error { return nil },
		ExtractResultIDs: func(raw json.RawMessage) ([]string, error) {
			var value struct {
				ResultID string `json:"result_id"`
			}
			if err := json.Unmarshal(raw, &value); err != nil {
				return nil, err
			}
			return []string{value.ResultID}, nil
		},
	}
}

func associationStage() RunStageSnapshot {
	outputRef, qualityRef := "output_1", "quality_1"
	return RunStageSnapshot{
		RunRef: "run_1", Ref: "stage_1", Code: "quant.sma20",
		Status:    ResultAssociationStageSucceeded,
		OutputRef: &outputRef, QualitySummaryRef: &qualityRef,
	}
}

func TestResultAssociationVerifierUsesQuantCatalogAndExactPersistedOutputRefs(t *testing.T) {
	stage := associationStage()
	reader := &associationStageOutputReader{resources: map[string]StageOutputResource{
		"output_1": {
			Ref: "output_1", RunRef: "run_1", StageRef: "stage_1",
			AttemptRef: "attempt_1", Kind: "payload",
			Content: []byte(`{"result_id":"quant_result_1"}`),
		},
	}}
	verifier, err := NewResultAssociationVerifier(
		[]ResultOutputContract{associationContract()},
		associationRunStageReader{set: RunStageSet{RunRef: "run_1", Stages: []RunStageSnapshot{stage}}},
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.VerifyResultAssociation(context.Background(), "run_1", "quant_result_1"); err != nil {
		t.Fatal(err)
	}
	if len(reader.expectations) != 1 ||
		reader.expectations[0].ExpectedStageRef != "stage_1" ||
		reader.expectations[0].ExpectedOutputRef != "output_1" ||
		reader.expectations[0].ExpectedQualityRef != "quality_1" {
		t.Fatalf("Stage Output read was not pinned to persisted refs: %+v", reader.expectations)
	}
}

func TestResultAssociationVerifierRejectsMissingAssociationAndDuplicateStage(t *testing.T) {
	stage := associationStage()
	reader := &associationStageOutputReader{resources: map[string]StageOutputResource{
		"output_1": {
			Ref: "output_1", RunRef: "run_1", StageRef: "stage_1",
			AttemptRef: "attempt_1", Kind: "payload",
			Content: []byte(`{"result_id":"another_result"}`),
		},
	}}
	verifier, err := NewResultAssociationVerifier(
		[]ResultOutputContract{associationContract()},
		associationRunStageReader{set: RunStageSet{RunRef: "run_1", Stages: []RunStageSnapshot{stage}}},
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.VerifyResultAssociation(context.Background(), "run_1", "quant_result_1"); !errors.Is(err, ErrResultAssociationNotFound) {
		t.Fatalf("association error = %v, want ErrResultAssociationNotFound", err)
	}
	duplicateVerifier, err := NewResultAssociationVerifier(
		[]ResultOutputContract{associationContract()},
		associationRunStageReader{set: RunStageSet{RunRef: "run_1", Stages: []RunStageSnapshot{stage, stage}}},
		reader,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := duplicateVerifier.VerifyResultAssociation(context.Background(), "run_1", "quant_result_1"); !errors.Is(err, ErrInvalidStoredRecord) {
		t.Fatalf("duplicate Stage error = %v, want ErrInvalidStoredRecord", err)
	}
	if len(reader.expectations) != 1 {
		t.Fatalf("duplicate Stage set triggered %d Stage Output reads, want only the preceding valid association read", len(reader.expectations))
	}
}

func TestGetResultsForRunDiscoversOnlySuccessfulAssociatedQuantStages(t *testing.T) {
	stage := associationStage()
	failed := RunStageSnapshot{RunRef: "run_1", Ref: "stage_failed", Code: "quant.factor", Status: "failed"}
	unknown := RunStageSnapshot{RunRef: "run_1", Ref: "news_stage", Code: "news.search", Status: ResultAssociationStageSucceeded}
	outputs := &associationStageOutputReader{resources: map[string]StageOutputResource{
		"output_1": {
			Ref: "output_1", RunRef: "run_1", StageRef: "stage_1",
			AttemptRef: "attempt_1", Kind: "payload",
			Content: []byte(`{"result_id":"quant_result_1"}`),
		},
	}}
	results := &associationResultReader{envelopes: map[string]result.Envelope{
		"quant_result_1": {ResultID: "quant_result_1"},
	}}
	reader, err := NewGetResultsForRun(
		[]ResultOutputContract{associationContract(), associationContractFor("quant.factor")},
		associationRunStageReader{set: RunStageSet{RunRef: "run_1", Stages: []RunStageSnapshot{stage, failed, unknown}}},
		outputs, results,
	)
	if err != nil {
		t.Fatal(err)
	}
	envelopes, err := reader.Execute(context.Background(), "run_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(envelopes) != 1 || envelopes[0].ResultID != "quant_result_1" ||
		len(results.reads) != 1 || results.reads[0] != "quant_result_1" {
		t.Fatalf("Run result discovery returned unexpected results: envelopes=%+v reads=%v", envelopes, results.reads)
	}
}

func TestGetResultsForRunReadsMultipleResultsFromOneStage(t *testing.T) {
	stage := associationStage()
	stage.Code = "quant.factor"
	outputs := &associationStageOutputReader{resources: map[string]StageOutputResource{
		"output_1": {
			Ref: "output_1", RunRef: "run_1", StageRef: "stage_1",
			AttemptRef: "attempt_1", Kind: "payload",
			Content: []byte(`{"result_ids":["factor_result_1","factor_result_2"]}`),
		},
	}}
	contract := associationContractFor("quant.factor")
	contract.ExtractResultIDs = func(raw json.RawMessage) ([]string, error) {
		var payload struct {
			ResultIDs []string `json:"result_ids"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, err
		}
		return payload.ResultIDs, nil
	}
	results := &associationResultReader{envelopes: map[string]result.Envelope{
		"factor_result_1": {ResultID: "factor_result_1"},
		"factor_result_2": {ResultID: "factor_result_2"},
	}}
	reader, err := NewGetResultsForRun([]ResultOutputContract{contract},
		associationRunStageReader{set: RunStageSet{RunRef: "run_1", Stages: []RunStageSnapshot{stage}}}, outputs, results)
	if err != nil {
		t.Fatal(err)
	}
	envelopes, err := reader.Execute(context.Background(), "run_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(envelopes) != 2 || len(results.reads) != 2 || results.reads[0] != "factor_result_1" || results.reads[1] != "factor_result_2" {
		t.Fatalf("one Stage did not yield both persisted Results: envelopes=%+v reads=%v", envelopes, results.reads)
	}
}
func TestGetResultsForRunFailsClosedOnCrossRunOrMissingOutputRefs(t *testing.T) {
	stage := associationStage()
	outputs := &associationStageOutputReader{}
	results := &associationResultReader{}
	reader, err := NewGetResultsForRun(
		[]ResultOutputContract{associationContract()},
		associationRunStageReader{set: RunStageSet{RunRef: "run_1", Stages: []RunStageSnapshot{stage}}},
		outputs, results,
	)
	if err != nil {
		t.Fatal(err)
	}
	stage.RunRef = "another_run"
	reader.runs = associationRunStageReader{set: RunStageSet{RunRef: "run_1", Stages: []RunStageSnapshot{stage}}}
	if _, err := reader.Execute(context.Background(), "run_1"); !errors.Is(err, ErrInvalidStoredRecord) {
		t.Fatalf("cross-Run Stage error = %v, want ErrInvalidStoredRecord", err)
	}
	stage = associationStage()
	stage.OutputRef = nil
	reader.runs = associationRunStageReader{set: RunStageSet{RunRef: "run_1", Stages: []RunStageSnapshot{stage}}}
	if _, err := reader.Execute(context.Background(), "run_1"); !errors.Is(err, ErrInvalidStoredRecord) {
		t.Fatalf("missing OutputRef error = %v, want ErrInvalidStoredRecord", err)
	}
}

func TestGetResultsForRunPropagatesPersistedStageReadFailure(t *testing.T) {
	readErr := errors.New("Researchflow Run/Stage storage unavailable")
	outputs := &associationStageOutputReader{}
	results := &associationResultReader{}
	reader, err := NewGetResultsForRun(
		[]ResultOutputContract{associationContract()},
		associationRunStageReader{err: readErr},
		outputs, results,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Execute(context.Background(), "run_1"); !errors.Is(err, readErr) {
		t.Fatalf("Run/Stage read error = %v, want original storage error", err)
	}
	if len(outputs.expectations) != 0 || len(results.reads) != 0 {
		t.Fatalf("failed Run/Stage read must stop before Output/Result reads: outputs=%d results=%v", len(outputs.expectations), results.reads)
	}
}

func TestGetResultsForRunRejectsMismatchedPersistedRunIdentity(t *testing.T) {
	stage := associationStage()
	outputs := &associationStageOutputReader{}
	results := &associationResultReader{}
	reader, err := NewGetResultsForRun(
		[]ResultOutputContract{associationContract()},
		associationRunStageReader{set: RunStageSet{RunRef: "another_run", Stages: []RunStageSnapshot{stage}}},
		outputs, results,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Execute(context.Background(), "run_1"); !errors.Is(err, ErrInvalidStoredRecord) {
		t.Fatalf("mismatched persisted Run identity error = %v, want ErrInvalidStoredRecord", err)
	}
	if len(outputs.expectations) != 0 || len(results.reads) != 0 {
		t.Fatalf("mismatched Run identity must stop before Output/Result reads: outputs=%d results=%v", len(outputs.expectations), results.reads)
	}
}

func TestResultAssociationConstructorsRejectInvalidCatalog(t *testing.T) {
	if _, err := NewResultAssociationVerifier(nil, associationRunStageReader{}, &associationStageOutputReader{}); err == nil {
		t.Fatal("verifier accepted empty result output catalog")
	}
	if _, err := NewGetResultsForRun([]ResultOutputContract{associationContract(), associationContract()}, associationRunStageReader{}, &associationStageOutputReader{}, &associationResultReader{}); err == nil {
		t.Fatal("Run result reader accepted duplicate Stage contract")
	}
}
