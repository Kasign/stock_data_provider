package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

var (
	ErrIdentityTransaction               = errors.New("news: formal ingest transaction failed")
	ErrObservationIdempotencyConflict    = errors.New("news: observation idempotency key reused with different payload")
	ErrObservationPayloadPurged          = errors.New("news: observation payload has been purged")
	ErrObservationRetentionResultInvalid = errors.New("news: invalid observation retention purge result")
	ErrProviderOutputPolicyRequired      = errors.New("news: provider output policy evaluation required")
	ErrNewsIdentityConflict              = errors.New("news: URL and source-native identity conflict")
	ErrCanonicalURLHashCollision         = errors.New("news: canonical URL hash collision")
)

// IdentityRepository 在一个 MariaDB 事务中完成身份解析、新闻主体、来源身份、Observation 和内容版本写入。
type IdentityRepository interface {
	WithinIdentityTransaction(context.Context, func(IdentityTransaction) error) error
}

// IdentityTransaction 的调用顺序固定为：策略锁、全局 URL 锁、来源原生 ID 锁、主体/版本/Observation 写入。
type IdentityTransaction interface {
	FindNewsItemByCanonicalURL(context.Context, string, string) (domain.NewsItem, bool, error)
	FindNewsItemByID(context.Context, string) (domain.NewsItem, bool, error)
	FindIdentityCredentials(context.Context, string, []domain.IdentityCredential) ([]domain.IdentityCredential, error)
	CreateNewsItem(context.Context, domain.NewsItem) error
	UpdateNewsItem(context.Context, domain.NewsItem) error
	SaveIdentityCredentials(context.Context, []domain.IdentityCredential) error
	AppendObservation(context.Context, domain.Observation) (domain.Observation, error)
	LatestNewsItemVersion(context.Context, string) (domain.NewsItemVersion, bool, error)
	// NewsItemVersionByObservationID 只返回由这次 Observation 实际创建的版本，不按 NewsID 猜版本。
	NewsItemVersionByObservationID(context.Context, string) (domain.NewsItemVersion, bool, error)
	AppendNewsItemVersion(context.Context, domain.NewsItemVersion) error
}

// candidateIngest 是正式新闻入库的唯一底层用例。
type candidateIngest struct {
	repository IdentityRepository
	now        func() time.Time
	newID      func() string
}

func newCandidateIngest(repository IdentityRepository, newID func() string) *candidateIngest {
	return &candidateIngest{repository: repository, now: time.Now, newID: newID}
}

type ObservationPolicyTrace struct {
	SourcePolicyHash         string
	EndpointID               string
	EndpointPolicyHash       string
	ProviderOutputPolicyRef  string
	ProviderOutputPolicyHash string
	PolicyEvaluatedAt        time.Time
	Retention                time.Duration
	// PreserveExistingContent prevents a search-provider observation from
	// replacing publisher content already attached to the same News identity.
	PreserveExistingContent bool
}

func (u *candidateIngest) executeUnscoped(ctx context.Context, sourceID, idempotencyKey string, candidate domain.Candidate, policy domain.SourceURLPolicy) (domain.Observation, error) {
	if strings.TrimSpace(candidate.ProviderCode) != "" {
		return domain.Observation{}, ErrProviderOutputPolicyRequired
	}
	return u.executeCore(ctx, sourceID, idempotencyKey, candidate, domain.ContentLayers{}, policy, ObservationPolicyTrace{}, nil)
}

func (u *candidateIngest) executeWithPolicyTrace(ctx context.Context, sourceID, idempotencyKey string, candidate domain.Candidate, policy domain.SourceURLPolicy, trace ObservationPolicyTrace) (domain.Observation, error) {
	return u.executeWithPolicyTraceAndCheck(ctx, sourceID, idempotencyKey, candidate, policy, trace, nil)
}

func (u *candidateIngest) executeWithPolicyTraceAndCheck(
	ctx context.Context,
	sourceID, idempotencyKey string,
	candidate domain.Candidate,
	policy domain.SourceURLPolicy,
	trace ObservationPolicyTrace,
	beforePersist func(IdentityTransaction, *domain.Observation) error,
) (domain.Observation, error) {
	return u.executeWithPolicyTraceAndCheckAndContent(
		ctx, sourceID, idempotencyKey, candidate, domain.ContentLayers{},
		policy, trace, beforePersist,
	)
}

func (u *candidateIngest) executeWithPolicyTraceAndCheckAndContent(
	ctx context.Context,
	sourceID, idempotencyKey string,
	candidate domain.Candidate,
	content domain.ContentLayers,
	policy domain.SourceURLPolicy,
	trace ObservationPolicyTrace,
	beforePersist func(IdentityTransaction, *domain.Observation) error,
) (domain.Observation, error) {
	observation, _, err := u.executeWithPolicyTraceAndCheckAndContentWithVersion(
		ctx, sourceID, idempotencyKey, candidate, content, policy, trace, beforePersist,
	)
	return observation, err
}

func (u *candidateIngest) executeWithPolicyTraceAndCheckAndContentWithVersion(
	ctx context.Context,
	sourceID, idempotencyKey string,
	candidate domain.Candidate,
	content domain.ContentLayers,
	policy domain.SourceURLPolicy,
	trace ObservationPolicyTrace,
	beforePersist func(IdentityTransaction, *domain.Observation) error,
) (domain.Observation, domain.NewsItemVersion, error) {
	trace.SourcePolicyHash = strings.TrimSpace(trace.SourcePolicyHash)
	trace.EndpointID = strings.TrimSpace(trace.EndpointID)
	trace.EndpointPolicyHash = strings.TrimSpace(trace.EndpointPolicyHash)
	trace.ProviderOutputPolicyRef = strings.TrimSpace(trace.ProviderOutputPolicyRef)
	trace.ProviderOutputPolicyHash = strings.TrimSpace(trace.ProviderOutputPolicyHash)
	providerOnly := trace.SourcePolicyHash == "" && trace.ProviderOutputPolicyRef != "" && trace.EndpointID == "" && trace.EndpointPolicyHash == ""
	if trace.PolicyEvaluatedAt.IsZero() || trace.Retention <= 0 {
		return domain.Observation{}, domain.NewsItemVersion{}, ErrInvalidRequest
	}
	if beforePersist == nil && !providerOnly && !domain.ValidNewsPolicyHash(trace.SourcePolicyHash) {
		return domain.Observation{}, domain.NewsItemVersion{}, ErrInvalidRequest
	}
	if (strings.TrimSpace(candidate.ProviderCode) != "" ||
		trace.ProviderOutputPolicyRef != "" || trace.ProviderOutputPolicyHash != "") && beforePersist == nil {
		return domain.Observation{}, domain.NewsItemVersion{}, ErrProviderOutputPolicyRequired
	}
	trace.PolicyEvaluatedAt = trace.PolicyEvaluatedAt.UTC()
	return u.executeCoreWithVersion(ctx, sourceID, idempotencyKey, candidate, content, policy, trace, beforePersist)
}

func (u *candidateIngest) executeCore(
	ctx context.Context,
	sourceID, idempotencyKey string,
	candidate domain.Candidate,
	content domain.ContentLayers,
	policy domain.SourceURLPolicy,
	trace ObservationPolicyTrace,
	beforePersist func(IdentityTransaction, *domain.Observation) error,
) (domain.Observation, error) {
	observation, _, err := u.executeCoreWithVersion(
		ctx, sourceID, idempotencyKey, candidate, content, policy, trace, beforePersist,
	)
	return observation, err
}

func (u *candidateIngest) executeCoreWithVersion(
	ctx context.Context,
	sourceID, idempotencyKey string,
	candidate domain.Candidate,
	content domain.ContentLayers,
	policy domain.SourceURLPolicy,
	trace ObservationPolicyTrace,
	beforePersist func(IdentityTransaction, *domain.Observation) error,
) (domain.Observation, domain.NewsItemVersion, error) {
	if u == nil || u.repository == nil || u.newID == nil || ctx == nil {
		return domain.Observation{}, domain.NewsItemVersion{}, ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return domain.Observation{}, domain.NewsItemVersion{}, err
	}
	sourceID = strings.TrimSpace(sourceID)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if sourceID == "" || idempotencyKey == "" {
		return domain.Observation{}, domain.NewsItemVersion{}, ErrInvalidRequest
	}

	observedAt := u.now().UTC()
	candidate = domain.NormalizeCandidate(candidate, observedAt, candidate.QueryDimension)
	content = domain.NormalizeContentLayers(content)
	canonicalURL := strings.TrimSpace(candidate.CanonicalURL)
	candidate.CanonicalURL = ""
	if canonicalURL != "" {
		decision := domain.EvaluateSourceURL(canonicalURL, policy)
		if trace.SourcePolicyHash == "" && trace.ProviderOutputPolicyRef != "" {
			decision = domain.EvaluateSearchResultURL(canonicalURL)
		}
		if decision.Allowed {
			candidate.CanonicalURL = decision.CanonicalURL
		}
	}
	if candidate.CanonicalURL == "" && candidate.RawURL != "" {
		decision := domain.EvaluateSourceURL(candidate.RawURL, policy)
		if decision.Allowed {
			candidate.CanonicalURL = decision.CanonicalURL
		}
	}
	canonicalURLHash := ""
	if candidate.CanonicalURL != "" {
		sum := sha256.Sum256([]byte(candidate.CanonicalURL))
		canonicalURLHash = hex.EncodeToString(sum[:])
	}
	fingerprint := domain.BuildVersionFingerprint(candidate, content)
	observation := domain.Observation{
		ID: strings.TrimSpace(u.newID()), IdempotencyKey: idempotencyKey,
		SourceID: sourceID, ProviderCode: candidate.ProviderCode, QueryDimension: candidate.QueryDimension,
		EndpointID: trace.EndpointID, SourcePolicyHash: trace.SourcePolicyHash,
		EndpointPolicyHash:       trace.EndpointPolicyHash,
		ProviderOutputPolicyRef:  trace.ProviderOutputPolicyRef,
		ProviderOutputPolicyHash: trace.ProviderOutputPolicyHash,
		PolicyEvaluatedAt:        trace.PolicyEvaluatedAt, Candidate: candidate, ObservedAt: observedAt,
	}
	if trace.Retention > 0 {
		observation.RetentionUntil = observedAt.Add(trace.Retention).UTC()
	}
	if observation.ID == "" {
		return domain.Observation{}, domain.NewsItemVersion{}, ErrInvalidRequest
	}

	credentials, err := domain.BuildIdentityCredentials(sourceID, candidate.SourceItemID)
	if err != nil {
		return domain.Observation{}, domain.NewsItemVersion{}, err
	}
	for i := range credentials {
		credentials[i].ObservedAt = observedAt
	}
	if candidate.CanonicalURL == "" && len(credentials) == 0 {
		if candidate.RawURL != "" {
			observation.IdentityStatus = domain.ObservationConflict
			observation.ReasonCode = "news.identity.url_rejected"
		} else {
			observation.IdentityStatus = domain.ObservationUnidentified
			observation.ReasonCode = "news.identity.credential_required"
		}
	}

	var persisted domain.Observation
	var persistedVersion domain.NewsItemVersion
	err = u.repository.WithinIdentityTransaction(ctx, func(tx IdentityTransaction) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if beforePersist != nil {
			if err := beforePersist(tx, &observation); err != nil {
				return err
			}
		}
		if observation.SourcePolicyHash != "" && !domain.ValidNewsPolicyHash(observation.SourcePolicyHash) {
			return ErrInvalidRequest
		}
		if observation.EndpointPolicyHash != "" && !domain.ValidNewsPolicyHash(observation.EndpointPolicyHash) {
			return ErrInvalidRequest
		}
		if observation.ProviderOutputPolicyRef != "" && !domain.ValidNewsPolicyHash(observation.ProviderOutputPolicyHash) {
			return ErrProviderOutputPolicyRequired
		}
		if observation.ProviderOutputPolicyRef == "" && observation.SourcePolicyHash == "" {
			return ErrInvalidRequest
		}
		if candidate.CanonicalURL == "" && len(credentials) == 0 {
			persisted, err = tx.AppendObservation(ctx, observation)
			return err
		}

		var urlItem domain.NewsItem
		urlMatched := false
		if candidate.CanonicalURL != "" {
			var findErr error
			urlItem, urlMatched, findErr = tx.FindNewsItemByCanonicalURL(ctx, candidate.CanonicalURL, canonicalURLHash)
			if errors.Is(findErr, ErrCanonicalURLHashCollision) {
				observation.IdentityStatus = domain.ObservationConflict
				observation.ReasonCode = "news.identity.canonical_url_hash_collision"
				observation.NewsID = ""
				persisted, findErr = tx.AppendObservation(ctx, observation)
				return findErr
			}
			if findErr != nil {
				return findErr
			}
		}

		var nativeResolution domain.IdentityResolution
		var existingCredentials []domain.IdentityCredential
		if len(credentials) > 0 {
			existingCredentials, err = tx.FindIdentityCredentials(ctx, sourceID, credentials)
			if err != nil {
				return err
			}
			nativeResolution = domain.ResolveIdentity(sourceID, credentials, existingCredentials)
		} else {
			nativeResolution = domain.IdentityResolution{Status: domain.IdentityNew}
		}

		if nativeResolution.Status == domain.IdentityConflict {
			observation.IdentityStatus = domain.ObservationConflict
			observation.ReasonCode = nativeResolution.Reason
			persisted, err = tx.AppendObservation(ctx, observation)
			return err
		}
		if urlMatched && nativeResolution.Status == domain.IdentityMatched && urlItem.ID != nativeResolution.NewsID {
			observation.IdentityStatus = domain.ObservationConflict
			observation.ReasonCode = "news.identity.multiple_items"
			persisted, err = tx.AppendObservation(ctx, observation)
			return err
		}

		newItem := false
		var item domain.NewsItem
		switch {
		case urlMatched:
			item = urlItem
		case nativeResolution.Status == domain.IdentityMatched:
			var urlErr error
			item, _, urlErr = tx.FindNewsItemByID(ctx, nativeResolution.NewsID)
			if urlErr != nil {
				return urlErr
			}
			if item.ID == "" {
				return errors.New("news.identity.native_item_missing")
			}
			if candidate.CanonicalURL != "" && item.CanonicalURL != "" && item.CanonicalURL != candidate.CanonicalURL {
				observation.IdentityStatus = domain.ObservationConflict
				observation.ReasonCode = "news.identity.canonical_url_mismatch"
				persisted, err = tx.AppendObservation(ctx, observation)
				return err
			}
		default:
			item = domain.NewsItem{ID: strings.TrimSpace(u.newID()) + "-news"}
			if item.ID == "-news" {
				return ErrInvalidRequest
			}
			newItem = true
		}

		if item.ID == "" {
			return errors.New("news.identity.resolved_item_id_missing")
		}
		identityChanged := false
		if candidate.CanonicalURL != "" {
			if item.CanonicalURL != "" && item.CanonicalURL != candidate.CanonicalURL {
				observation.IdentityStatus = domain.ObservationConflict
				observation.ReasonCode = "news.identity.canonical_url_mismatch"
				persisted, err = tx.AppendObservation(ctx, observation)
				return err
			}
			identityChanged = item.CanonicalURL != candidate.CanonicalURL || item.CanonicalURLHash != canonicalURLHash
			item.CanonicalURL = candidate.CanonicalURL
			item.CanonicalURLHash = canonicalURLHash
		}

		if newItem {
			observation.IdentityStatus = domain.ObservationNew
		} else {
			observation.IdentityStatus = domain.ObservationMatched
		}
		observation.NewsID = item.ID

		// 首次主体创建必须先于 Observation，以满足 Observation.news_id 外键。
		if newItem {
			item.CreatedAt = observedAt
			item.Title = candidate.Title
			item.PublisherName = candidate.PublisherName
			item.PublisherDomain = candidate.PublisherDomain
			item.Author = candidate.Author
			item.PublishedAt = candidate.PublishedAt
			item.PublishedDate = candidate.PublishedDate
			item.Content = content
			item.ContentFingerprint = fingerprint
			item.UpdatedAt = observedAt
			if err := tx.CreateNewsItem(ctx, item); err != nil {
				return err
			}
		}

		if len(credentials) > 0 {
			toSave := credentialsNotYetStored(credentials, existingCredentials)
			for i := range toSave {
				toSave[i].NewsID = item.ID
			}
			if len(toSave) > 0 {
				if err := tx.SaveIdentityCredentials(ctx, toSave); err != nil {
					return err
				}
			}
		}

		persisted, err = tx.AppendObservation(ctx, observation)
		if err != nil {
			return err
		}
		// 幂等重放可能发生在新闻已经产生更新版本之后。
		// 这里必须按原 ObservationID 查询历史版本，不能只看当前最新版本，
		// 更不能根据 NewsID 或内容指纹推测当时对应的版本。
		if persisted.ID != observation.ID {
			persistedVersion, _, err = tx.NewsItemVersionByObservationID(ctx, persisted.ID)
			return err
		}
		current, exists, err := tx.LatestNewsItemVersion(ctx, item.ID)
		if err != nil {
			return err
		}

		versionCandidate, versionContent := candidate, content
		if exists && trace.PreserveExistingContent {
			versionCandidate, versionContent = preserveExistingNewsVersion(candidate, content, current)
		}
		fingerprint = domain.BuildVersionFingerprint(versionCandidate, versionContent)
		item.Title = versionCandidate.Title
		item.PublisherName = versionCandidate.PublisherName
		item.PublisherDomain = versionCandidate.PublisherDomain
		item.Author = versionCandidate.Author
		item.PublishedAt = versionCandidate.PublishedAt
		item.PublishedDate = versionCandidate.PublishedDate
		item.Content = versionContent
		item.ContentFingerprint = fingerprint
		item.UpdatedAt = observedAt

		contentChanged := !exists || current.Fingerprint != fingerprint
		if contentChanged {
			versionID := strings.TrimSpace(u.newID()) + "-version"
			if versionID == "-version" {
				return ErrInvalidRequest
			}
			versionNo := 1
			if exists {
				versionNo = current.VersionNo + 1
			}
			version := domain.NewsItemVersion{
				ID: versionID, NewsID: item.ID, VersionNo: versionNo,
				Fingerprint: fingerprint, Title: versionCandidate.Title,
				PublisherName: versionCandidate.PublisherName, PublisherDomain: versionCandidate.PublisherDomain,
				Author: versionCandidate.Author, PublishedAt: versionCandidate.PublishedAt,
				PublishedDate: versionCandidate.PublishedDate,
				Content:       versionContent, ObservedAt: observedAt, ObservationID: observation.ID,
			}
			if err := tx.AppendNewsItemVersion(ctx, version); err != nil {
				return err
			}
			persistedVersion = version
		}
		// 内容变化或身份信息补全都必须更新当前主体；仅身份补全不创建内容版本。
		if !newItem && (contentChanged || identityChanged) {
			if err := tx.UpdateNewsItem(ctx, item); err != nil {
				return err
			}
		}
		return nil
	})
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Observation{}, domain.NewsItemVersion{}, ctxErr
	}
	if err != nil {
		return domain.Observation{}, domain.NewsItemVersion{}, errors.Join(ErrIdentityTransaction, err)
	}
	return persisted, persistedVersion, nil
}

func preserveExistingNewsVersion(
	candidate domain.Candidate,
	content domain.ContentLayers,
	current domain.NewsItemVersion,
) (domain.Candidate, domain.ContentLayers) {
	// 搜索 Provider 只负责发现新闻；已存在的发布者元数据和正文优先保留。
	if current.Title != "" {
		candidate.Title = current.Title
	}
	if current.PublisherName != "" {
		candidate.PublisherName = current.PublisherName
	}
	if current.PublisherDomain != "" {
		candidate.PublisherDomain = current.PublisherDomain
	}
	if current.Author != "" {
		candidate.Author = current.Author
	}
	if current.PublishedAt != nil {
		publishedAt := current.PublishedAt.UTC()
		candidate.PublishedAt = &publishedAt
		candidate.PublishedDate = ""
	} else if candidate.PublishedAt == nil && candidate.PublishedDate == "" && current.PublishedDate != "" {
		candidate.PublishedDate = current.PublishedDate
	}
	if current.Content.SourceSummary != "" {
		content.SourceSummary = current.Content.SourceSummary
		content.SourceSummaryOrigin = current.Content.SourceSummaryOrigin
	}
	if current.Content.Body != nil {
		body := *current.Content.Body
		content.Body = &body
	}
	if current.Content.BodyDeclaredTypeRaw != "" {
		content.BodyDeclaredTypeRaw = current.Content.BodyDeclaredTypeRaw
	}
	if current.Content.ExternalBodyReference != "" {
		content.ExternalBodyReference = current.Content.ExternalBodyReference
	}
	if len(current.Content.Attachments) > 0 {
		content.Attachments = append([]domain.ContentAttachmentMetadata(nil), current.Content.Attachments...)
	}
	return candidate, domain.NormalizeContentLayers(content)
}

func credentialsNotYetStored(candidates, existing []domain.IdentityCredential) []domain.IdentityCredential {
	result := make([]domain.IdentityCredential, 0, len(candidates))
	for _, candidate := range candidates {
		found := false
		for _, stored := range existing {
			if stored.SourceID == candidate.SourceID && stored.Hash == candidate.Hash && stored.Value == candidate.Value {
				found = true
				break
			}
		}
		if !found {
			result = append(result, candidate)
		}
	}
	return result
}

func effectiveObservationRetention(observation domain.Observation) time.Duration {
	if observation.RetentionUntil.IsZero() || observation.ObservedAt.IsZero() || observation.RetentionUntil.Before(observation.ObservedAt) {
		return 0
	}
	return observation.RetentionUntil.Sub(observation.ObservedAt)
}

func SameObservationPayload(a, b domain.Observation) bool {
	aCandidate, bCandidate := a.Candidate, b.Candidate
	aCandidate.ObservedAt = time.Time{}
	bCandidate.ObservedAt = time.Time{}
	aCandidate.FetchedAt = nil
	bCandidate.FetchedAt = nil
	aCandidate.NormalizedAt = nil
	bCandidate.NormalizedAt = nil
	return a.IdempotencyKey == b.IdempotencyKey &&
		a.SourceID == b.SourceID &&
		a.ProviderCode == b.ProviderCode &&
		a.QueryDimension == b.QueryDimension &&
		a.EndpointID == b.EndpointID &&
		a.SourcePolicyHash == b.SourcePolicyHash &&
		a.EndpointPolicyHash == b.EndpointPolicyHash &&
		a.ProviderOutputPolicyRef == b.ProviderOutputPolicyRef &&
		a.ProviderOutputPolicyHash == b.ProviderOutputPolicyHash &&
		reflect.DeepEqual(aCandidate, bCandidate) &&
		effectiveObservationRetention(a) == effectiveObservationRetention(b)
}
