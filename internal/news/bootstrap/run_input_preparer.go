package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

const reportResearchTemplateRef = "report.research"

const maximumPreparedFeedNewsIDs = 100

var errResearchFeedEvidenceLimitExceeded = errors.New("news.feed.evidence_limit_exceeded")

type reportResearchInputEnvelope struct {
	Stages map[string]json.RawMessage `json:"stages"`
}

type reportResearchQuantTarget struct {
	Symbol    string `json:"symbol"`
	TradeDate string `json:"trade_date"`
}

func (c *ResearchflowCapabilities) PrepareCreateRunParameters(
	ctx context.Context,
	templateRef string,
	templateVersion string,
	parameters json.RawMessage,
) (json.RawMessage, error) {
	return c.PrepareCreateRunParametersWithIdempotency(ctx, "", templateRef, templateVersion, parameters)
}

// PrepareCreateRunParametersWithIdempotency 复用 CreateRun 请求幂等键，避免重试时重复写入 Observation。
func (c *ResearchflowCapabilities) PrepareCreateRunParametersWithIdempotency(
	ctx context.Context,
	idempotencyKey string,
	templateRef string,
	templateVersion string,
	parameters json.RawMessage,
) (json.RawMessage, error) {
	if c == nil || ctx == nil || templateRef != reportResearchTemplateRef {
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
	prepared := newsstage.PreparedEvidenceParameters{
		Status: "empty", NewsIDs: []string{}, SearchStatus: "skipped",
		SearchFailureCode: "", SearchOutcomes: []newsstage.PreparedProviderOutcome{}, SearchIngestFailureReasons: map[string]int{},
		Diagnostics: append([]string{}, diagnostics...),
	}
	if target.Symbol == "" || !validResearchSecuritySymbol(target.Symbol) || target.TradeDate == "" || containsDiagnostic(diagnostics, "news_quant_target_symbol_mismatch") {
		prepared.Status = "skipped"
		prepared.Diagnostics = append(prepared.Diagnostics, "news_target_security_or_trade_date_unavailable")
		return injectPreparedEvidence(envelope, prepared)
	}
	from, to, err := researchNewsWindow(target.TradeDate)
	if err != nil {
		prepared.Status = "skipped"
		prepared.Diagnostics = append(prepared.Diagnostics, "news_trade_date_invalid")
		return injectPreparedEvidence(envelope, prepared)
	}

	cutoff, cutoffErr := platformtime.EndOfDayUTC(target.TradeDate, "Asia/Shanghai")
	if cutoffErr != nil {
		prepared.Status = "skipped"
		prepared.Diagnostics = append(prepared.Diagnostics, "news_trade_date_invalid")
		return injectPreparedEvidence(envelope, prepared)
	}
	// 历史 PIT 研究不能使用当前证券名称或在线搜索结果，避免引入截止时点之后的信息。
	targetName := ""
	feedIDs, feedErr := c.findPreparedFeedNews(ctx, target.Symbol, targetName, from, to, cutoff)
	if errors.Is(feedErr, errResearchFeedEvidenceLimitExceeded) {
		prepared.Diagnostics = append(prepared.Diagnostics, "news_feed_evidence_limit_exceeded")
	} else if feedErr != nil {
		prepared.Diagnostics = append(prepared.Diagnostics, "news_feed_lookup_failed")
	}
	prepared.FeedNewsCount = len(feedIDs)

	// 历史 PIT Run 不执行在线搜索。当前搜索结果的 observed_at 必然晚于历史截止时间，
	// 即使文章声称较早发布，也不能作为当时系统已知的证据。
	prepared.SearchStatus = string(newsdomain.SearchSkipped)
	prepared.SearchFailureCode = ""
	prepared.Diagnostics = append(prepared.Diagnostics, "news_online_search_skipped", "news_online_search_disabled_for_historical_pit")

	ids := make([]string, 0, len(feedIDs))
	seen := make(map[string]struct{}, len(feedIDs))
	for _, id := range feedIDs {
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	prepared.NewsIDs = ids
	degraded := hasNewsPreparationDegradeDiagnostics(prepared.Diagnostics)
	switch {
	case len(ids) == 0 && degraded:
		prepared.Status = "partial"
	case len(ids) == 0:
		prepared.Status = "empty"
	case degraded:
		prepared.Status = "partial"
	default:
		prepared.Status = "success"
	}
	return injectPreparedEvidence(envelope, prepared)
}

func buildResearchNewsQuery(symbol, companyName string, from, to time.Time) string {
	parts := []string{strings.TrimSpace(symbol)}
	if companyName = strings.TrimSpace(companyName); companyName != "" && companyName != strings.TrimSpace(symbol) {
		parts = append(parts, companyName)
	}
	parts = append(parts, "A股新闻", from.In(shanghaiLocation()).Format("2006-01-02"), "至", to.In(shanghaiLocation()).Format("2006-01-02"))
	return strings.Join(parts, " ")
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
	location := shanghaiLocation()
	day, err := time.ParseInLocation("2006-01-02", tradeDate, location)
	if err != nil || day.Format("2006-01-02") != tradeDate {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid TradeDate %q", tradeDate)
	}
	from := day.AddDate(0, 0, -3)
	to, err := platformtime.EndOfDayUTC(tradeDate, "Asia/Shanghai")
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return from.UTC(), to, nil
}

func shanghaiLocation() *time.Location {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return location
}

// filterCandidatesRelatedToTarget prevents broad provider results from becoming
// Run evidence unless the candidate explicitly identifies the target security.
// Industry/background material without a verified target relation is not
// discarded from News globally; it simply is not attached to this Run.
func filterCandidatesRelatedToTarget(
	candidates []newsdomain.Candidate,
	targetSymbol, targetName string,
	diagnostics *[]string,
) []newsdomain.Candidate {
	result := make([]newsdomain.Candidate, 0, len(candidates))
	filtered := 0
	for _, candidate := range candidates {
		candidate = associateSearchCandidate(candidate, targetSymbol, targetName)
		related := false
		for _, subjectRef := range candidate.SubjectRefs {
			if subjectRef == targetSymbol {
				related = true
				break
			}
		}
		if !related {
			filtered++
			continue
		}
		result = append(result, candidate)
	}
	if filtered > 0 && diagnostics != nil {
		*diagnostics = append(*diagnostics, "news_search_unrelated_candidates_filtered")
	}
	return result
}

func hasNewsPreparationDegradeDiagnostics(values []string) bool {
	for _, value := range values {
		switch value {
		case "news_search_unrelated_candidates_filtered",
			"news_online_search_skipped",
			"news_online_search_disabled_for_historical_pit":
			// Relevance filtering and policy-required historical Search skipping
			// are expected outcomes, not evidence-quality degradation.
			continue
		default:
			return true
		}
	}
	return false
}

func filterCandidatesToTradeDate(
	candidates []newsdomain.Candidate,
	from, to time.Time,
	diagnostics *[]string,
) []newsdomain.Candidate {
	result := make([]newsdomain.Candidate, 0, len(candidates))
	unknownPublishedAt := false
	for _, candidate := range candidates {
		if candidate.PublishedAt == nil {
			unknownPublishedAt = true
			result = append(result, candidate)
			continue
		}
		publishedAt := candidate.PublishedAt.UTC()
		if publishedAt.Before(from) || publishedAt.After(to) {
			continue
		}
		result = append(result, candidate)
	}
	if unknownPublishedAt {
		*diagnostics = append(*diagnostics, "news_search_publication_time_unknown")
	}
	return result
}

func (c *ResearchflowCapabilities) findPreparedFeedNews(
	ctx context.Context,
	targetSymbol, targetName string,
	from, to, systemAsOf time.Time,
) ([]string, error) {
	if c == nil || c.repository == nil || c.repository.ports == nil || len(c.feedSources) == 0 {
		return []string{}, nil
	}
	sourceRefs := make([]string, 0, len(c.feedSources))
	seenSources := make(map[string]struct{}, len(c.feedSources))
	for _, source := range c.feedSources {
		if _, exists := seenSources[source.SourceID]; exists {
			continue
		}
		seenSources[source.SourceID] = struct{}{}
		sourceRefs = append(sourceRefs, source.SourceID)
	}
	if len(sourceRefs) > 50 {
		sourceRefs = sourceRefs[:50]
	}
	records, err := c.repository.ports.ListEvidenceVersionsAt(ctx, newsapp.ListEvidenceRequest{
		CallerRef:             "service:researchflow",
		PurposeCode:           newsapp.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: newsapp.EvidenceContentMetadata,
		SystemAsOf:            systemAsOf.UTC(),
		Filters: &newsapp.EvidenceQueryFilters{
			SourceRefs: sourceRefs, AvailableAtFrom: &from, AvailableAtTo: &to,
		},
		PageSize: 100,
	})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(records))
	for _, record := range records {
		if record.Version.NewsID == "" || record.AvailableAt == nil {
			continue
		}
		if containsSearchSecurityReference(targetSymbol, record.Version.Title+" "+record.Observation.Candidate.ProviderSummary) ||
			containsSearchCompanyNameReference(targetName, record.Version.Title+" "+record.Observation.Candidate.ProviderSummary) {
			ids = append(ids, record.Version.NewsID)
		}
	}
	limitExceeded := len(records) > newsapp.MaximumEvidenceSnapshotSize || len(ids) > maximumPreparedFeedNewsIDs
	if len(ids) > maximumPreparedFeedNewsIDs {
		ids = ids[:maximumPreparedFeedNewsIDs]
	}
	if limitExceeded {
		return ids, errResearchFeedEvidenceLimitExceeded
	}
	return ids, nil
}

func injectPreparedEvidence(
	envelope reportResearchInputEnvelope,
	prepared newsstage.PreparedEvidenceParameters,
) (json.RawMessage, error) {
	raw, err := json.Marshal(prepared)
	if err != nil {
		return nil, err
	}
	envelope.Stages[newsstage.PrepareEvidenceStageCode] = raw
	return json.Marshal(envelope)
}

var _ interface {
	PrepareCreateRunParameters(context.Context, string, string, json.RawMessage) (json.RawMessage, error)
} = (*ResearchflowCapabilities)(nil)

func containsDiagnostic(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func searchCandidateIngestRunKey(idempotencyKey, templateRef, templateVersion string, parameters json.RawMessage) string {
	identity := strings.TrimSpace(idempotencyKey)
	if identity == "" {
		fallbackInput := append([]byte(templateRef+"\x00"+templateVersion+"\x00"), parameters...)
		fallback := sha256.Sum256(fallbackInput)
		identity = hex.EncodeToString(fallback[:])
	}
	digest := sha256.Sum256([]byte("news-search-ingest\x00" + identity + "\x00" + templateRef + "\x00" + templateVersion))
	return "prepare-" + hex.EncodeToString(digest[:])
}
