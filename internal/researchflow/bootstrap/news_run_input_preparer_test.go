package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
)

type newsRunInputSourceFake struct {
	feedCandidates []newscontract.FeedCandidate
	searchResult   newscontract.SearchCandidateResult
	ingested       []newscontract.SearchCandidate
	feedFrom       time.Time
	feedTo         time.Time
	feedSystemAsOf time.Time
}

func (f *newsRunInputSourceFake) SearchForResearch(context.Context, string, string, int) newscontract.SearchCandidateResult {
	return f.searchResult
}

func (f *newsRunInputSourceFake) ListFeedCandidates(_ context.Context, from, to, systemAsOf time.Time) ([]newscontract.FeedCandidate, []string, error) {
	f.feedFrom, f.feedTo, f.feedSystemAsOf = from, to, systemAsOf
	return f.feedCandidates, []string{}, nil
}

func (f *newsRunInputSourceFake) IngestResearchSearchCandidates(_ context.Context, _ string, candidates []newscontract.SearchCandidate) newscontract.SearchCandidateIngestResult {
	f.ingested = append([]newscontract.SearchCandidate(nil), candidates...)
	return newscontract.SearchCandidateIngestResult{
		Status: "success", NewsIDs: []string{"search-news-1"}, Ingested: len(candidates),
		FailureReasons: map[string]int{},
		ProviderRuns: []newscontract.SearchProviderIngestOutcome{{
			ProviderCode: "bocha", Status: "success", Ingested: len(candidates),
		}},
	}
}

type candidateAdmissionFake struct {
	requests []researchapp.NewsCandidateAdmissionRequest
}

func (f *candidateAdmissionFake) EvaluateNewsCandidate(_ context.Context, request researchapp.NewsCandidateAdmissionRequest) (researchapp.NewsCandidateAdmissionResult, error) {
	f.requests = append(f.requests, request)
	targetRef := "security:" + request.TargetSymbol
	for _, ref := range request.SubjectRefs {
		if ref != targetRef {
			return researchapp.NewsCandidateAdmissionResult{ReasonCode: "subject_ref_conflicts_with_target"}, nil
		}
	}
	if request.Source == researchapp.NewsCandidateSourceFeed && len(request.SubjectRefs) == 0 {
		return researchapp.NewsCandidateAdmissionResult{ReasonCode: "feed_security_relation_unconfirmed"}, nil
	}
	if request.PublishedAt == nil {
		return researchapp.NewsCandidateAdmissionResult{ReasonCode: "published_at_missing"}, nil
	}
	if request.PublishedAt.Before(request.PublishedAtFrom) || request.PublishedAt.After(request.PublishedAtTo) {
		return researchapp.NewsCandidateAdmissionResult{ReasonCode: "published_at_out_of_window"}, nil
	}
	return researchapp.NewsCandidateAdmissionResult{Accepted: true, ReasonCode: "accepted"}, nil
}

func TestNewsRunInputPreparerAdmitsBeforeSearchIngestion(t *testing.T) {
	tradeDate := "2026-12-14"
	from, to, err := researchNewsWindow(tradeDate)
	if err != nil {
		t.Fatal(err)
	}
	published := from.Add(time.Hour)
	observed := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	feed := newscontract.FeedCandidate{
		NewsID: "feed-news-1", PublishedAt: &published,
		SubjectRefs: []string{"security:600000.SH"}, Title: "浦发银行公告",
	}
	search := newscontract.SearchCandidateResult{
		Status: "success",
		Candidates: []newscontract.SearchCandidate{
			{ProviderCode: "bocha", Title: "目标证券相关行业报道", PublishedAt: &published},
			{ProviderCode: "bocha", Title: "明确指向其他证券", PublishedAt: &published, SubjectRefs: []string{"security:000001.SZ"}},
			{ProviderCode: "bocha", Title: "缺少发布时间"},
		},
		Outcomes: []newscontract.SearchProviderOutcome{{
			ProviderCode: "bocha", Status: "success", CandidateCount: 3, ObservedAt: observed,
		}},
	}
	news := &newsRunInputSourceFake{feedCandidates: []newscontract.FeedCandidate{
		feed,
		{NewsID: "feed-news-unrelated", PublishedAt: &published, Title: "市场整体行情"},
	}, searchResult: search}
	research := &candidateAdmissionFake{}
	preparer, err := NewNewsRunInputPreparer(news, research)
	if err != nil {
		t.Fatal(err)
	}
	parameters := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"600000.SH"},
		"quant.factor":{"symbol":"600000.SH"},
		"quant.trend":{"symbol":"600000.SH"}
	}}`)
	prepared, err := preparer.PrepareCreateRunParameters(
		context.Background(), to, "create-run-idem-1", reportResearchTemplateRef, "1.1.0", parameters,
	)
	if err != nil {
		t.Fatal(err)
	}
	var envelope reportResearchInputEnvelope
	if err := json.Unmarshal(prepared, &envelope); err != nil {
		t.Fatal(err)
	}
	value, err := newscontractPreparedEvidence(envelope.Stages)
	if err != nil {
		t.Fatal(err)
	}
	if value.FeedNewsCount != 1 || value.SearchCandidateCount != 3 || value.SearchIngestedCount != 1 ||
		value.SearchIngestFailedCount != 0 || value.SearchStatus != "success" {
		t.Fatalf("prepared counts/status = %+v", value)
	}
	if len(value.NewsIDs) != 2 || value.NewsIDs[0] != "feed-news-1" || value.NewsIDs[1] != "search-news-1" {
		t.Fatalf("Run NewsIDs = %v", value.NewsIDs)
	}
	if len(news.ingested) != 1 || news.ingested[0].Title != "目标证券相关行业报道" {
		t.Fatalf("News received candidates before Research admission: %+v", news.ingested)
	}
	if !containsResearchflowDiagnostic(value.Diagnostics, "news_search_candidates_rejected") ||
		!containsResearchflowDiagnostic(value.Diagnostics, "news_search_publication_time_unknown") ||
		!containsResearchflowDiagnostic(value.Diagnostics, "news_feed_candidates_rejected") ||
		!containsResearchflowDiagnostic(value.Diagnostics, "news_feed_candidate_rejected:feed_security_relation_unconfirmed:1") ||
		!containsResearchflowDiagnostic(value.Diagnostics, "news_search_candidate_rejected:subject_ref_conflicts_with_target:1") {
		t.Fatalf("candidate rejection diagnostics are incomplete: %v", value.Diagnostics)
	}
}

func TestNewsRunInputPreparerPreservesPartialSearchProviderOutcomes(t *testing.T) {
	tradeDate := "2026-12-14"
	from, to, err := researchNewsWindow(tradeDate)
	if err != nil {
		t.Fatal(err)
	}
	published := from.Add(time.Hour)
	observed := time.Date(2026, 12, 14, 2, 0, 0, 0, time.UTC)
	news := &newsRunInputSourceFake{
		searchResult: newscontract.SearchCandidateResult{
			Status: "partial", FailureCode: "provider_partial_failure",
			Candidates: []newscontract.SearchCandidate{{
				ProviderCode: "bocha", Title: "目标证券相关公告", PublishedAt: &published,
			}},
			Outcomes: []newscontract.SearchProviderOutcome{
				{ProviderCode: "bocha", Status: "success", CandidateCount: 1, ObservedAt: observed},
				{ProviderCode: "tavily", Status: "failed", ErrorCode: "provider_timeout", Retryable: true, ObservedAt: observed},
			},
		},
	}
	preparer, err := NewNewsRunInputPreparer(news, &candidateAdmissionFake{})
	if err != nil {
		t.Fatal(err)
	}
	parameters := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"600000.SH"},
		"quant.factor":{"symbol":"600000.SH"},
		"quant.trend":{"symbol":"600000.SH"}
	}}`)
	prepared, err := preparer.PrepareCreateRunParameters(
		context.Background(), to, "partial-search", reportResearchTemplateRef, "1.1.0", parameters,
	)
	if err != nil {
		t.Fatal(err)
	}
	var envelope reportResearchInputEnvelope
	if err := json.Unmarshal(prepared, &envelope); err != nil {
		t.Fatal(err)
	}
	value, err := newscontractPreparedEvidence(envelope.Stages)
	if err != nil {
		t.Fatal(err)
	}
	if value.Status != "partial" || value.SearchStatus != "partial" ||
		value.SearchFailureCode != "provider_partial_failure" || value.SearchIngestedCount != 1 {
		t.Fatalf("partial Search status was not preserved: %+v", value)
	}
	if len(value.NewsIDs) != 1 || value.NewsIDs[0] != "search-news-1" || len(value.SearchOutcomes) != 2 {
		t.Fatalf("successful Search candidate or provider outcomes were lost: %+v", value)
	}
	if value.SearchOutcomes[0].ProviderCode != "bocha" ||
		value.SearchOutcomes[0].Status != "success" ||
		value.SearchOutcomes[0].IngestStatus != "success" ||
		value.SearchOutcomes[1].ProviderCode != "tavily" ||
		value.SearchOutcomes[1].Status != "failed" ||
		value.SearchOutcomes[1].ErrorCode != "provider_timeout" ||
		!value.SearchOutcomes[1].Retryable {
		t.Fatalf("provider-level Search outcomes are incomplete: %+v", value.SearchOutcomes)
	}
}

func TestNewsRunInputPreparerUsesRunSystemAsOfForBothSources(t *testing.T) {
	tradeDate := "2026-12-14"
	from, tradeDateEnd, err := researchNewsWindow(tradeDate)
	if err != nil {
		t.Fatal(err)
	}
	systemAsOf := tradeDateEnd.Add(-time.Hour)
	publishedAfterCutoff := systemAsOf.Add(time.Minute)
	news := &newsRunInputSourceFake{
		feedCandidates: []newscontract.FeedCandidate{{
			NewsID: "feed-after-cutoff", PublishedAt: &publishedAfterCutoff,
			SubjectRefs: []string{"security:600000.SH"}, Title: "截止时间之后发布",
		}},
		searchResult: newscontract.SearchCandidateResult{
			Status: "success",
			Candidates: []newscontract.SearchCandidate{{
				ProviderCode: "bocha", Title: "截止时间之后发布", PublishedAt: &publishedAfterCutoff,
			}},
		},
	}
	research := &candidateAdmissionFake{}
	preparer, err := NewNewsRunInputPreparer(news, research)
	if err != nil {
		t.Fatal(err)
	}
	parameters := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"600000.SH"},
		"quant.factor":{"symbol":"600000.SH"},
		"quant.trend":{"symbol":"600000.SH"}
	}}`)
	prepared, err := preparer.PrepareCreateRunParameters(
		context.Background(), systemAsOf, "cutoff-test", reportResearchTemplateRef, "1.1.0", parameters,
	)
	if err != nil {
		t.Fatal(err)
	}
	var envelope reportResearchInputEnvelope
	if err := json.Unmarshal(prepared, &envelope); err != nil {
		t.Fatal(err)
	}
	value, err := newscontractPreparedEvidence(envelope.Stages)
	if err != nil {
		t.Fatal(err)
	}
	if len(value.NewsIDs) != 0 || len(news.ingested) != 0 {
		t.Fatalf("candidate published after SystemAsOf entered Run or News: ids=%v ingested=%v", value.NewsIDs, news.ingested)
	}
	if !news.feedFrom.Equal(from) || !news.feedTo.Equal(systemAsOf) || !news.feedSystemAsOf.Equal(systemAsOf) {
		t.Fatalf("Feed query bounds = %s..%s (SystemAsOf %s), want %s..%s (%s)",
			news.feedFrom, news.feedTo, news.feedSystemAsOf, from, systemAsOf, systemAsOf)
	}
	if len(research.requests) != 2 {
		t.Fatalf("expected Feed and Search to share Research admission, got %d requests", len(research.requests))
	}
	for _, request := range research.requests {
		if !request.PublishedAtTo.Equal(systemAsOf) {
			t.Fatalf("candidate admission cutoff = %v, want %s", request.PublishedAtTo, systemAsOf)
		}
	}
}

func TestNewsRunInputPreparerIgnoresRiskTradeDate(t *testing.T) {
	cutoff := time.Date(2026, 12, 14, 2, 0, 0, 0, time.UTC)
	from, _, err := researchNewsWindow("2026-12-14")
	if err != nil {
		t.Fatal(err)
	}
	news := &newsRunInputSourceFake{}
	preparer, err := NewNewsRunInputPreparer(news, &candidateAdmissionFake{})
	if err != nil {
		t.Fatal(err)
	}
	parameters := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"600000.SH"},
		"quant.risk":{"symbol":"600000.SH","trade_date":"2026-12-01"}
	}}`)
	if _, err := preparer.PrepareCreateRunParameters(
		context.Background(), cutoff, "risk-date-is-independent", reportResearchTemplateRef, "1.1.0", parameters,
	); err != nil {
		t.Fatal(err)
	}
	if !news.feedFrom.Equal(from) || !news.feedTo.Equal(cutoff) {
		t.Fatalf("News window must follow Run cutoff, not Risk trade_date: got %s..%s, want %s..%s",
			news.feedFrom, news.feedTo, from, cutoff)
	}
}

func TestNewsRunInputPreparerDoesNotChangeOtherTemplates(t *testing.T) {
	news := &newsRunInputSourceFake{}
	preparer, err := NewNewsRunInputPreparer(news, &candidateAdmissionFake{})
	if err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"stages":{"example":{"value":1}}}`)
	result, err := preparer.PrepareCreateRunParameters(context.Background(), time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), "", "news.search_candidates", "1.0.0", input)
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != string(input) {
		t.Fatalf("non-report template parameters changed: %s", result)
	}
}

func newscontractPreparedEvidence(stages map[string]json.RawMessage) (newscontract.PreparedEvidenceParameters, error) {
	raw := stages[newscontract.PrepareEvidenceStageCode]
	var value newscontract.PreparedEvidenceParameters
	err := json.Unmarshal(raw, &value)
	return value, err
}
