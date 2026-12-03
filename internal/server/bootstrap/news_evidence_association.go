package bootstrap

import (
	"context"
	"fmt"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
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
) ([]newscontract.RunEvidenceStage, error) {
	if adapter.runs == nil || ctx == nil || runRef == "" {
		return nil, newscontract.ErrEvidenceAssociationUnavailable
	}
	aggregate, err := adapter.runs.GetRun(ctx, runRef)
	if err != nil {
		return nil, fmt.Errorf("read Researchflow Run for News evidence association: %w", err)
	}
	if aggregate.Run.RunRef != runRef {
		return nil, researchflowbootstrap.ErrStageOutputIntegrity
	}
	stages := make([]newscontract.RunEvidenceStage, 0, len(aggregate.Stages))
	for _, stage := range aggregate.Stages {
		stages = append(stages, newscontract.RunEvidenceStage{
			RunRef: stage.RunRef, Ref: stage.StageRef, Code: stage.StageCode, Status: stage.Status,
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
	expectation newscontract.EvidenceOutputExpectation,
) (newscontract.EvidenceOutputResource, error) {
	if adapter.reader == nil {
		return newscontract.EvidenceOutputResource{}, newscontract.ErrEvidenceAssociationUnavailable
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
		return newscontract.EvidenceOutputResource{}, err
	}
	return newscontract.EvidenceOutputResource{Content: append([]byte(nil), resource.Content...)}, nil
}

type evidenceReadUseCase interface {
	Execute(ctx context.Context, request newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error)
}

// researchflowNewsEvidenceReader proves the Run↔Evidence link before delegating
// to News's existing PIT and current-policy authorization path.
type researchflowNewsEvidenceReader struct {
	verifier newscontract.RunEvidenceAssociationVerifier
	read     evidenceReadUseCase
}

func (reader *researchflowNewsEvidenceReader) Read(
	ctx context.Context,
	runRef string,
	request newscontract.GetEvidenceRequest,
) (newscontract.ResearchEvidenceRecord, error) {
	if reader == nil || reader.verifier == nil || reader.read == nil || ctx == nil {
		return newscontract.ResearchEvidenceRecord{}, newscontract.ErrEvidenceAssociationUnavailable
	}
	if err := reader.verifier.VerifyEvidenceAssociation(ctx, runRef, request); err != nil {
		return newscontract.ResearchEvidenceRecord{}, err
	}
	return reader.read.Execute(ctx, request)
}

var _ newscontract.RunEvidenceStageReader = newsEvidenceRunStageReaderAdapter{}
var _ newscontract.EvidenceOutputReader = newsEvidenceStageOutputReaderAdapter{}

func cloneNewsAssociationRef(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
