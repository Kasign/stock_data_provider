package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
)

// NewsRunInputSource 是 Researchflow 调用 News 的最小公开能力。
// News 负责候选获取和正式入库，Researchflow 只编排，不接触 News Repository。
type NewsRunInputSource interface {
	SearchForResearch(context.Context, string, string, int) newscontract.SearchCandidateResult
	ListFeedCandidates(context.Context, time.Time, time.Time, time.Time) ([]newscontract.FeedCandidate, []string, error)
	IngestResearchSearchCandidates(context.Context, string, []newscontract.SearchCandidate) newscontract.SearchCandidateIngestResult
}

// NewsCandidateAdmission 是 Research 的候选准入 Application Port。
type NewsCandidateAdmission interface {
	EvaluateNewsCandidate(context.Context, researchapp.NewsCandidateAdmissionRequest) (researchapp.NewsCandidateAdmissionResult, error)
}

type NewsRunInputPreparer struct {
	news     NewsRunInputSource
	research NewsCandidateAdmission
}

const (
	reportResearchTemplateRef  = "report.research"
	maximumPreparedFeedNewsIDs = 100
)

// NewNewsRunInputPreparer 组装 Run 创建前的新闻输入准备流程。
func NewNewsRunInputPreparer(news NewsRunInputSource, research NewsCandidateAdmission) (*NewsRunInputPreparer, error) {
	if news == nil || research == nil {
		return nil, errors.New("Researchflow News input preparer requires News and Research capabilities")
	}
	return &NewsRunInputPreparer{news: news, research: research}, nil
}

type reportResearchInputEnvelope struct {
	Stages map[string]json.RawMessage `json:"stages"`
}

type reportResearchQuantTarget struct {
	Symbol    string `json:"symbol"`
	TradeDate string `json:"trade_date"`
}

// PrepareCreateRunParameters 使用 CreateRun 冻结的 SystemAsOf 准备新闻输入。
// CreateRun 重放会直接返回原 Run，因此不会重复搜索或入库。
func (p *NewsRunInputPreparer) PrepareCreateRunParameters(
	ctx context.Context, systemAsOf time.Time, idempotencyKey, templateRef, templateVersion string, parameters json.RawMessage,
) (json.RawMessage, error) {
	if p == nil || ctx == nil || templateRef != reportResearchTemplateRef {
		return append(json.RawMessage(nil), parameters...), nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var envelope reportResearchInputEnvelope
	if err := json.Unmarshal(parameters, &envelope); err != nil || envelope.Stages == nil {
		return append(json.RawMessage(nil), parameters...), nil
	}

	target, diagnostics := resolveReportResearchTarget(envelope.Stages)
	prepared := newscontract.PreparedEvidenceParameters{
		Status: "empty", NewsIDs: []string{}, SearchStatus: "skipped",
		SearchOutcomes: []newscontract.PreparedProviderOutcome{}, SearchIngestFailureReasons: map[string]int{},
		Diagnostics: append([]string{}, diagnostics...),
	}
	if target.Symbol == "" || !validResearchSecuritySymbol(target.Symbol) || target.TradeDate == "" ||
		containsResearchflowDiagnostic(diagnostics, "news_quant_target_symbol_mismatch") {
		prepared.Status = "skipped"
		prepared.Diagnostics = append(prepared.Diagnostics, "news_target_security_or_trade_date_unavailable")
		return injectResearchNewsInputs(envelope, prepared)
	}

	from, tradeDateEnd, err := researchNewsWindow(target.TradeDate)
	if err != nil {
		prepared.Status = "skipped"
		prepared.Diagnostics = append(prepared.Diagnostics, "news_trade_date_invalid")
		return injectResearchNewsInputs(envelope, prepared)
	}
	if systemAsOf.IsZero() {
		return nil, errors.New("CreateRun SystemAsOf is required for news input preparation")
	}
	// 新闻必须同时满足交易日窗口和 Run 的研究时点，统一取两者较早值。
	// 这里直接使用 CreateRun 传入的时间，不在 News 或 Researchflow 重新计算 SystemAsOf。
	cutoff := tradeDateEnd
	if systemAsOf.Before(cutoff) {
		cutoff = systemAsOf.UTC()
	}

	feedCandidates, feedDiagnostics, feedErr := p.news.ListFeedCandidates(ctx, from, cutoff, systemAsOf)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepared.Diagnostics = append(prepared.Diagnostics, feedDiagnostics...)
	if feedErr != nil {
		prepared.Diagnostics = append(prepared.Diagnostics, "news_feed_lookup_failed")
	} else {
		feedIDs := make([]string, 0, len(feedCandidates))
		feedRejectedReasons := make(map[string]int)
		for _, candidate := range feedCandidates {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			admission, admissionErr := p.research.EvaluateNewsCandidate(ctx, researchapp.NewsCandidateAdmissionRequest{
				Source: researchapp.NewsCandidateSourceFeed, TargetSymbol: target.Symbol,
				PublishedAt: candidate.PublishedAt, PublishedAtFrom: from, PublishedAtTo: cutoff,
				SubjectRefs: candidate.SubjectRefs, Title: candidate.Title, Summary: candidate.Summary,
			})
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if admissionErr != nil || !admission.Accepted {
				reason := admission.ReasonCode
				if admissionErr != nil {
					reason = "admission_failed"
				}
				if reason == "" {
					reason = "relation_unconfirmed"
				}
				feedRejectedReasons[reason]++
				continue
			}
			if candidate.NewsID != "" {
				feedIDs = append(feedIDs, candidate.NewsID)
			}
		}
		if len(feedRejectedReasons) > 0 {
			prepared.Diagnostics = append(prepared.Diagnostics, "news_feed_candidates_rejected")
			prepared.Diagnostics = appendCandidateRejectionCounts(prepared.Diagnostics, "news_feed_candidate_rejected", feedRejectedReasons)
		}
		if len(feedIDs) > maximumPreparedFeedNewsIDs {
			feedIDs = feedIDs[:maximumPreparedFeedNewsIDs]
			prepared.Diagnostics = append(prepared.Diagnostics, "news_feed_evidence_limit_exceeded")
		}
		prepared.FeedNewsCount = len(feedIDs)
		prepared.NewsIDs = append(prepared.NewsIDs, feedIDs...)
	}

	searchQuery := buildResearchNewsQuery(target.Symbol, from, cutoff)
	searchResult := p.news.SearchForResearch(ctx, searchQuery, "report_research", 20)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepared.SearchStatus = searchResult.Status
	prepared.SearchFailureCode = searchResult.FailureCode
	if searchResult.Status == "skipped" {
		prepared.SearchFailureCode = ""
		prepared.Diagnostics = append(prepared.Diagnostics, "news_online_search_skipped")
	} else if searchResult.Status == "failed" || searchResult.Status == "partial" {
		prepared.Diagnostics = append(prepared.Diagnostics, "news_online_search_degraded")
	}
	prepared.SearchCandidateCount = len(searchResult.Candidates)
	prepared.SearchOutcomes = buildResearchPreparedSearchOutcomes(searchResult.Outcomes, nil)

	acceptedCandidates := make([]newscontract.SearchCandidate, 0, len(searchResult.Candidates))
	searchRejectedReasons := make(map[string]int)
	for _, candidate := range searchResult.Candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		admission, admissionErr := p.research.EvaluateNewsCandidate(ctx, researchapp.NewsCandidateAdmissionRequest{
			Source: researchapp.NewsCandidateSourceSearch, TargetSymbol: target.Symbol,
			SearchQuery:          searchQuery,
			SearchQueryDimension: "report_research", SearchQuerySymbol: target.Symbol, SearchQueryScoped: true,
			PublishedAt: candidate.PublishedAt, PublishedAtFrom: from, PublishedAtTo: cutoff,
			SubjectRefs: candidate.SubjectRefs, Title: candidate.Title, Summary: candidate.ProviderSummary,
		})
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if admissionErr != nil || !admission.Accepted {
			reason := admission.ReasonCode
			if admissionErr != nil {
				reason = "admission_failed"
			}
			if reason == "" {
				reason = "relation_unconfirmed"
			}
			searchRejectedReasons[reason]++
			if reason == "published_at_missing" {
				prepared.Diagnostics = appendResearchflowDiagnostic(prepared.Diagnostics, "news_search_publication_time_unknown")
			}
			continue
		}
		acceptedCandidates = append(acceptedCandidates, candidate)
	}
	if len(searchRejectedReasons) > 0 {
		prepared.Diagnostics = append(prepared.Diagnostics, "news_search_candidates_rejected")
		prepared.Diagnostics = appendCandidateRejectionCounts(prepared.Diagnostics, "news_search_candidate_rejected", searchRejectedReasons)
	}

	searchNewsIDs := []string{}
	if len(acceptedCandidates) > 0 {
		ingest := p.news.IngestResearchSearchCandidates(
			ctx, researchSearchIngestRunKey(idempotencyKey, templateRef, templateVersion, parameters), acceptedCandidates,
		)
		searchNewsIDs = append(searchNewsIDs, ingest.NewsIDs...)
		prepared.SearchIngestedCount = ingest.Ingested
		prepared.SearchIngestFailedCount = ingest.Failed
		prepared.SearchIngestFailureReasons = cloneResearchflowFailureReasons(ingest.FailureReasons)
		if ingest.Failed > 0 {
			prepared.Diagnostics = append(prepared.Diagnostics, "news_search_ingest_degraded")
		} else if ingest.Status == "skipped" {
			prepared.Diagnostics = append(prepared.Diagnostics, "news_search_ingest_skipped")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		prepared.SearchOutcomes = buildResearchPreparedSearchOutcomes(searchResult.Outcomes, ingest.ProviderRuns)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepared.NewsIDs = uniqueResearchNewsIDs(append(prepared.NewsIDs, searchNewsIDs...))
	if len(prepared.NewsIDs) == 0 && hasResearchNewsPreparationDegrade(prepared.Diagnostics) {
		prepared.Status = "partial"
	} else if len(prepared.NewsIDs) == 0 {
		prepared.Status = "empty"
	} else if hasResearchNewsPreparationDegrade(prepared.Diagnostics) {
		prepared.Status = "partial"
	} else {
		prepared.Status = "success"
	}
	return injectResearchNewsInputs(envelope, prepared)
}

func buildResearchPreparedSearchOutcomes(
	search []newscontract.SearchProviderOutcome,
	ingest []newscontract.SearchProviderIngestOutcome,
) []newscontract.PreparedProviderOutcome {
	ingestByProvider := make(map[string]newscontract.SearchProviderIngestOutcome, len(ingest))
	for _, value := range ingest {
		ingestByProvider[value.ProviderCode] = value
	}
	result := make([]newscontract.PreparedProviderOutcome, 0, len(search))
	for _, value := range search {
		outcome := newscontract.PreparedProviderOutcome{
			ProviderCode: value.ProviderCode, Status: value.Status, CandidateCount: value.CandidateCount,
			ErrorCode: value.ErrorCode, Retryable: value.Retryable, DurationNS: value.DurationNS,
			ObservedAt: value.ObservedAt.UTC(), IngestStatus: "not_run",
		}
		if item, ok := ingestByProvider[value.ProviderCode]; ok {
			outcome.IngestStatus = item.Status
			outcome.IngestedCount = item.Ingested
			outcome.IngestFailedCount = item.Failed
			outcome.IngestFailureCode = item.FailureCode
			outcome.IngestFailureReasons = cloneResearchflowFailureReasons(item.FailureReasons)
		}
		result = append(result, outcome)
	}
	return result
}

func buildResearchNewsQuery(symbol string, from, to time.Time) string {
	return strings.Join([]string{
		strings.TrimSpace(symbol), "A股新闻",
		from.In(researchShanghaiLocation()).Format("2006-01-02"),
		"至", to.In(researchShanghaiLocation()).Format("2006-01-02"),
	}, " ")
}

func resolveReportResearchTarget(stages map[string]json.RawMessage) (reportResearchQuantTarget, []string) {
	var target reportResearchQuantTarget
	diagnostics := []string{}
	for _, code := range []string{"quant.sma20", "quant.factor", "quant.trend", "quant.risk"} {
		raw := stages[code]
		if len(raw) == 0 {
			continue
		}
		var value reportResearchQuantTarget
		if err := json.Unmarshal(raw, &value); err != nil {
			diagnostics = append(diagnostics, "news_quant_target_parameters_invalid")
			continue
		}
		if target.Symbol == "" {
			target.Symbol = strings.TrimSpace(value.Symbol)
		} else if value.Symbol != "" && target.Symbol != strings.TrimSpace(value.Symbol) {
			diagnostics = append(diagnostics, "news_quant_target_symbol_mismatch")
		}
		if code == "quant.risk" {
			target.TradeDate = strings.TrimSpace(value.TradeDate)
		}
	}
	return target, diagnostics
}

func validResearchSecuritySymbol(value string) bool {
	if len(value) != 9 || value[6] != '.' {
		return false
	}
	for _, char := range value[:6] {
		if char < '0' || char > '9' {
			return false
		}
	}
	return value[7:] == "SH" || value[7:] == "SZ" || value[7:] == "BJ"
}

func researchNewsWindow(tradeDate string) (time.Time, time.Time, error) {
	location := researchShanghaiLocation()
	day, err := time.ParseInLocation("2006-01-02", tradeDate, location)
	if err != nil || day.Format("2006-01-02") != tradeDate {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid TradeDate %q", tradeDate)
	}
	from := day.AddDate(0, 0, -3)
	to := day.Add(24*time.Hour - time.Second)
	return from.UTC(), to.UTC(), nil
}

func researchShanghaiLocation() *time.Location {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return location
}

func injectResearchNewsInputs(envelope reportResearchInputEnvelope, prepared newscontract.PreparedEvidenceParameters) (json.RawMessage, error) {
	raw, err := json.Marshal(prepared)
	if err != nil {
		return nil, err
	}
	envelope.Stages[newscontract.PrepareEvidenceStageCode] = raw
	return json.Marshal(envelope)
}

func uniqueResearchNewsIDs(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func cloneResearchflowFailureReasons(values map[string]int) map[string]int {
	result := make(map[string]int, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func researchSearchIngestRunKey(idempotencyKey, templateRef, templateVersion string, parameters json.RawMessage) string {
	identity := strings.TrimSpace(idempotencyKey)
	if identity == "" {
		fallback := sha256.Sum256(append([]byte(templateRef+"\x00"+templateVersion+"\x00"), parameters...))
		identity = hex.EncodeToString(fallback[:])
	}
	digest := sha256.Sum256([]byte("news-search-ingest\x00" + identity + "\x00" + templateRef + "\x00" + templateVersion))
	return "prepare-" + hex.EncodeToString(digest[:])
}

func appendCandidateRejectionCounts(values []string, prefix string, counts map[string]int) []string {
	reasons := make([]string, 0, len(counts))
	for reason := range counts {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	for _, reason := range reasons {
		values = append(values, fmt.Sprintf("%s:%s:%d", prefix, reason, counts[reason]))
	}
	return values
}

func hasResearchNewsPreparationDegrade(values []string) bool {
	for _, value := range values {
		switch {
		case value == "news_online_search_skipped",
			value == "news_feed_candidates_rejected",
			value == "news_search_candidates_rejected",
			strings.HasPrefix(value, "news_feed_candidate_rejected:"),
			strings.HasPrefix(value, "news_search_candidate_rejected:"):
			continue
		default:
			return true
		}
	}
	return false
}

func appendResearchflowDiagnostic(values []string, code string) []string {
	if containsResearchflowDiagnostic(values, code) {
		return values
	}
	return append(values, code)
}

func containsResearchflowDiagnostic(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
