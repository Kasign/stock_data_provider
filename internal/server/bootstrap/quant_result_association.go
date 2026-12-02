package bootstrap

import (
	"context"
	"fmt"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"\n\tquantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

type quantRunStageReader interface {
	GetRun(context.Context, string) (researchflowbootstrap.CreateRunResult, error)
}

type quantStageOutputReader = researchflowbootstrap.StageOutputAssociationReader

// quantRunStageReaderAdapter translates the already persisted Researchflow Run
// aggregate into Quant's small association port. It contains no Stage policy.
type quantRunStageReaderAdapter struct {
	runs quantRunStageReader
}

func (adapter quantRunStageReaderAdapter) GetRunStages(ctx context.Context, runRef string) (quantcontract.RunStageSet, error) {
	if adapter.runs == nil || ctx == nil || runRef == "" {
		return quantcontract.RunStageSet{}, quantcontract.ErrAuthorizationUnavailable
	}
	aggregate, err := adapter.runs.GetRun(ctx, runRef)
	if err != nil {
		return quantcontract.RunStageSet{}, fmt.Errorf("read Researchflow Run for Quant association: %w", err)
	}
	if aggregate.Run.Ref != runRef {
		return quantcontract.RunStageSet{}, quantapplication.ErrInvalidStoredRecord
	}
	return quantcontract.RunStageSet{
		RunRef: aggregate.Run.Ref,
		Stages: quantRunStageSnapshots(aggregate.Run.Ref, aggregate.Stages),
	}, nil
}

func quantRunStageSnapshots(runRef string, stages []researchflowbootstrap.Stage) []quantcontract.RunStageSnapshot {
	result := make([]quantcontract.RunStageSnapshot, 0, len(stages))
	for _, stage := range stages {
		result = append(result, quantcontract.RunStageSnapshot{
			RunRef: runRef, Ref: stage.Ref, Code: stage.Code, Status: string(stage.Status),
			OutputRef:         cloneQuantAssociationRef(stage.OutputRef),
			QualitySummaryRef: cloneQuantAssociationRef(stage.QualitySummaryRef),
		})
	}
	return result
}

// quantStageOutputAssociationReader adapts Researchflow's persisted Stage Output
// reader to Quant's Application Port, including exact Output/Quality reference pinning.
type quantStageOutputAssociationReader struct {
	reader researchflowbootstrap.StageOutputAssociationReader
}

func (adapter quantStageOutputAssociationReader) Read(
	ctx context.Context,
	runRef string,
	expectation quantcontract.StageOutputExpectation,
) (quantcontract.StageOutputResource, error) {
	if adapter.reader == nil {
		return quantcontract.StageOutputResource{}, quantcontract.ErrAuthorizationUnavailable
	}
	resource, err := adapter.reader.Read(ctx, runRef, researchflowbootstrap.StageOutputExpectation{
		StageCode: expectation.StageCode, OutputType: expectation.OutputType,
		SchemaVersion: expectation.SchemaVersion, SchemaRef: expectation.PayloadSchemaRef,
		QualitySummarySchemaRef:   expectation.QualitySummarySchemaRef,
		ExpectedStageRef:          expectation.ExpectedStageRef,
		ExpectedOutputRef:         expectation.ExpectedOutputRef,
		ExpectedQualitySummaryRef: expectation.ExpectedQualityRef,
		PayloadValidator:          expectation.PayloadValidator,
		QualitySummaryValidator:   expectation.QualitySummaryValidator,
	})
	if err != nil {
		return quantcontract.StageOutputResource{}, err
	}
	return quantcontract.StageOutputResource{
		Ref: resource.Ref, RunRef: resource.RunRef, StageRef: resource.StageRef,
		AttemptRef: resource.AttemptRef, Kind: resource.Kind,
		Content: append([]byte(nil), resource.Content...),
	}, nil
}

func cloneQuantAssociationRef(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
