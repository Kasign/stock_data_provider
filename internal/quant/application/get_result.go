// Package application exposes Quant use cases to the Server and Researchflow.
package application

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/stock-analysis-flow/internal/quant/result"
)

const quantResearchflowPrincipal = "service:researchflow"

var (
	ErrInvalidGetResultRequest   = errors.New("invalid quant get-result request")
	ErrResultUnavailable         = errors.New("quant result unavailable")
	ErrInvalidStoredRecord       = errors.New("quant stored result is invalid")
	ErrAuthorizationUnavailable  = errors.New("quant result read unavailable")
	ErrResultAssociationNotFound = errors.New("quant result is not associated with the requested Researchflow Run")
)

type Principal struct {
	SubjectRef string
}

type PrincipalResolver interface {
	Resolve(ctx context.Context) (Principal, error)
}

type PrincipalResolverFunc func(context.Context) (Principal, error)

func (resolve PrincipalResolverFunc) Resolve(ctx context.Context) (Principal, error) {
	return resolve(ctx)
}

type ResultAssociationVerifier interface {
	VerifyResultAssociation(ctx context.Context, runRef, resultID string) error
}

// ResultRecordReader 只读取当前 Run 明确关联的 Quant 结果记录。
type ResultRecordReader interface {
	ReadForRun(ctx context.Context, runRef, resultID string) (result.Record, error)
}

// AccessAuditEvent 记录必要的读取诊断，不保存策略快照或结果正文。
type AccessAuditEvent struct {
	RunRef           string
	SubjectRef       string
	ResourceRef      string
	Decision         string
	ReasonCode       string
	AuthorizationRef string
	OccurredAt       time.Time
}

type AccessAuditor interface {
	RecordResultAccess(ctx context.Context, event AccessAuditEvent) error
}

type GetResult struct {
	reader     ResultRecordReader
	principals PrincipalResolver
	auditor    AccessAuditor
	now        func() time.Time
}

func NewGetResult(reader ResultRecordReader, principals PrincipalResolver, auditor AccessAuditor, now func() time.Time) (*GetResult, error) {
	if reader == nil || principals == nil || auditor == nil || now == nil {
		return nil, ErrInvalidGetResultRequest
	}
	return &GetResult{reader: reader, principals: principals, auditor: auditor, now: now}, nil
}

// Execute 的 RunRef 必须来自 Worker 加载的执行快照。
func (usecase *GetResult) Execute(ctx context.Context, runRef, resultID string) (result.Envelope, error) {
	if usecase == nil || ctx == nil || !validText(runRef) || !validResultID(resultID) {
		return result.Envelope{}, ErrInvalidGetResultRequest
	}
	if err := ctx.Err(); err != nil {
		return result.Envelope{}, err
	}
	principal, err := usecase.principals.Resolve(ctx)
	if err != nil {
		return result.Envelope{}, errors.Join(ErrResultUnavailable, err)
	}
	if err := ctx.Err(); err != nil {
		return result.Envelope{}, err
	}
	now := usecase.now()
	if now.IsZero() || now.Location() != time.UTC {
		return result.Envelope{}, ErrResultUnavailable
	}
	if !validText(principal.SubjectRef) || principal.SubjectRef != quantResearchflowPrincipal {
		if auditErr := usecase.recordAudit(ctx, AccessAuditEvent{
			RunRef: runRef, SubjectRef: principal.SubjectRef, ResourceRef: resultID,
			Decision: "denied", ReasonCode: "unexpected_internal_caller", OccurredAt: now,
		}); auditErr != nil {
			return result.Envelope{}, auditErr
		}
		return result.Envelope{}, ErrResultUnavailable
	}

	record, err := usecase.reader.ReadForRun(ctx, runRef, resultID)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return result.Envelope{}, ctxErr
		}
		decision, reason := "unknown", "result_read_failed"
		if errors.Is(err, ErrResultAssociationNotFound) {
			decision, reason = "denied", "result_not_associated_with_run"
		}
		if auditErr := usecase.recordAudit(ctx, AccessAuditEvent{
			RunRef: runRef, SubjectRef: principal.SubjectRef, ResourceRef: resultID,
			Decision: decision, ReasonCode: reason, OccurredAt: now,
		}); auditErr != nil {
			return result.Envelope{}, auditErr
		}
		return result.Envelope{}, errors.Join(ErrResultUnavailable, err)
	}
	if err := ctx.Err(); err != nil {
		return result.Envelope{}, err
	}
	record, err = record.ValidatedSnapshot()
	if err != nil || record.Manifest.ResultID != resultID {
		if auditErr := usecase.recordAudit(ctx, AccessAuditEvent{
			RunRef: runRef, SubjectRef: principal.SubjectRef, ResourceRef: resultID,
			Decision: "unknown", ReasonCode: "stored_result_invalid", OccurredAt: now,
		}); auditErr != nil {
			return result.Envelope{}, auditErr
		}
		return result.Envelope{}, ErrInvalidStoredRecord
	}
	payload, err := result.DecodePayload(record.Manifest.ResultType, record.Manifest.PayloadSchemaVersion, record.Payload)
	if err != nil {
		if auditErr := usecase.recordAudit(ctx, AccessAuditEvent{
			RunRef: runRef, SubjectRef: principal.SubjectRef, ResourceRef: resultID,
			Decision: "unknown", ReasonCode: "unsupported_result_payload", OccurredAt: now,
		}); auditErr != nil {
			return result.Envelope{}, auditErr
		}
		return result.Envelope{}, result.ErrUnsupportedPayload
	}

	// authorization_ref 仅标识本次内部读取来源，不再承载策略版本或授权证明。
	authorizationRef := "researchflow:" + runRef
	envelope, err := result.BuildEnvelope(record.Manifest, authorizationRef, payload)
	if err != nil || envelope.ValidateAgainstManifest(record.Manifest) != nil {
		if auditErr := usecase.recordAudit(ctx, AccessAuditEvent{
			RunRef: runRef, SubjectRef: principal.SubjectRef, ResourceRef: resultID,
			Decision: "unknown", ReasonCode: "result_envelope_invalid", OccurredAt: now,
		}); auditErr != nil {
			return result.Envelope{}, auditErr
		}
		return result.Envelope{}, ErrInvalidStoredRecord
	}
	if err := ctx.Err(); err != nil {
		return result.Envelope{}, err
	}
	if err := usecase.recordAudit(ctx, AccessAuditEvent{
		RunRef: runRef, SubjectRef: principal.SubjectRef, ResourceRef: resultID,
		Decision: "allowed", ReasonCode: "result_read", AuthorizationRef: authorizationRef, OccurredAt: now,
	}); err != nil {
		return result.Envelope{}, err
	}
	return envelope, nil
}

func (usecase *GetResult) recordAudit(ctx context.Context, event AccessAuditEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := usecase.auditor.RecordResultAccess(ctx, event); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		slog.Warn("Quant result access diagnostic write failed",
			"run_ref", event.RunRef, "resource_ref", event.ResourceRef,
			"reason_code", event.ReasonCode, "error", err)
	}
	return ctx.Err()
}

func validResultID(value string) bool {
	const prefix = "quant_result:sha256:"
	digest := strings.TrimPrefix(value, prefix)
	if digest == value || len(digest) != 64 {
		return false
	}
	for _, r := range digest {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func validText(value string) bool {
	return utf8.ValidString(value) && value != "" && strings.TrimSpace(value) == value
}
