package bootstrap

import (
	"context"
	"encoding/json"
	"errors"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

// RunResultRecord is the Bootstrap-facing projection of a persisted complete
// report. The payload stays raw so no layer between Storage and HTTP can
// reshape or re-serialize the frozen RunResult contract.
type RunResultRecord struct {
	ResultRef     string
	RunRef        string
	SchemaVersion string
	Payload       json.RawMessage
}

// GetRunResultUseCase is the authorized read of one Run's complete report.
type GetRunResultUseCase interface {
	GetRunResult(context.Context, string) (RunResultRecord, error)
}

type getRunResultUseCase struct {
	service *application.GetRunResultService
}

func (u getRunResultUseCase) GetRunResult(ctx context.Context, runRef string) (RunResultRecord, error) {
	if u.service == nil {
		return RunResultRecord{}, application.ErrRunResultNotFound
	}
	record, err := u.service.GetRunResult(ctx, runRef)
	if err != nil {
		return RunResultRecord{}, err
	}
	if record.RunRef != runRef || record.ResultRef == "" ||
		len(record.Payload) == 0 || !json.Valid(record.Payload) {
		return RunResultRecord{}, errors.New("stored Researchflow RunResult is incomplete")
	}
	return RunResultRecord{
		ResultRef:     record.ResultRef,
		RunRef:        record.RunRef,
		SchemaVersion: record.SchemaVersion,
		Payload:       append(json.RawMessage(nil), record.Payload...),
	}, nil
}
