package application

import (
	"context"
	"testing"
	"time"
)

func TestEvaluateNewsCandidateAdmission(t *testing.T) {
	from := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 21, 15, 59, 59, 0, time.UTC)
	published := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	outside := from.Add(-time.Second)
	after := to.Add(time.Second)

	tests := []struct {
		name     string
		request  NewsCandidateAdmissionRequest
		accepted bool
		reason   string
	}{
		{
			name: "Search without SubjectRefs uses target-scoped query",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceSearch, TargetSymbol: "600000.SH",
				SearchQuery: "600000.SH A股新闻", SearchQueryDimension: "report_research",
				SearchQuerySymbol: "600000.SH", SearchQueryScoped: true,
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
			},
			accepted: true, reason: "search_query_scoped_to_target",
		},
		{
			name: "Search explicit other security is rejected",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceSearch, TargetSymbol: "600000.SH",
				SearchQuery: "600000.SH A股新闻", SearchQueryDimension: "report_research",
				SearchQuerySymbol: "600000.SH", SearchQueryScoped: true,
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				SubjectRefs: []string{"security:000001"},
			},
			reason: "subject_ref_conflicts_with_target",
		},
		{
			name: "Search explicit same code on another exchange is rejected",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceSearch, TargetSymbol: "600000.SH",
				SearchQuery: "600000.SH A股新闻", SearchQueryDimension: "report_research",
				SearchQuerySymbol: "600000.SH", SearchQueryScoped: true,
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				SubjectRefs: []string{"security:600000.SZ"},
			},
			reason: "subject_ref_conflicts_with_target",
		},
		{
			name: "Search query must be scoped to the requested security",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceSearch, TargetSymbol: "600000.SH",
				SearchQuery: "000001.SZ A股新闻", SearchQueryDimension: "report_research",
				SearchQuerySymbol: "000001.SZ", SearchQueryScoped: true,
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
			},
			reason: "search_query_not_scoped_to_target",
		},
		{
			name: "Feed explicit other security is rejected",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				SubjectRefs: []string{"security:000001.SZ"},
			},
			reason: "subject_ref_conflicts_with_target",
		},
		{
			name: "Feed without relation evidence is rejected",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				Title: "市场整体行情分析", Summary: "指数出现波动",
			},
			reason: "feed_security_relation_unconfirmed",
		},
		{
			name: "Feed with matching six digit SubjectRef is accepted",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				SubjectRefs: []string{"security:600000"},
			},
			accepted: true, reason: "subject_ref_matches_target",
		},
		{
			name: "Feed with matching full SubjectRef is accepted",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				SubjectRefs: []string{"security:600000.SH"},
			},
			accepted: true, reason: "subject_ref_matches_target",
		},
		{
			name: "Feed can match complete security symbol in text",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				Title: "600000.SH 发布经营公告",
			},
			accepted: true, reason: "security_symbol_in_text",
		},
		{
			name: "Feed accepts exact six digit security code",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				Title: "600000 发布经营公告",
			},
			accepted: true, reason: "security_symbol_in_text",
		},
		{
			name: "Feed ignores non-security subject references",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				SubjectRefs: []string{"industry:banking"},
				Title:       "600000.SH 发布经营公告",
			},
			accepted: true, reason: "security_symbol_in_text",
		},
		{
			name: "Feed rejects partial numeric match",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedAt: &published, PublishedAtFrom: from, PublishedAtTo: to,
				Title: "1600000.SH 发布公告",
			},
			reason: "feed_security_relation_unconfirmed",
		},
		{
			name: "Feed date-only publication is accepted after the Shanghai day ended",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedDate: "2026-12-20", PublishedAtFrom: from, PublishedAtTo: to,
				SubjectRefs: []string{"security:600000.SH"},
			},
			accepted: true, reason: "subject_ref_matches_target",
		},
		{
			name: "Feed date-only publication on cutoff day is rejected",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceFeed, TargetSymbol: "600000.SH",
				PublishedDate: "2026-12-21", PublishedAtFrom: from, PublishedAtTo: to,
				SubjectRefs: []string{"security:600000.SH"},
			},
			reason: "published_date_out_of_window",
		},
		{
			name: "Missing PublishedAt is rejected",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceSearch, TargetSymbol: "600000.SH",
				SearchQuery: "600000.SH A股新闻", SearchQueryDimension: "report_research",
				SearchQuerySymbol: "600000.SH", SearchQueryScoped: true,
				PublishedAtFrom: from, PublishedAtTo: to,
			},
			reason: "published_at_missing",
		},
		{
			name: "PublishedAt before window is rejected",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceSearch, TargetSymbol: "600000.SH",
				SearchQuery: "600000.SH A股新闻", SearchQueryDimension: "report_research",
				SearchQuerySymbol: "600000.SH", SearchQueryScoped: true,
				PublishedAt: &outside, PublishedAtFrom: from, PublishedAtTo: to,
			},
			reason: "published_at_out_of_window",
		},
		{
			name: "PublishedAt after Run cutoff is rejected",
			request: NewsCandidateAdmissionRequest{
				Source: NewsCandidateSourceSearch, TargetSymbol: "600000.SH",
				SearchQuery: "600000.SH A股新闻", SearchQueryDimension: "report_research",
				SearchQuerySymbol: "600000.SH", SearchQueryScoped: true,
				PublishedAt: &after, PublishedAtFrom: from, PublishedAtTo: to,
			},
			reason: "published_at_out_of_window",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := evaluateNewsCandidate(test.request)
			if result.Accepted != test.accepted || result.ReasonCode != test.reason {
				t.Fatalf("admission = %+v, want accepted=%v reason=%q", result, test.accepted, test.reason)
			}
		})
	}
}

func TestServiceEvaluateNewsCandidateUsesResearchAdmissionRule(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	service, err := NewService(&contextRepoFake{}, &evidenceRepoFake{}, &authorizerFake{}, func() time.Time { return now }, &fixedIDs{})
	if err != nil {
		t.Fatal(err)
	}
	published := now.Add(-time.Hour)
	result, err := service.EvaluateNewsCandidate(context.Background(), NewsCandidateAdmissionRequest{
		Source: NewsCandidateSourceSearch, TargetSymbol: "600000.SH",
		SearchQuery: "600000.SH A股新闻", SearchQueryDimension: "report_research",
		SearchQuerySymbol: "600000.SH", SearchQueryScoped: true,
		PublishedAt: &published, PublishedAtFrom: now.Add(-24 * time.Hour), PublishedAtTo: now,
	})
	if err != nil || !result.Accepted {
		t.Fatalf("Research candidate admission = %+v, err=%v", result, err)
	}
}
