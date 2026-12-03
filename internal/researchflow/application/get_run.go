package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

// ErrRunNotFound is returned when the requested Run does not exist.
var ErrRunNotFound = errors.New("Researchflow Run not found")

// RunReader is the read-side port for retrieving the persisted execution aggregate.
type RunReader interface {
	GetRun(context.Context, string) (CreateRunResult, error)
}

// GetRunService exposes a stable Application query without leaking Storage models.
type GetRunService struct {
	identity   RequestIdentity
	authorizer RunAccessAuthorizer
	reader     RunReader
}

func NewGetRunService(identity RequestIdentity, authorizer RunAccessAuthorizer, reader RunReader) (*GetRunService, error) {
	if identity == nil || authorizer == nil || reader == nil {
		return nil, errors.New("Researchflow GetRun dependencies are incomplete")
	}
	return &GetRunService{identity: identity, authorizer: authorizer, reader: reader}, nil
}

func (s *GetRunService) GetRun(ctx context.Context, runRef string) (CreateRunResult, error) {
	if s == nil || s.identity == nil || s.authorizer == nil || s.reader == nil {
		return CreateRunResult{}, errors.New("Researchflow GetRun service is not configured")
	}
	if strings.TrimSpace(runRef) == "" || len(runRef) > 255 || strings.TrimSpace(runRef) != runRef {
		return CreateRunResult{}, fmt.Errorf("%w: Run reference is invalid", domain.ErrInvalidCommand)
	}
	callerRef, err := s.identity.AuthenticatedCallerRef(ctx)
	if err != nil || strings.TrimSpace(callerRef) == "" {
		return CreateRunResult{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	if err := s.authorizer.AuthorizeRunRead(ctx, callerRef, runRef); err != nil {
		if errors.Is(err, ErrRunAccessDenied) {
			return CreateRunResult{}, ErrRunAccessDenied
		}
		return CreateRunResult{}, fmt.Errorf("authorize Researchflow Run read: %w", err)
	}
	result, err := s.reader.GetRun(ctx, runRef)
	if err != nil {
		return CreateRunResult{}, fmt.Errorf("read Researchflow Run %q: %w", runRef, err)
	}
	if result.Run.RunRef != runRef || result.Run.Version == 0 || !validRunStatus(result.Run.Status) {
		return CreateRunResult{}, errors.New("Researchflow Run reader returned an inconsistent aggregate identity")
	}
	seenRefs := make(map[string]struct{}, len(result.Stages))
	seenCodes := make(map[string]struct{}, len(result.Stages))
	for _, stage := range result.Stages {
		if stage.StageRef == "" || stage.RunRef != runRef || stage.StageCode == "" || stage.Version == 0 || !validStageStatus(stage.Status) {
			return CreateRunResult{}, errors.New("Researchflow Run reader returned an invalid Stage identity")
		}
		if _, exists := seenRefs[stage.StageRef]; exists {
			return CreateRunResult{}, fmt.Errorf("Researchflow Run reader returned duplicate Stage ref %q", stage.StageRef)
		}
		if _, exists := seenCodes[stage.StageCode]; exists {
			return CreateRunResult{}, fmt.Errorf("Researchflow Run reader returned duplicate Stage code %q", stage.StageCode)
		}
		seenRefs[stage.StageRef] = struct{}{}
		seenCodes[stage.StageCode] = struct{}{}
	}
	if len(result.Stages) == 0 {
		return CreateRunResult{}, errors.New("Researchflow Run reader returned an aggregate without Stages")
	}
	if runStatusTerminal(result.Run.Status) {
		if result.ResultSummary == nil || result.Run.ResultSummaryRef == nil || strings.TrimSpace(*result.Run.ResultSummaryRef) == "" {
			return CreateRunResult{}, errors.New("terminal Researchflow Run is missing its ResultSummary")
		}
	} else if result.ResultSummary != nil || result.Run.ResultSummaryRef != nil {
		return CreateRunResult{}, errors.New("non-terminal Researchflow Run must not expose a ResultSummary")
	}
	if result.Run.InputSnapshotRefs == nil {
		return CreateRunResult{}, errors.New("Researchflow Run reader returned incomplete snapshot collections")
	}
	result.Stages = append([]StageSnapshot(nil), result.Stages...)
	return result, nil
}

func validRunStatus(status string) bool {
	switch status {
	case RunStatusCreated, RunStatusQueued, RunStatusRunning, RunStatusCancelling,
		RunStatusSucceeded, RunStatusPartial, RunStatusFailed, RunStatusCancelled:
		return true
	default:
		return false
	}
}

func validStageStatus(status string) bool {
	switch status {
	case StageStatusPending, StageStatusReady, StageStatusRunning, StageStatusRetryWait,
		StageStatusSucceeded, StageStatusDegraded, StageStatusSkipped, StageStatusFailed,
		StageStatusTimedOut, StageStatusCancelled, StageStatusBlocked:
		return true
	default:
		return false
	}
}
