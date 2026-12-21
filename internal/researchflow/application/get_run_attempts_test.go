package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

type attemptHistoryReaderStub struct {
	attempts []domain.Attempt
	err      error
	runRef   string
	calls    int
}

func (s *attemptHistoryReaderStub) ListAttemptsForRun(_ context.Context, runRef string) ([]domain.Attempt, error) {
	s.calls++
	s.runRef = runRef
	return s.attempts, s.err
}

func TestGetRunAttemptsReturnsAuthorizedStageBoundHistory(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	finished := now.Add(time.Second)
	faultRef := "fault_attempt"
	outputRef := "output_attempt"
	reader := &attemptHistoryReaderStub{attempts: []domain.Attempt{
		{Ref: "attempt-1", StageRef: "stage-1", Number: 1, Status: domain.AttemptFailed, StartedAt: now, FinishedAt: &finished, FaultRef: &faultRef, ReasonCodes: []string{"provider_timeout"}, DiagnosticRefs: []string{`{"provider":"quote","timeout_ms":3000}`}},
		{Ref: "attempt-2", StageRef: "stage-1", Number: 2, Status: domain.AttemptSucceeded, StartedAt: finished, OutputRef: &outputRef},
	}}
	runReader := &runReaderStub{result: validReadResult()}
	authorizedRunReader := newGetRunService(t, runReader, &getRunAuthorizerStub{})
	service, err := NewGetRunAttemptsService(authorizedRunReader, reader)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.GetRunAttempts(context.Background(), "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if reader.calls != 1 || reader.runRef != "run-1" || len(got) != 2 {
		t.Fatalf("unexpected Attempt history: calls=%d run=%q attempts=%+v", reader.calls, reader.runRef, got)
	}
	if got[0].RunRef != "run-1" || got[0].StageRef != "stage-1" || got[0].Status != string(domain.AttemptFailed) ||
		got[0].FinishedAt == nil || got[0].FaultRef == nil || *got[0].FaultRef != faultRef ||
		len(got[0].ReasonCodes) != 1 || got[0].ReasonCodes[0] != "provider_timeout" ||
		len(got[0].DiagnosticRefs) != 1 || got[0].DiagnosticRefs[0] != `{"provider":"quote","timeout_ms":3000}` ||
		got[1].OutputRef == nil || *got[1].OutputRef != outputRef {
		t.Fatalf("Attempt projection lost persisted fields: %+v", got)
	}
}

func TestGetRunAttemptsRejectsAttemptOutsideAuthorizedRun(t *testing.T) {
	reader := &attemptHistoryReaderStub{attempts: []domain.Attempt{{
		Ref: "attempt-foreign", StageRef: "stage-other", Number: 1,
		Status: domain.AttemptRunning, StartedAt: time.Now().UTC(),
	}}}
	service, err := NewGetRunAttemptsService(newGetRunService(t, &runReaderStub{result: validReadResult()}, &getRunAuthorizerStub{}), reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetRunAttempts(context.Background(), "run-1"); err == nil {
		t.Fatal("Attempt from a Stage outside the authorized Run was accepted")
	}
}

func TestGetRunAttemptsDoesNotReadHistoryWhenRunAuthorizationFails(t *testing.T) {
	denied := &getRunAuthorizerStub{err: ErrRunAccessDenied}
	runReader := &runReaderStub{result: validReadResult()}
	authorizedRunReader, err := NewGetRunService(getRunIdentityStub{caller: "owner"}, denied, runReader)
	if err != nil {
		t.Fatal(err)
	}
	history := &attemptHistoryReaderStub{}
	service, err := NewGetRunAttemptsService(authorizedRunReader, history)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetRunAttempts(context.Background(), "run-1"); !errors.Is(err, ErrRunAccessDenied) {
		t.Fatalf("error = %v, want Run access denied", err)
	}
	if history.calls != 0 {
		t.Fatal("unauthorized Run reached Attempt history storage")
	}
}

func TestGetRunAttemptsRejectsInvalidRunReferenceBeforeRead(t *testing.T) {
	history := &attemptHistoryReaderStub{}
	service, err := NewGetRunAttemptsService(newGetRunService(t, &runReaderStub{result: validReadResult()}, &getRunAuthorizerStub{}), history)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetRunAttempts(context.Background(), " run-1"); !errors.Is(err, domain.ErrInvalidCommand) {
		t.Fatalf("error = %v, want invalid command", err)
	}
	if history.calls != 0 {
		t.Fatal("invalid Run reference reached Attempt history storage")
	}
}
