package bootstrap

import (
	"context"
	"encoding/json"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// StageOutputExpectation is the stable, consumer-facing contract for a pinned output read.
type StageOutputExpectation struct {
	StageCode                 string
	OutputType                string
	SchemaVersion             string
	SchemaRef                 string
	QualitySummarySchemaRef   string
	ExpectedStageRef          string
	ExpectedOutputRef         string
	ExpectedQualitySummaryRef string
	PayloadValidator          func(json.RawMessage) error
	QualitySummaryValidator   func(json.RawMessage) error
}

// StageOutputResource exposes only the immutable resource identity and content needed by module adapters.
type StageOutputResource struct {
	Ref        string
	RunRef     string
	StageRef   string
	AttemptRef string
	Kind       string
	Content    []byte
}

// StageOutputAssociationReader returns a resource only after Researchflow has
// verified its Run/Stage/Attempt association and both schema contracts.
type StageOutputAssociationReader interface {
	Read(context.Context, string, StageOutputExpectation) (StageOutputResource, error)
}

type stageOutputAssociationReader struct {
	next application.StageOutputAssociationReader
}

func (r stageOutputAssociationReader) Read(
	ctx context.Context,
	runRef string,
	expectation StageOutputExpectation,
) (StageOutputResource, error) {
	if r.next == nil {
		return StageOutputResource{}, application.ErrInvalidStageOutputRead
	}
	resource, err := r.next.Read(ctx, runRef, application.StageOutputExpectation{
		StageCode: expectation.StageCode, OutputType: expectation.OutputType,
		SchemaVersion: expectation.SchemaVersion, SchemaRef: expectation.SchemaRef,
		QualitySummarySchemaRef:   expectation.QualitySummarySchemaRef,
		ExpectedStageRef:          expectation.ExpectedStageRef,
		ExpectedOutputRef:         expectation.ExpectedOutputRef,
		ExpectedQualitySummaryRef: expectation.ExpectedQualitySummaryRef,
		PayloadValidator:          expectation.PayloadValidator,
		QualitySummaryValidator:   expectation.QualitySummaryValidator,
	})
	if err != nil {
		return StageOutputResource{}, err
	}
	return StageOutputResource{
		Ref: resource.Ref, RunRef: resource.RunRef, StageRef: resource.StageRef,
		AttemptRef: resource.AttemptRef, Kind: resource.Kind,
		Content: append([]byte(nil), resource.Content...),
	}, nil
}
