package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

const defaultSearchProviderTimeout = 20 * time.Second

// SearchCandidates 并行执行各 Provider 查询并保留 Provider 级结果；不持久化、不缓存。
type SearchCandidates struct {
	providers       ProviderSet
	now             func() time.Time
	providerTimeout time.Duration
}

func NewSearchCandidates(providers ProviderSet) *SearchCandidates {
	return &SearchCandidates{providers: providers, now: time.Now, providerTimeout: defaultSearchProviderTimeout}
}

type providerSearchResult struct {
	index           int
	candidates      []domain.Candidate
	err             error
	startedAt       time.Time
	finishedAt      time.Time
	requestCanceled bool
}

func (s *SearchCandidates) Execute(ctx context.Context, request domain.SearchRequest) domain.SearchResult {
	request.Query = strings.TrimSpace(request.Query)
	request.QueryDimension = strings.TrimSpace(request.QueryDimension)
	if request.Query == "" || request.Limit < 1 || request.Limit > 100 {
		return domain.SearchResult{Status: domain.SearchFailed, FailureCode: "invalid_request"}
	}
	if s == nil || s.providers == nil {
		return domain.SearchResult{Status: domain.SearchSkipped, FailureCode: "provider_set_not_configured"}
	}
	if ctx == nil {
		return domain.SearchResult{Status: domain.SearchFailed, FailureCode: "invalid_context"}
	}
	if err := ctx.Err(); err != nil {
		return canceledSearchResult(domain.SearchResult{}, err)
	}
	providers := s.providers.All()
	if err := ctx.Err(); err != nil {
		return canceledSearchResult(domain.SearchResult{}, err)
	}
	if len(providers) == 0 {
		return domain.SearchResult{Status: domain.SearchSkipped, FailureCode: "no_provider_configured"}
	}
	codes, valid := validateProviderSet(providers)
	if !valid {
		return domain.SearchResult{Status: domain.SearchFailed, FailureCode: "provider_registry_invalid"}
	}

	timeout := s.providerTimeout
	if timeout <= 0 {
		timeout = defaultSearchProviderTimeout
	}
	results := make(chan providerSearchResult, len(providers))
	for index, provider := range providers {
		go func(index int, provider Provider) {
			providerCtx, cancel := context.WithTimeout(ctx, timeout)
			started := s.now()
			candidates, err := provider.Search(providerCtx, request)
			finished := s.now()
			providerErr := providerCtx.Err()
			requestCanceled := ctx.Err() != nil
			cancel()
			if !requestCanceled && errors.Is(providerErr, context.DeadlineExceeded) {
				err = &ProviderError{Code: ProviderErrorTimeout, Retryable: true}
				candidates = nil
			} else if !requestCanceled && err == nil && providerErr != nil {
				err = providerErr
				candidates = nil
			}
			results <- providerSearchResult{index: index, candidates: candidates, err: err, startedAt: started, finishedAt: finished, requestCanceled: requestCanceled}
		}(index, provider)
	}

	completed := make([]*providerSearchResult, len(providers))
	received := 0
	for received < len(providers) {
		select {
		case value := <-results:
			copyValue := value
			completed[value.index] = &copyValue
			received++
		case <-ctx.Done():
			for {
				select {
				case value := <-results:
					copyValue := value
					completed[value.index] = &copyValue
					received++
				default:
					return buildProviderSearchResult(completed, codes, request, s.now, ctx.Err())
				}
			}
		}
	}
	// 即使最后一个 Provider 结果先于 ctx.Done 被 select 取出，也必须保留请求取消状态。
	return buildProviderSearchResult(completed, codes, request, s.now, ctx.Err())
}

func buildProviderSearchResult(completed []*providerSearchResult, codes []string, request domain.SearchRequest, now func() time.Time, requestErr error) domain.SearchResult {
	result := domain.SearchResult{Status: domain.SearchEmpty}
	for index, value := range completed {
		if value == nil || value.requestCanceled {
			continue
		}
		finished := value.finishedAt
		if finished.IsZero() {
			finished = now()
		}
		outcome := domain.ProviderOutcome{
			ProviderCode: codes[index], QueryDimension: request.QueryDimension, Status: domain.ProviderSuccess,
			CandidateCount: len(value.candidates), ObservedAt: finished, Duration: finished.Sub(value.startedAt),
		}
		candidates := value.candidates
		if value.err != nil {
			outcome.Status = domain.ProviderFailed
			outcome.CandidateCount = 0
			outcome.ErrorCode = ProviderErrorUnknown
			var providerErr *ProviderError
			if errors.As(value.err, &providerErr) {
				outcome.ErrorCode = normalizeProviderErrorCode(providerErr.Code)
				outcome.Retryable = providerErrorRetryable(outcome.ErrorCode, providerErr.Retryable)
				if providerErr.Skipped && outcome.ErrorCode == ProviderErrorNotConfigured {
					outcome.Status = domain.ProviderSkipped
				}
			} else if errors.Is(value.err, context.DeadlineExceeded) {
				outcome.ErrorCode = ProviderErrorTimeout
				outcome.Retryable = true
			}
			candidates = nil
		} else if len(candidates) == 0 {
			outcome.Status = domain.ProviderEmpty
		}
		result.Outcomes = append(result.Outcomes, outcome)
		for i := range candidates {
			candidates[i].ProviderCode = codes[index]
			candidates[i] = domain.NormalizeCandidate(candidates[i], finished, request.QueryDimension)
		}
		result.Candidates = append(result.Candidates, candidates...)
	}
	if requestErr != nil {
		return canceledSearchResult(result, requestErr)
	}
	summarizeSearchResult(&result)
	return result
}

// validateProviderSet 校验 Provider 身份，避免空身份、重复身份或 nil 实例造成归因歧义。
func validateProviderSet(providers []Provider) ([]string, bool) {
	codes := make([]string, len(providers))
	seen := make(map[string]struct{}, len(providers))
	for index, provider := range providers {
		if provider == nil {
			return nil, false
		}
		code := provider.Code()
		if code == "" || strings.TrimSpace(code) != code {
			return nil, false
		}
		if _, exists := seen[code]; exists {
			return nil, false
		}
		seen[code] = struct{}{}
		codes[index] = code
	}
	return codes, true
}

func canceledSearchResult(result domain.SearchResult, err error) domain.SearchResult {
	result.Status = domain.SearchFailed
	result.FailureCode = "context_canceled"
	if errors.Is(err, context.DeadlineExceeded) {
		result.FailureCode = "context_deadline_exceeded"
	}
	return result
}

func summarizeSearchResult(result *domain.SearchResult) {
	succeeded, failed, skipped := 0, 0, 0
	for _, outcome := range result.Outcomes {
		switch outcome.Status {
		case domain.ProviderSuccess, domain.ProviderEmpty:
			succeeded++
		case domain.ProviderFailed:
			failed++
		case domain.ProviderSkipped:
			skipped++
		}
	}
	switch {
	case succeeded == 0 && failed == 0:
		result.Status = domain.SearchSkipped
		result.FailureCode = "all_providers_skipped"
	case succeeded == 0:
		result.Status = domain.SearchFailed
		result.FailureCode = "all_provider_requests_failed"
	case failed > 0 || skipped > 0:
		result.Status = domain.SearchPartial
		result.FailureCode = "provider_partial_failure"
	case len(result.Candidates) == 0:
		result.Status = domain.SearchEmpty
		result.FailureCode = ""
	default:
		result.Status = domain.SearchSuccess
		result.FailureCode = ""
	}
}

func normalizeProviderErrorCode(code string) string {
	switch strings.TrimSpace(code) {
	case ProviderErrorUnauthorized, ProviderErrorRateLimited, ProviderErrorTimeout,
		ProviderErrorTransportFailed, ProviderErrorRequestInvalid, ProviderErrorResponseInvalid,
		ProviderErrorBusinessRejected, ProviderErrorUpstreamUnavailable, ProviderErrorNotConfigured:
		return strings.TrimSpace(code)
	default:
		return ProviderErrorUnknown
	}
}

func providerErrorRetryable(code string, retryable bool) bool {
	switch code {
	case ProviderErrorRateLimited, ProviderErrorTimeout, ProviderErrorUpstreamUnavailable:
		return true
	case ProviderErrorTransportFailed:
		return retryable
	default:
		return false
	}
}
