package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

type AttemptHistoryReader interface {
	ListAttemptsForRun(context.Context, string) ([]domain.Attempt, error)
}

type AuthorizedRunReader interface {
	GetRun(context.Context, string) (CreateRunResult, error)
}

type AttemptSnapshot struct {
	AttemptRef     string
	RunRef         string
	StageRef       string
	AttemptNo      int
	Status         string
	StartedAt      time.Time
	FinishedAt     *time.Time
	FaultRef       *string
	OutputRef      *string
	ReasonCodes    []string
	DiagnosticRefs []string
}

type GetRunAttemptsService struct {
	runs     AuthorizedRunReader
	attempts AttemptHistoryReader
}

func NewGetRunAttemptsService(runs AuthorizedRunReader, attempts AttemptHistoryReader) (*GetRunAttemptsService, error) {
	if runs == nil || attempts == nil {
		return nil, errors.New("Researchflow Attempt history dependencies are incomplete")
	}
	return &GetRunAttemptsService{runs: runs, attempts: attempts}, nil
}

func (s *GetRunAttemptsService) GetRunAttempts(ctx context.Context, runRef string) ([]AttemptSnapshot, error) {
	if s == nil || s.runs == nil || s.attempts == nil {
		return nil, errors.New("Researchflow Attempt history service is not configured")
	}
	if ctx == nil || strings.TrimSpace(runRef) == "" || len(runRef) > 255 || strings.TrimSpace(runRef) != runRef {
		return nil, fmt.Errorf("%w: Run reference is invalid", domain.ErrInvalidCommand)
	}
	run, err := s.runs.GetRun(ctx, runRef)
	if err != nil {
		return nil, err
	}
	if run.Run.RunRef != runRef || len(run.Stages) == 0 {
		return nil, errors.New("Researchflow Run reader returned an inconsistent aggregate for Attempt history")
	}
	stageRefs := make(map[string]struct{}, len(run.Stages))
	for _, stage := range run.Stages {
		if stage.RunRef != runRef || strings.TrimSpace(stage.StageRef) == "" {
			return nil, errors.New("Researchflow Run reader returned an invalid Stage identity for Attempt history")
		}
		stageRefs[stage.StageRef] = struct{}{}
	}
	records, err := s.attempts.ListAttemptsForRun(ctx, runRef)
	if err != nil {
		return nil, fmt.Errorf("read Researchflow Attempt history for Run %q: %w", runRef, err)
	}
	result := make([]AttemptSnapshot, 0, len(records))
	seen := make(map[string]struct{}, len(records))
	for _, attempt := range records {
		if strings.TrimSpace(attempt.Ref) == "" || strings.TrimSpace(attempt.StageRef) == "" || attempt.Number <= 0 || attempt.StartedAt.IsZero() {
			return nil, errors.New("Researchflow Attempt reader returned an invalid Attempt identity")
		}
		if _, ok := stageRefs[attempt.StageRef]; !ok {
			return nil, errors.New("Researchflow Attempt reader returned an Attempt outside the requested Run")
		}
		if _, ok := seen[attempt.Ref]; ok {
			return nil, fmt.Errorf("Researchflow Attempt reader returned duplicate Attempt ref %q", attempt.Ref)
		}
		seen[attempt.Ref] = struct{}{}
		if !validAttemptStatus(string(attempt.Status)) {
			return nil, errors.New("Researchflow Attempt reader returned an invalid Attempt status")
		}
		for _, detail := range append(append([]string(nil), attempt.ReasonCodes...), attempt.DiagnosticRefs...) {
			if strings.TrimSpace(detail) == "" {
				return nil, errors.New("Researchflow Attempt reader returned an empty diagnostic value")
			}
		}
		if attempt.FinishedAt != nil && attempt.FinishedAt.Before(attempt.StartedAt) {
			return nil, errors.New("Researchflow Attempt reader returned a finish time before its start time")
		}
		result = append(result, AttemptSnapshot{
			AttemptRef: attempt.Ref, RunRef: runRef, StageRef: attempt.StageRef,
			AttemptNo: attempt.Number, Status: string(attempt.Status), StartedAt: attempt.StartedAt.UTC(),
			FinishedAt: cloneAttemptTime(attempt.FinishedAt), FaultRef: cloneAttemptString(attempt.FaultRef),
			OutputRef: cloneAttemptString(attempt.OutputRef), ReasonCodes: cloneAttemptStrings(attempt.ReasonCodes),
			DiagnosticRefs: cloneAttemptStrings(attempt.DiagnosticRefs),
		})
	}
	return result, nil
}

func validAttemptStatus(status string) bool {
	switch domain.AttemptStatus(status) {
	case domain.AttemptRunning, domain.AttemptSucceeded, domain.AttemptDegraded, domain.AttemptFailed, domain.AttemptTimedOut, domain.AttemptCancelled:
		return true
	default:
		return false
	}
}

func cloneAttemptStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	return append([]string(nil), values...)
}

func cloneAttemptTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}

func cloneAttemptString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
