package app

import (
	"context"
	"errors"

	"example.com/stock-analysis-flow/internal/news/domain"
	evidencecontract "example.com/stock-analysis-flow/internal/news/contract/evidence"
)

var (
	ErrInvalidAuthorizationSnapshot  = errors.New("news.authorization.snapshot_invalid")
	ErrAuthorizationSnapshotConflict = errors.New("news.authorization.snapshot_conflict")
	ErrAuthorizationSnapshotNotFound = evidencecontract.ErrEvidenceAuthorizationSnapshotNotFound
)

// AuthorizationSnapshotRepository is an append-only store for immutable
// NEWS-CTR-002 decisions. It is not a policy evaluator or current-access gate.
type AuthorizationSnapshotWriter interface {
	AppendAuthorizationSnapshot(context.Context, domain.NewsAuthorizationBinding, domain.Observation, domain.NewsItemVersion) error
}

type AuthorizationSnapshotRepository interface {
	GetAuthorizationSnapshot(context.Context, string) (domain.NewsAuthorizationBinding, error)
	GetLatestAuthorizationSnapshotForEvidence(context.Context, string, string, string, domain.AuthorizationContentLevel) (domain.NewsAuthorizationBinding, error)
}

type RecordAuthorizationSnapshot struct {
	repository AuthorizationSnapshotWriter
}

func NewRecordAuthorizationSnapshot(repository AuthorizationSnapshotWriter) (*RecordAuthorizationSnapshot, error) {
	if repository == nil {
		return nil, ErrInvalidAuthorizationSnapshot
	}
	return &RecordAuthorizationSnapshot{repository: repository}, nil
}

func (s *RecordAuthorizationSnapshot) Execute(
	ctx context.Context,
	binding domain.NewsAuthorizationBinding,
	observation domain.Observation,
	version domain.NewsItemVersion,
) error {
	if s == nil || s.repository == nil || ctx == nil ||
		domain.ValidateNewsAuthorizationBindingForEvidence(binding, observation, version) != nil {
		return ErrInvalidAuthorizationSnapshot
	}
	return s.repository.AppendAuthorizationSnapshot(ctx, binding, observation, version)
}
