package bootstrap

import (
	"context"
	"fmt"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

type newsEvidenceRunReader interface {
	GetRun(context.Context, string) (researchflowbootstrap.CreateRunResult, error)
}

type newsEvidenceRunStageReaderAdapter struct {
	runs newsEvidenceRunReader
}

func (adapter newsEvidenceRunStageReaderAdapter) GetRunEvidenceStages(
	ctx context.Context,
	runRef string,
) ([]newsapp.RunEvidenceStage, error) {
	if adapter.runs == nil || ctx == nil || runRef == "" {
		return nil, newsapp.ErrEvidenceAssociationUnavailable
	}
	aggregate, err := adapter.runs.GetRun(ctx, runRef)
	if err != nil {
		return nil, fmt.Errorf("read Researchflow Run for News evidence association: %w", err)
	}
	if aggregate.Run.Ref != runRef {
		return nil, researchflowbootstrap.ErrStageOutputIntegrity
	}
	stages := make([]newsapp.RunEvidenceStage, 0, len(aggregate.Stages))
	for _, stage := range aggregate.Stages {
		stages = append(stages, newsapp.RunEvidenceStage{
			RunRef: stage.RunRef, Ref: stage.Ref, Code: stage.Code, Status: string(stage.Status),
			OutputRef:         cloneNewsAssociationRef(stage.OutputRef),
			QualitySummaryRef: cloneNewsAssociationRef(stage.QualitySummaryRef),
		})
	}
	return stages, nil
}

type newsEvidenceStageOutputReaderAdapter struct {
	reader researchflowbootstrap.StageOutputAssociationReader
}

func (adapter newsEvidenceStageOutputReaderAdapter) ReadEvidenceOutput(
	ctx context.Context,
	runRef string,
	expectation newsapp.EvidenceOutputExpectation,
) (newsapp.EvidenceOutputResource, error) {
	if adapter.reader == nil {
		return newsapp.EvidenceOutputResource{}, newsapp.ErrEvidenceAssociationUnavailable
	}
	resource, err := adapter.reader.Read(ctx, runRef, researchflowbootstrap.StageOutputExpectation{
		StageCode: expectation.StageCode, OutputType: expectation.OutputType,
		SchemaVersion: expectation.SchemaVersion, SchemaRef: expectation.PayloadSchemaRef,
		QualitySummarySchemaRef:   expectation.QualitySummarySchemaRef,
		ExpectedStageRef:          expectation.ExpectedStageRef,
		ExpectedOutputRef:         expectation.ExpectedOutputRef,
		ExpectedQualitySummaryRef: expectation.ExpectedQualitySummaryRef,
		PayloadValidator:          expectation.PayloadValidator,
		QualitySummaryValidator:   expectation.QualitySummaryValidator,
	})
	if err != nil {
		return newsapp.EvidenceOutputResource{}, err
	}
	return newsapp.EvidenceOutputResource{Content: append([]byte(nil), resource.Content...)}, nil
}

type evidenceReadUseCase interface {
	Execute(ctx context.Context, request newsapp.GetEvidenceRequest) (newsapp.ResearchEvidenceRecord, error)
}

// researchflowNewsEvidenceReader proves the Run↔Evidence link before delegating
// to News's existing PIT and current-policy authorization path.
type researchflowNewsEvidenceReader struct {
	verifier newsapp.RunEvidenceAssociationVerifier
	read     evidenceReadUseCase
}

func (reader *researchflowNewsEvidenceReader) Read(
	ctx context.Context,
	runRef string,
	request newsapp.GetEvidenceRequest,
) (newsapp.ResearchEvidenceRecord, error) {
	if reader == nil || reader.verifier == nil || reader.read == nil || ctx == nil {
		return newsapp.ResearchEvidenceRecord{}, newsapp.ErrEvidenceAssociationUnavailable
	}
	if err := reader.verifier.VerifyEvidenceAssociation(ctx, runRef, request); err != nil {
		return newsapp.ResearchEvidenceRecord{}, err
	}
	return reader.read.Execute(ctx, request)
}

var _ newsapp.RunEvidenceStageReader = newsEvidenceRunStageReaderAdapter{}
var _ newsapp.EvidenceOutputReader = newsEvidenceStageOutputReaderAdapter{}

func cloneNewsAssociationRef(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
