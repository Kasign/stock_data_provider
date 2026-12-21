package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"

	newsprovider "example.com/stock-analysis-flow/internal/news/adapters/provider"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
)

type SearchCandidateIngestResult struct {
	// Ingest 保存本轮实际返回的 Observation/Version 绑定。
	// Version 为空表示这次 Observation 没有创建新内容版本；不能按 NewsID 或指纹猜测旧版本。
	Ingest         []newsapp.IngestCollectedSourceResult
	Status         string
	NewsIDs        []string
	Ingested       int
	Failed         int
	FailureCode    string
	FailureReasons map[string]int
	ProviderRuns   []SearchProviderIngestResult
}

type SearchProviderIngestResult struct {
	ProviderCode   string
	Status         string
	Ingested       int
	Failed         int
	FailureCode    string
	FailureReasons map[string]int
}

type SearchCandidateIngestor struct {
	useCase  *newsapp.IngestSearchProviderCandidate
	policies map[string]newsconfig.ProviderOutputPolicyRegistration
}

func newSearchCandidateIngestor(
	cfg newsconfig.Config,
	providerCodes []string,
	repository *Repository,
	newID func() string,
) (*SearchCandidateIngestor, error) {
	if len(providerCodes) == 0 {
		return nil, nil
	}
	if repository == nil || repository.ports == nil || newID == nil {
		return nil, errors.New("News Search candidate ingestion dependencies are unavailable")
	}
	policies := cfg.ProviderOutputPolicies()
	policyByCode := make(map[string]newsconfig.ProviderOutputPolicyRegistration, len(policies))
	for _, policy := range policies {
		policyByCode[policy.ProviderCode] = policy
	}
	bindings := providerPolicyBindings(policies)
	if len(bindings) == 0 {
		return &SearchCandidateIngestor{policies: policyByCode}, nil
	}
	policyCatalog, err := newsprovider.NewStaticOutputPolicyCatalog(bindings)
	if err != nil {
		return nil, err
	}
	useCase, err := newsapp.NewIngestSearchProviderCandidate(repository.ports, newID, policyCatalog)
	if err != nil {
		return nil, err
	}
	return &SearchCandidateIngestor{useCase: useCase, policies: policyByCode}, nil
}

func (i *SearchCandidateIngestor) Ingest(
	ctx context.Context,
	runKey string,
	targetSymbol, targetName string,
	candidates []newsdomain.Candidate,
) SearchCandidateIngestResult {
	result := SearchCandidateIngestResult{Status: "success", NewsIDs: []string{}}
	if i == nil || ctx == nil || strings.TrimSpace(runKey) == "" {
		return SearchCandidateIngestResult{Status: "skipped", FailureCode: "search_ingest_not_configured"}
	}
	providerResults := make(map[string]*SearchProviderIngestResult)
	if i.useCase == nil {
		for _, candidate := range candidates {
			code := strings.TrimSpace(candidate.ProviderCode)
			providerResult := providerResults[code]
			if providerResult == nil {
				providerResult = &SearchProviderIngestResult{ProviderCode: code}
				providerResults[code] = providerResult
			}
			if err := ctx.Err(); err != nil {
				recordSearchCandidateIngestFailure(&result, providerResult, "context_cancelled")
				break
			}
			policy, exists := i.policies[code]
			failureCode := "provider_output_policy_unavailable"
			switch {
			case !exists:
				failureCode = "provider_output_policy_missing"
			case policy.Policy.MaxPersistenceRetention <= 0:
				failureCode = "provider_persistence_not_allowed"
			}
			recordSearchCandidateIngestFailure(&result, providerResult, failureCode)
		}
		return finalizeSearchCandidateIngestResult(result, providerResults)
	}
	seenNews := make(map[string]struct{})
	for _, original := range candidates {
		candidate := associateSearchCandidate(original, targetSymbol, targetName)
		code := strings.TrimSpace(candidate.ProviderCode)
		providerResult := providerResults[code]
		if providerResult == nil {
			providerResult = &SearchProviderIngestResult{ProviderCode: code}
			providerResults[code] = providerResult
		}
		if err := ctx.Err(); err != nil {
			recordSearchCandidateIngestFailure(&result, providerResult, "context_cancelled")
			break
		}
		policy, policyExists := i.policies[code]
		failureCode := ""
		switch {
		case !policyExists:
			failureCode = "provider_output_policy_missing"
		case policy.Policy.MaxPersistenceRetention <= 0:
			failureCode = "provider_persistence_not_allowed"
		case strings.TrimSpace(candidate.CanonicalURL) == "" && strings.TrimSpace(candidate.RawURL) == "":
			failureCode = "news.search_url.missing"
		}
		if failureCode != "" {
			recordSearchCandidateIngestFailure(&result, providerResult, failureCode)
			continue
		}
		if candidate.SourceItemID == "" {
			candidate.SourceItemID = candidate.ProviderItemID
		}
		identity := strings.TrimSpace(candidate.CanonicalURL)
		if identity == "" {
			identity = strings.TrimSpace(candidate.RawURL)
		}
		if identity == "" {
			identity = strings.TrimSpace(candidate.ProviderItemID)
		}
		if identity == "" {
			identity = strings.TrimSpace(candidate.Title)
		}
		digest := sha256.Sum256([]byte(runKey + "\x00" + code + "\x00" + identity))
		idempotencyKey := "search-" + hex.EncodeToString(digest[:])
		observation, version, err := i.useCase.ExecuteWithVersion(ctx, newsapp.IngestSearchProviderCandidateRequest{
			IdempotencyKey: idempotencyKey,
			Candidate:      candidate,
			Purpose:        newsdomain.PurposeInternalPersonalResearch,
			ContentKind:    newsdomain.ContentAbstract,
			StorageMode:    newsdomain.StoragePersistentExcerpt,
			Retention:      policy.Policy.MaxPersistenceRetention,
		})
		if err != nil || observation.NewsID == "" {
			failureCode := searchCandidateIngestFailureCode(observation, err)
			recordSearchCandidateIngestFailure(&result, providerResult, failureCode)
			continue
		}
		providerResult.Ingested++
		result.Ingested++
		result.Ingest = append(result.Ingest, newsapp.IngestCollectedSourceResult{Observation: observation, Version: version})
		if _, exists := seenNews[observation.NewsID]; !exists {
			seenNews[observation.NewsID] = struct{}{}
			result.NewsIDs = append(result.NewsIDs, observation.NewsID)
		}
	}
	return finalizeSearchCandidateIngestResult(result, providerResults)
}

func finalizeSearchCandidateIngestResult(result SearchCandidateIngestResult, providerResults map[string]*SearchProviderIngestResult) SearchCandidateIngestResult {
	for _, value := range providerResults {
		switch {
		case value.Failed > 0 && value.Ingested > 0:
			value.Status = "partial"
		case value.Failed > 0:
			value.Status = "failed"
		default:
			value.Status = "success"
		}
		result.ProviderRuns = append(result.ProviderRuns, *value)
	}
	sort.Slice(result.ProviderRuns, func(a, b int) bool {
		return result.ProviderRuns[a].ProviderCode < result.ProviderRuns[b].ProviderCode
	})
	if result.Failed > 0 && result.Ingested > 0 {
		result.Status = "partial"
	} else if result.Failed > 0 {
		result.Status = "failed"
	} else if result.Ingested == 0 && result.Failed == 0 {
		result.Status = "empty"
	}
	return result
}

func recordSearchCandidateIngestFailure(
	result *SearchCandidateIngestResult,
	provider *SearchProviderIngestResult,
	failureCode string,
) {
	if result == nil || provider == nil {
		return
	}
	provider.Failed++
	result.Failed++
	if provider.FailureReasons == nil {
		provider.FailureReasons = make(map[string]int)
	}
	if result.FailureReasons == nil {
		result.FailureReasons = make(map[string]int)
	}
	provider.FailureReasons[failureCode]++
	result.FailureReasons[failureCode]++
	// 首个原因用于快速定位，计数 Map 保留所有失败类型及数量。
	if provider.FailureCode == "" {
		provider.FailureCode = failureCode
	}
	if result.FailureCode == "" {
		result.FailureCode = failureCode
	}
}

func searchCandidateIngestFailureCode(observation newsdomain.Observation, err error) string {
	if err == nil && observation.NewsID == "" && observation.ReasonCode != "" {
		return observation.ReasonCode
	}
	if err == nil {
		return "news_identity_resolution_failed"
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "context_cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline_exceeded"
	case errors.Is(err, newsapp.ErrProviderOutputPolicyUnavailable):
		return "provider_output_policy_unavailable"
	case errors.Is(err, newsapp.ErrProviderOutputPolicyDenied):
		return "provider_output_policy_denied"
	case errors.Is(err, newsapp.ErrObservationIdempotencyConflict):
		return "observation_idempotency_conflict"
	case errors.Is(err, newsapp.ErrCanonicalURLHashCollision):
		return "news_identity_url_hash_collision"
	case errors.Is(err, newsapp.ErrNewsIdentityConflict):
		return "news_identity_conflict"
	case errors.Is(err, newsapp.ErrProviderOutputPolicyRequired):
		return "provider_output_policy_required"
	case strings.HasPrefix(err.Error(), "news.search_url."):
		return err.Error()
	case errors.Is(err, newsapp.ErrIdentityTransaction):
		return "news_identity_transaction_failed"
	default:
		return "candidate_ingest_failed"
	}
}

func associateSearchCandidate(candidate newsdomain.Candidate, targetSymbol, targetName string) newsdomain.Candidate {
	text := candidate.Title + " " + candidate.ProviderSummary
	symbol := strings.TrimSpace(targetSymbol)
	matched := symbol != "" && containsSearchSecurityReference(symbol, text)
	if !matched {
		matched = containsSearchCompanyNameReference(targetName, text)
	}
	if !matched || symbol == "" {
		return candidate
	}
	for _, ref := range candidate.SubjectRefs {
		if ref == symbol {
			return candidate
		}
	}
	candidate.SubjectRefs = append(candidate.SubjectRefs, symbol)
	return candidate
}

func containsSearchCompanyNameReference(companyName, text string) bool {
	companyName = strings.ToLower(strings.Join(strings.Fields(companyName), " "))
	if len([]rune(companyName)) < 3 || companyName == "" {
		return false
	}
	text = strings.ToLower(strings.Join(strings.Fields(text), " "))
	return strings.Contains(text, companyName)
}

func containsSearchSecurityReference(symbol, text string) bool {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	text = strings.ToUpper(text)
	if symbol == "" || text == "" {
		return false
	}
	if strings.Contains(text, symbol) {
		return true
	}
	code := strings.SplitN(symbol, ".", 2)[0]
	if len(code) != 6 {
		return false
	}
	for index := 0; index+len(code) <= len(text); index++ {
		if text[index:index+len(code)] != code {
			continue
		}
		leftOK := index == 0 || !isASCIIDigit(text[index-1])
		right := index + len(code)
		rightOK := right == len(text) || !isASCIIDigit(text[right])
		if leftOK && rightOK {
			return true
		}
	}
	return false
}

func isASCIIDigit(value byte) bool {
	return value >= '0' && value <= '9'
}
