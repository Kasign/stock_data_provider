package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func TestTushareFetchCorporateActionsKeepsAnnouncementAndEffectiveDatesSeparate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"fields":["ts_code","end_date","ann_date","div_proc","stk_bo_rate","stk_co_rate","cash_div","cash_div_tax","record_date","ex_date","pay_date","imp_ann_date"],"items":[["600519.SH","20251231","20260320","实施","0.05","0.05","0.50","0.60","20260615","20260616","20260616","20260610"],["600519.SH","20251231","20260401","预案",null,null,null,null,null,null,null,null]]}}`))
	}))
	defer server.Close()
	p := NewTushareConfigured(time.Second, server.URL, "test-token")
	items, err := p.FetchCorporateActions(context.Background(), "600519.SH", "2026-03-01", "2026-06-30")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d actions, want 2", len(items))
	}
	got := items[0]
	if got.AnnouncementDate != "2026-03-20" || got.ImplementationAnnouncementDate != "2026-06-10" || got.ExDate != "2026-06-16" {
		t.Fatalf("announcement, implementation and ex-date must remain distinct: %+v", got)
	}
	if got.CashDividendCNY == nil || *got.CashDividendCNY != 0.5 || got.CashDividendBeforeTaxCNY == nil || *got.CashDividendBeforeTaxCNY != 0.6 {
		t.Fatalf("cash dividend tax bases were not mapped correctly: %+v", got)
	}
	if got.HolderScope != model.CorporateActionHolderScopeAllShareholders || got.ReferencePriceIncluded == nil || !*got.ReferencePriceIncluded {
		t.Fatalf("ordinary Tushare dividend must be classified as all-shareholder exchange-reference action: %+v", got)
	}
	if got.NormalizedStatus != "implemented" || !got.TermsComplete {
		t.Fatalf("implemented Tushare dividend must expose normalized status and complete terms: %+v", got)
	}
	if items[1].NormalizedStatus != "proposal" || items[1].TermsComplete {
		t.Fatalf("proposal must not be treated as an implemented adjustment event: %+v", items[1])
	}
	expectedImplementationBoundary := time.Date(2026, 6, 10, 23, 59, 59, 0, providerMarketLocation()).UTC()
	if got.AvailableAt == nil || !got.AvailableAt.Equal(expectedImplementationBoundary) ||
		got.QualityStatus != model.QualityDegraded || len(got.QualityReasons) == 0 ||
		got.QualityReasons[0] != "provider_available_at_date_only_boundary" {
		t.Fatalf("implemented action must use a conservative date-only boundary, not an exact timestamp: %+v", got)
	}
	if got.ProviderEventID != "600519.SH|2025-12-31|2026-03-20" {
		t.Fatalf("implementation announcement date must not change stable event identity: %q", got.ProviderEventID)
	}
	proposal := items[1]
	expectedProposalBoundary := time.Date(2026, 4, 1, 23, 59, 59, 0, providerMarketLocation()).UTC()
	if proposal.ExDate != "" || proposal.EventStatus != "预案" || proposal.AnnouncementDate != "2026-04-01" ||
		proposal.HolderScope != model.CorporateActionHolderScopeUnknown || proposal.ReferencePriceIncluded != nil ||
		proposal.AvailableAt == nil || !proposal.AvailableAt.Equal(expectedProposalBoundary) {
		t.Fatalf("proposal must retain its date-only public boundary without invented ex-date or reference-price treatment: %+v", proposal)
	}
}

func TestTushareCorporateActionRequiresAnnouncementDateForNonProposalStatus(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	for _, status := range []string{"approved", "implemented", "cancelled"} {
		availableAt, reason := tushareCorporateActionAvailableAt(
			"2026-03-20", "", status, "2026-06-15", "2026-06-16", "2026-06-16", fetchedAt,
		)
		if availableAt != nil || reason != "provider_implementation_announcement_date_missing" {
			t.Fatalf("%s terms without their announcement date must remain unavailable: available_at=%v reason=%q", status, availableAt, reason)
		}
	}
}

func TestTushareCorporateActionDoesNotExposeDateOnlyAnnouncementBeforeEndOfDay(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	availableAt, reason := tushareCorporateActionAvailableAt(
		"2026-12-17", "", "proposal", "", "", "", fetchedAt,
	)
	if availableAt != nil || reason != "provider_available_at_date_only_boundary_not_reached" {
		t.Fatalf("same-day date-only announcement must remain unavailable before end of day: available_at=%v reason=%q", availableAt, reason)
	}
}

func TestTushareCorporateActionUsesLatestAnnouncementDateForRevision(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	initial, initialReason := tushareCorporateActionAvailableAt(
		"2026-03-20", "", "proposal", "", "", "", fetchedAt,
	)
	revised, revisedReason := tushareCorporateActionAvailableAt(
		"2026-03-20", "2026-06-10", "implemented", "2026-06-15", "2026-06-16", "2026-06-16", fetchedAt,
	)
	expectedInitial := time.Date(2026, 3, 20, 23, 59, 59, 0, providerMarketLocation()).UTC()
	expectedRevised := time.Date(2026, 6, 10, 23, 59, 59, 0, providerMarketLocation()).UTC()
	if initial == nil || !initial.Equal(expectedInitial) || initialReason != "provider_available_at_date_only_boundary" {
		t.Fatalf("initial proposal boundary mismatch: available_at=%v reason=%q", initial, initialReason)
	}
	if revised == nil || !revised.Equal(expectedRevised) || revisedReason != "provider_available_at_date_only_boundary" {
		t.Fatalf("implementation revision boundary mismatch: available_at=%v reason=%q", revised, revisedReason)
	}
}

func TestTushareFetchCorporateActionsRequiresToken(t *testing.T) {
	p := NewTushareConfigured(time.Second, "", "")
	if _, err := p.FetchCorporateActions(context.Background(), "600519.SH", "2026-01-01", "2026-10-30"); err == nil {
		t.Fatal("expected missing token error")
	}
}
