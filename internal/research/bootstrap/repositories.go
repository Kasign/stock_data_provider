// Package bootstrap exposes Research-owned persistence and Application assembly to the Root Server.
package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
	"example.com/stock-analysis-flow/internal/research/application"
	"example.com/stock-analysis-flow/internal/research/storage"
)

// Repositories groups Research-owned persistence behind public Application ports.
type Repositories struct {
	contexts application.ContextRepository
	evidence application.EvidenceRepository
	claims   application.ClaimRepository
}

// Service 是 Research Bootstrap 向跨模块消费者提供的稳定用例接口。
// 除 Context/Evidence 用例之外，它还暴露两层规则结论，供 Researchflow 在 Run
// 终态生成结论；Research 仍然是结论语义与落库的唯一 Owner。
type Service interface {
	application.Port
	application.ConclusionPort
	application.NewsCandidateAdmissionPort
}

var _ Service = (*application.Service)(nil)

// NewRepositories creates the Research-owned repositories over the Root-owned database.
func NewRepositories(db *sql.DB) (*Repositories, error) {
	if db == nil {
		return nil, errors.New("Research repositories require the shared SQL database")
	}
	contexts, err := storage.NewContextRepository(db, nil)
	if err != nil {
		return nil, err
	}
	evidence, err := storage.NewEvidenceRepository(db, nil)
	if err != nil {
		return nil, err
	}
	claims, err := storage.NewClaimRepository(db, nil)
	if err != nil {
		return nil, err
	}
	return &Repositories{contexts: contexts, evidence: evidence, claims: claims}, nil
}

// newsEvidenceQueryAdapter keeps the News Application Port translation inside Research.
type newsEvidenceQueryAdapter struct {
	reader newscontract.EvidenceReader
}

func (adapter newsEvidenceQueryAdapter) GetEvidence(
	ctx context.Context,
	request newscontract.GetEvidenceRequest,
) (newscontract.ResearchEvidenceRecord, error) {
	if adapter.reader == nil {
		return newscontract.ResearchEvidenceRecord{}, newscontract.ErrEvidenceAuthorizationUnavailable
	}
	return adapter.reader.Execute(ctx, request)
}

// NewServiceWithClaims assembles Research-owned repositories, News Evidence authorization,
// and the Research Context authorization policy. callerRef must come from a trusted
// Principal supplied by the Root; News authorization adaptation remains inside Research.
func NewServiceWithClaims(
	repositories *Repositories,
	newsReader newscontract.EvidenceReader,
	callerRef string,
) (Service, error) {
	if repositories == nil || repositories.contexts == nil || repositories.evidence == nil ||
		repositories.claims == nil || newsReader == nil ||
		callerRef == "" || callerRef != strings.TrimSpace(callerRef) {
		return nil, errors.New("Research Application dependencies are incomplete")
	}
	authorizer, err := researchnews.NewAuthorizer(newsEvidenceQueryAdapter{reader: newsReader})
	if err != nil {
		return nil, err
	}
	contextAuthorizer, err := application.NewEvidenceContextAuthorizer(callerRef, repositories.evidence, authorizer)
	if err != nil {
		return nil, err
	}
	return application.NewServiceWithClaims(
		repositories.contexts, repositories.evidence, repositories.claims,
		authorizer, nil, nil, contextAuthorizer,
	)
}

// NotificationEventEnvelope 是 Research Bootstrap 对外提供的稳定 Outbox 消息 DTO。
type NotificationEventEnvelope = application.NotificationEventEnvelope

// OutboxDispatchPort 是 Root Server Relay 消费的最小 Outbox 分发契约。
type OutboxDispatchPort interface {
	Claim(context.Context, string, int, time.Duration) ([]NotificationEventEnvelope, error)
	Confirm(context.Context, string, string, string) error
	Retry(context.Context, string, string, string, time.Duration, string) error
	Reject(context.Context, string, string, string, string) error
}

var _ OutboxDispatchPort = (*application.OutboxService)(nil)

// NewOutboxService 在 Research 模块内部组装 Outbox Service，并只返回 Bootstrap 契约。
func NewOutboxService(db *sql.DB) (OutboxDispatchPort, error) {
	if db == nil {
		return nil, errors.New("Research Outbox requires the shared SQL database")
	}
	repository, err := storage.NewOutboxRepository(db)
	if err != nil {
		return nil, err
	}
	return application.NewOutboxService(repository)
}
