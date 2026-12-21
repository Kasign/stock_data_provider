package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resultvalidation"
)

// ErrRunResultNotFound means the authorized Run has not reached terminal finalization yet.
var ErrRunResultNotFound = errors.New("Researchflow RunResult not found")

// RunResultReadRecord is the Storage-neutral persisted complete or diagnostic report.
type RunResultReadRecord struct {
	ResultRef     string
	RunRef        string
	SchemaVersion string
	Payload       json.RawMessage
}

// RunResultReader is the read-side port for Researchflow-owned RunResults.
type RunResultReader interface {
	GetRunResult(context.Context, string) (RunResultReadRecord, error)
}

// GetRunResultService exposes an authorized Application query without leaking
// persistence models; it returns the persisted complete or diagnostic RunResult.
type GetRunResultService struct {
	identity   RequestIdentity
	authorizer RunAccessAuthorizer
	runs       DomainRunReader
	results    RunResultReader
}

func NewGetRunResultService(identity RequestIdentity, authorizer RunAccessAuthorizer, runs DomainRunReader, results RunResultReader) (*GetRunResultService, error) {
	if identity == nil || authorizer == nil || runs == nil || results == nil {
		return nil, errors.New("Researchflow GetRunResult dependencies are incomplete")
	}
	return &GetRunResultService{identity: identity, authorizer: authorizer, runs: runs, results: results}, nil
}

func (s *GetRunResultService) GetRunResult(ctx context.Context, runRef string) (RunResultReadRecord, error) {
	if s == nil || s.identity == nil || s.authorizer == nil || s.runs == nil || s.results == nil {
		return RunResultReadRecord{}, errors.New("Researchflow GetRunResult service is not configured")
	}
	if strings.TrimSpace(runRef) == "" || len(runRef) > 255 || strings.TrimSpace(runRef) != runRef {
		return RunResultReadRecord{}, fmt.Errorf("%w: Run reference is invalid", domain.ErrInvalidCommand)
	}
	callerRef, err := s.identity.AuthenticatedCallerRef(ctx)
	if err != nil || strings.TrimSpace(callerRef) == "" {
		return RunResultReadRecord{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	if err := s.authorizer.AuthorizeRunRead(ctx, callerRef, runRef); err != nil {
		if errors.Is(err, ErrRunAccessDenied) {
			return RunResultReadRecord{}, ErrRunAccessDenied
		}
		return RunResultReadRecord{}, fmt.Errorf("authorize Researchflow RunResult read: %w", err)
	}
	run, err := s.runs.GetRunDomain(ctx, runRef)
	if err != nil {
		return RunResultReadRecord{}, fmt.Errorf("read Researchflow Run %q for RunResult: %w", runRef, err)
	}
	if run.Run.Ref != runRef {
		return RunResultReadRecord{}, errors.New("Researchflow Run reader returned an inconsistent identity")
	}
	// Run 还没有进入终态时，报告可能尚未生成，按“尚未找到”处理。
	if !run.Run.Status.Terminal() {
		return RunResultReadRecord{}, ErrRunResultNotFound
	}
	// 一旦 Run 已终结，result_ref 就是强制不变量；缺失代表终态持久化链路有缺陷。
	if run.Run.ResultRef == nil || strings.TrimSpace(*run.Run.ResultRef) == "" {
		return RunResultReadRecord{}, errors.New("terminal Researchflow Run is missing its mandatory RunResult reference")
	}
	result, err := s.results.GetRunResult(ctx, runRef)
	if err != nil {
		return RunResultReadRecord{}, fmt.Errorf("read Researchflow RunResult: %w", err)
	}
	if result.ResultRef != *run.Run.ResultRef || result.RunRef != runRef ||
		result.SchemaVersion != resultvalidation.RunResultPayloadSchemaVersion ||
		len(result.Payload) == 0 || !json.Valid(result.Payload) {
		return RunResultReadRecord{}, errors.New("Researchflow RunResult reader returned an inconsistent identity")
	}
	var identity struct {
		SchemaVersion     string           `json:"schema_version"`
		RunRef            string           `json:"run_ref"`
		ReportStatus      string           `json:"report_status"`
		RunStatus         domain.RunStatus `json:"run_status"`
		TerminationReason string           `json:"termination_reason"`
	}
	if err := json.Unmarshal(result.Payload, &identity); err != nil ||
		identity.SchemaVersion != result.SchemaVersion || identity.RunRef != runRef ||
		(identity.ReportStatus != "complete" && identity.ReportStatus != "diagnostic") ||
		(identity.ReportStatus == "diagnostic" &&
			(identity.RunStatus != run.Run.Status || identity.TerminationReason != run.Run.TerminationReason)) ||
		(identity.ReportStatus == "complete" &&
			(run.Run.Status == domain.RunFailed || run.Run.Status == domain.RunCancelled)) {
		return RunResultReadRecord{}, errors.New("Researchflow RunResult payload is not bound to the authorized Run")
	}
	result.Payload = append(json.RawMessage(nil), result.Payload...)
	return result, nil
}
