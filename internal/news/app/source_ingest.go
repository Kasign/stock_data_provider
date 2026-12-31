package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

// CurrentIngestPolicyIdentityTransaction 在 Identity 写事务内锁定并读取当前策略组合。
// 生产实现必须使用与 Observation 写入相同的数据库事务。
type LockedIngestPolicies struct {
	SourcePolicy             domain.SourcePolicy
	EndpointPolicy           *domain.EndpointPolicy
	ProviderPolicy           *domain.ProviderOutputPolicy
	SourcePolicyHash         string
	EndpointPolicyHash       string
	ProviderOutputPolicyHash string
}

type CurrentIngestPolicyIdentityTransaction interface {
	LockCurrentIngestPolicies(
		context.Context,
		string, string, string,
	) (LockedIngestPolicies, error)
}

var (
	ErrSourcePersistencePolicyUnavailable = errors.New("news: source persistence policy unavailable")
	ErrSourcePersistencePolicyDenied      = errors.New("news: source persistence policy denied")
)

// IngestCollectedSourceRequest 将一次已完成的 Feed 采集结果转为 Observation 与 NewsItemVersion。
// Observation 仅保存候选元数据；Feed 正文/摘要不在本用例中持久化。
// IngestCollectedSourceResult 将一次写入得到的 Observation 与精确内容版本绑定返回。
//
// 两个对象来自同一数据库事务；调用方不能通过 NewsID 或指纹反查“最新版本”，
// 否则并发写入时可能把另一条请求的版本误当成本次写入结果。
type IngestCollectedSourceResult struct {
	Observation domain.Observation
	Version     domain.NewsItemVersion
}

type IngestCollectedSourceRequest struct {
	Collection        CollectSourceResult
	IdempotencyPrefix string
	Purpose           domain.Purpose
	Retention         time.Duration
}

// IngestCollectedSource 在每条 Observation 写事务内锁定并复核当前 Source/Endpoint 策略，
// 再评估元数据持久化权限，避免授权预检与持久化之间发生撤销竞态。
type IngestCollectedSource struct {
	ingest    *candidateIngest
	sources   SourceCatalog
	providers ProviderOutputPolicyResolver
	now       func() time.Time
}

// NewIngestCollectedSource 是可由 Server 组合根调用的公开构造器。底层候选写入器
// 始终在 app 包内创建，不向调用方暴露绕过 Source 授权的写入入口。
func NewIngestCollectedSource(
	repository IdentityRepository,
	newID func() string,
	sources SourceCatalog,
) (*IngestCollectedSource, error) {
	return NewIngestCollectedSourceWithProviderPolicies(repository, newID, sources, nil)
}

// NewIngestCollectedSourceWithProviderPolicies 为 direct source 注册增加自身
// 输出策略绑定。provider resolver 为空时，任何带 Provider 绑定的登记都会
// fail-closed；无 Provider 绑定的 RSS/Licensed 登记保持既有行为。
func NewIngestCollectedSourceWithProviderPolicies(
	repository IdentityRepository,
	newID func() string,
	sources SourceCatalog,
	providers ProviderOutputPolicyResolver,
) (*IngestCollectedSource, error) {
	if repository == nil || newID == nil || sources == nil {
		return nil, ErrSourcePersistencePolicyUnavailable
	}
	return &IngestCollectedSource{
		ingest: newCandidateIngest(repository, newID), sources: sources, providers: providers, now: time.Now,
	}, nil
}

func (u *IngestCollectedSource) Execute(ctx context.Context, request IngestCollectedSourceRequest) ([]domain.Observation, error) {
	results, err := u.ExecuteWithVersions(ctx, request)
	if err != nil {
		return nil, err
	}
	observations := make([]domain.Observation, 0, len(results))
	for _, result := range results {
		observations = append(observations, result.Observation)
	}
	return observations, nil
}

// ExecuteWithVersions keeps the persisted Observation and the exact
// NewsItemVersion written in the same transaction so G4 can bind Evidence to
// a real content version instead of reconstructing one from a fingerprint.
func (u *IngestCollectedSource) ExecuteWithVersions(ctx context.Context, request IngestCollectedSourceRequest) ([]IngestCollectedSourceResult, error) {
	if u == nil || u.ingest == nil || u.sources == nil || ctx == nil {
		return nil, ErrInvalidRequest
	}
	result := request.Collection
	sourceID := strings.TrimSpace(result.SourceID)
	endpointID := strings.TrimSpace(result.EndpointID)
	prefix := strings.TrimSpace(request.IdempotencyPrefix)
	if sourceID == "" || endpointID == "" || prefix == "" ||
		request.Purpose == "" || result.CollectionPurpose == "" ||
		request.Purpose != result.CollectionPurpose || request.Retention <= 0 ||
		result.PolicyEvaluatedAt.IsZero() || !domain.ValidNewsPolicyHash(strings.TrimSpace(result.SourcePolicyHash)) ||
		!result.hasValidCollectionSeal() {
		return nil, ErrInvalidRequest
	}

	registration, err := u.sources.LookupEndpoint(ctx, sourceID, endpointID)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, errors.Join(ErrSourcePersistencePolicyUnavailable, err)
	}
	if registration.SourceID != sourceID || registration.EndpointID != endpointID ||
		!registration.Enabled ||
		(registration.EndpointPolicy == nil && result.EndpointPolicyHash != "") ||
		(registration.EndpointPolicy != nil && !domain.ValidNewsPolicyHash(result.EndpointPolicyHash)) {
		return nil, ErrSourcePersistencePolicyUnavailable
	}

	providerCode := strings.TrimSpace(registration.ProviderCode)
	providerRef := strings.TrimSpace(registration.ProviderOutputPolicyRef)
	if providerCode == "" {
		if providerRef != "" {
			return nil, ErrProviderOutputPolicyUnavailable
		}
	} else {
		if providerRef == "" || u.providers == nil {
			return nil, ErrProviderOutputPolicyUnavailable
		}
		binding, err := u.providers.ResolveProviderOutputPolicy(ctx, providerCode)
		if err != nil || strings.TrimSpace(binding.ProviderCode) != providerCode ||
			strings.TrimSpace(binding.PolicyRef) != providerRef {
			return nil, ErrProviderOutputPolicyUnavailable
		}
	}

	now := u.now().UTC()
	if result.PolicyEvaluatedAt.After(now) {
		return nil, ErrSourcePersistencePolicyUnavailable
	}
	policyRequest := domain.CollectionPolicyRequest{
		AccessMethod: registration.AccessMethod,
		Purpose:      request.Purpose,
		ContentKind:  domain.ContentAbstract,
		StorageMode:  domain.StoragePersistentExcerpt,
		Retention:    request.Retention,
	}

	trace := ObservationPolicyTrace{
		SourcePolicyHash:  result.SourcePolicyHash,
		PolicyEvaluatedAt: result.PolicyEvaluatedAt.UTC(),
		Retention:         request.Retention,
	}
	if registration.EndpointPolicy != nil {
		trace.EndpointID = endpointID
		trace.EndpointPolicyHash = result.EndpointPolicyHash
	}
	trace.ProviderOutputPolicyRef = providerRef

	// 先完整预检批次，避免前几条已写入后才发现后续条目混入其他 Provider 候选。
	for _, entry := range result.Entries {
		entryProviderCode := strings.TrimSpace(entry.Candidate.ProviderCode)
		if providerCode == "" {
			if entryProviderCode != "" {
				return nil, ErrProviderOutputPolicyRequired
			}
			continue
		}
		if entryProviderCode != "" && entryProviderCode != providerCode {
			return nil, ErrProviderOutputPolicyRequired
		}
	}

	checkPersistencePolicy := func(tx IdentityTransaction, observation *domain.Observation) error {
		policyTx, ok := tx.(CurrentIngestPolicyIdentityTransaction)
		if !ok {
			return ErrSourcePersistencePolicyUnavailable
		}
		locked, policyErr := policyTx.LockCurrentIngestPolicies(ctx, sourceID, endpointID, providerRef)
		if policyErr != nil {
			return errors.Join(ErrSourcePersistencePolicyUnavailable, policyErr)
		}
		if locked.SourcePolicyHash != result.SourcePolicyHash ||
			locked.EndpointPolicyHash != result.EndpointPolicyHash {
			return ErrSourcePersistencePolicyUnavailable
		}
		if (providerCode == "") != (locked.ProviderPolicy == nil) {
			return errors.Join(ErrProviderOutputPolicyUnavailable, ErrSourcePersistencePolicyUnavailable)
		}
		if observation != nil && providerCode != "" {
			observation.ProviderOutputPolicyHash = locked.ProviderOutputPolicyHash
		}
		decision := domain.EvaluateCandidateCollectionPolicy(
			locked.ProviderPolicy, locked.SourcePolicy, locked.EndpointPolicy, policyRequest, u.now().UTC(),
		)
		if !decision.Allowed {
			return errors.Join(ErrSourcePersistencePolicyDenied, errors.New(decision.ReasonCode))
		}
		return nil
	}
	if len(result.Entries) == 0 {
		err := u.ingest.repository.WithinIdentityTransaction(ctx, func(tx IdentityTransaction) error {
			return checkPersistencePolicy(tx, nil)
		})
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if err != nil {
			return nil, errors.Join(ErrIdentityTransaction, err)
		}
		return []IngestCollectedSourceResult{}, nil
	}

	ingested := make([]IngestCollectedSourceResult, 0, len(result.Entries))
	for _, entry := range result.Entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		candidate := entry.Candidate
		candidate.ProviderCode = providerCode
		// Observation 保存候选元数据；获准的来源摘要写入 NewsItemVersion，不把未识别正文升级为全文。
		candidate.ProviderSummary = ""
		content := domain.RestrictContentLayers(entry.Content, policyRequest.ContentKind)
		contentFingerprint := domain.BuildVersionFingerprint(candidate, content)
		canonicalURL := ""
		if candidate.RawURL != "" {
			if resolvedURL, allowed := resolveRegisteredSourceURL(
				candidate.RawURL, sourceItemBaseURL(registration), registration.URLPolicy,
			); allowed {
				canonicalURL = resolvedURL
				candidate.CanonicalURL = resolvedURL
			}
		}
		identityDigest := sha256.Sum256([]byte(
			sourceID + "\x00" + candidate.SourceItemID + "\x00" + candidate.RawURL + "\x00" +
				canonicalURL + "\x00" + contentFingerprint,
		))
		idempotencyKey := prefix + "/" + hex.EncodeToString(identityDigest[:])
		observation, version, ingestErr := u.ingest.executeWithPolicyTraceAndCheckAndContentWithVersion(
			ctx, sourceID, idempotencyKey, candidate, content,
			registration.URLPolicy, trace, checkPersistencePolicy,
		)
		if ingestErr != nil {
			return nil, ingestErr
		}
		ingested = append(ingested, IngestCollectedSourceResult{Observation: observation, Version: version})
	}
	return ingested, nil
}
