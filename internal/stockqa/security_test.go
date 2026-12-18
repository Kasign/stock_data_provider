package stockqa

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

type fakeSecuritySearch struct {
	snapshot marketdataapp.SecuritySearchSnapshot
	err      error
}

func (f fakeSecuritySearch) SearchStocks(context.Context, marketdataapp.SecuritySearchQuery) (marketdataapp.SecuritySearchSnapshot, error) {
	return f.snapshot, f.err
}

func TestResolveSecurityUniqueAndQuality(t *testing.T) {
	item := marketdataapp.SecuritySearchItem{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH"}
	for _, tc := range []struct {
		name    string
		quality marketdataapp.QualityStatus
		want    SecurityResolutionStatus
	}{
		{"valid", marketdataapp.QualityValid, SecurityResolved},
		{"degraded", marketdataapp.QualityDegraded, SecurityDegraded},
		{"stale", marketdataapp.QualityStale, SecurityDegraded},
		{"unknown", marketdataapp.QualityUnknown, SecurityDegraded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
				Total: 1, TotalIsExact: true, Items: []marketdataapp.SecuritySearchItem{item}, QualityStatus: tc.quality, Source: "provider", FetchedAt: time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC),
			}}, " 贵州茅台 ")
			if got.Status != tc.want || got.Security == nil || got.Security.Symbol != item.Symbol {
				t.Fatalf("ResolveSecurity() = %+v, want status %q and unique SecurityRef", got, tc.want)
			}
		})
	}
}

func TestResolveSecurityRejectsIncompleteAmbiguousCandidates(t *testing.T) {
	got := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Total: 2, TotalIsExact: true, Source: "provider", QualityStatus: marketdataapp.QualityValid,
		Items: []marketdataapp.SecuritySearchItem{
			{Symbol: "000001.SZ", Code: "000001", Name: "平安银行", Exchange: "SZ"},
			{Symbol: "600000.SH", Code: "600000", Name: "浦发银行"},
		},
	}}, "银行")
	if got.Status != SecurityFailed || len(got.Candidates) != 0 {
		t.Fatalf("incomplete ambiguous candidates = %+v, want failed without partial choices", got)
	}
}

func TestResolveSecurityDoesNotTreatUnknownEmptyAsNotFound(t *testing.T) {
	got := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Source: "provider", QualityStatus: marketdataapp.QualityUnknown,
	}}, "不存在")
	if got.Status != SecurityDegraded || got.Security != nil {
		t.Fatalf("unknown-quality empty result = %+v, want degraded without SecurityRef", got)
	}
}

func TestResolveSecurityDistinguishesNoMatchAmbiguityAndFailure(t *testing.T) {
	empty := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{Source: "provider", TotalIsExact: true, QualityStatus: marketdataapp.QualityValid}}, "不存在")
	if empty.Status != SecurityNotFound || empty.Security != nil {
		t.Fatalf("empty result = %+v, want not_found", empty)
	}
	ambiguous := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Total: 2, TotalIsExact: true, Source: "provider", Items: []marketdataapp.SecuritySearchItem{
			{Symbol: "000001.SZ", Code: "000001", Name: "平安银行", Exchange: "SZ"},
			{Symbol: "600000.SH", Code: "600000", Name: "浦发银行", Exchange: "SH"},
		}, QualityStatus: marketdataapp.QualityValid,
	}}, "银行")
	if ambiguous.Status != SecurityAmbiguous || ambiguous.Security != nil || len(ambiguous.Candidates) != 2 {
		t.Fatalf("ambiguous result = %+v, want two candidates and no selected security", ambiguous)
	}
	failed := ResolveSecurity(context.Background(), fakeSecuritySearch{err: errors.New("provider down")}, "贵州茅台")
	if failed.Status != SecurityFailed {
		t.Fatalf("provider error status = %q, want failed", failed.Status)
	}
}

func TestResolveSecurityRetainsSnapshotDiagnosticsOnInvalidIdentity(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	got := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Total: 1, TotalIsExact: true, Source: "provider", FetchedAt: fetchedAt,
		QualityStatus: marketdataapp.QualityStale, QualityReasons: []string{"证券目录数据过期"},
		Items: []marketdataapp.SecuritySearchItem{{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台"}},
	}}, "贵州茅台")
	if got.Status != SecurityFailed {
		t.Fatalf("resolution = %+v, want failed", got)
	}
	if got.QualityStatus != marketdataapp.QualityStale || !got.FetchedAt.Equal(fetchedAt) ||
		len(got.QualityReasons) != 1 || got.QualityReasons[0] != "证券目录数据过期" {
		t.Fatalf("snapshot diagnostics were lost: %+v", got)
	}
}

func TestResolveSecurityRejectsIncompleteIdentityAndInvalidQuality(t *testing.T) {
	incomplete := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Total: 1, TotalIsExact: true, Source: "provider", Items: []marketdataapp.SecuritySearchItem{{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台"}},
		QualityStatus: marketdataapp.QualityValid,
	}}, "贵州茅台")
	if incomplete.Status != SecurityFailed || incomplete.Security != nil {
		t.Fatalf("incomplete identity = %+v, want failed without SecurityRef", incomplete)
	}
	invalid := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Total: 1, Source: "provider", Items: []marketdataapp.SecuritySearchItem{{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH"}},
		QualityStatus: marketdataapp.QualityInvalid,
	}}, "贵州茅台")
	if invalid.Status != SecurityFailed || invalid.Security != nil {
		t.Fatalf("invalid quality = %+v, want failed without SecurityRef", invalid)
	}
	invalidEmpty := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Source: "provider", QualityStatus: marketdataapp.QualityInvalid,
	}}, "不存在")
	if invalidEmpty.Status != SecurityFailed || invalidEmpty.Security != nil {
		t.Fatalf("invalid empty result = %+v, want failed rather than degraded/not_found", invalidEmpty)
	}
}

func TestResolveSecurityRetainsSnapshotDiagnosticsWhenSearchReturnsError(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	got := ResolveSecurity(context.Background(), fakeSecuritySearch{
		snapshot: marketdataapp.SecuritySearchSnapshot{
			Source: "provider", FetchedAt: fetchedAt,
			QualityStatus:  marketdataapp.QualityStale,
			QualityReasons: []string{"证券目录数据过期"},
		},
		err: errors.New("provider request failed"),
	}, "贵州茅台")
	if got.Status != SecurityFailed {
		t.Fatalf("resolution = %+v, want failed", got)
	}
	if got.QualityStatus != marketdataapp.QualityStale || !got.FetchedAt.Equal(fetchedAt) ||
		len(got.QualityReasons) != 1 || got.QualityReasons[0] != "证券目录数据过期" {
		t.Fatalf("partial snapshot diagnostics were lost: %+v", got)
	}
	if !strings.Contains(got.Reason, "provider request failed") {
		t.Fatalf("failure reason = %q, want underlying provider error", got.Reason)
	}
}

func TestResolveSecurityPrioritizesCancellationOverSearchError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := ResolveSecurity(ctx, cancelingErrorSecuritySearch{cancel: cancel, snapshot: marketdataapp.SecuritySearchSnapshot{
		Source: "provider", FetchedAt: time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC),
		QualityStatus: marketdataapp.QualityStale, QualityReasons: []string{"证券目录数据过期"},
	}, err: errors.New("provider failed while cancelling")}, "贵州茅台")
	if got.Status != SecurityFailed || !strings.Contains(got.Reason, "证券解析已取消") {
		t.Fatalf("cancelled search = %+v; want cancellation failure", got)
	}
	if got.QualityStatus != marketdataapp.QualityStale || len(got.QualityReasons) != 1 {
		t.Fatalf("cancelled search lost snapshot diagnostics: %+v", got)
	}
}

type cancelingErrorSecuritySearch struct {
	cancel   context.CancelFunc
	snapshot marketdataapp.SecuritySearchSnapshot
	err      error
}

func (s cancelingErrorSecuritySearch) SearchStocks(context.Context, marketdataapp.SecuritySearchQuery) (marketdataapp.SecuritySearchSnapshot, error) {
	s.cancel()
	return s.snapshot, s.err
}

func TestResolveSecurityRejectsResultReturnedAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := ResolveSecurity(ctx, cancelingSecuritySearch{
		cancel: cancel,
		snapshot: marketdataapp.SecuritySearchSnapshot{
			Total: 1, TotalIsExact: true, Source: "provider", QualityStatus: marketdataapp.QualityValid,
			Items: []marketdataapp.SecuritySearchItem{{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH"}},
		},
	}, "贵州茅台")
	if got.Status != SecurityFailed || got.Security != nil {
		t.Fatalf("cancelled security search = %+v; want failed without accepting returned identity", got)
	}
}

func TestResolveSecurityRejectsInvalidInputAndInconsistentSnapshot(t *testing.T) {
	reader := fakeSecuritySearch{}
	if got := ResolveSecurity(nil, reader, "贵州茅台"); got.Status != SecurityFailed {
		t.Fatalf("nil context status = %q", got.Status)
	}
	if got := ResolveSecurity(context.Background(), nil, "贵州茅台"); got.Status != SecurityFailed {
		t.Fatalf("nil reader status = %q", got.Status)
	}
	if got := ResolveSecurity(context.Background(), reader, ""); got.Status != SecurityFailed {
		t.Fatalf("empty query status = %q", got.Status)
	}
	if got := ResolveSecurity(context.Background(), reader, strings.Repeat("茅", 65)); got.Status != SecurityFailed {
		t.Fatalf("long query status = %q", got.Status)
	}
	if got := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Total: 1, Items: []marketdataapp.SecuritySearchItem{},
	}}, "贵州茅台"); got.Status != SecurityFailed {
		t.Fatalf("inconsistent snapshot status = %q", got.Status)
	}
}

func TestResolveSecurityDoesNotTreatInexactSingleMatchAsUnique(t *testing.T) {
	got := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Total: 1, Items: []marketdataapp.SecuritySearchItem{{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH"}},
		Source: "provider", QualityStatus: marketdataapp.QualityValid,
	}}, "贵州茅台")
	if got.Status != SecurityNeedsRefinement || got.Security != nil || len(got.Candidates) != 0 {
		t.Fatalf("inexact single match = %+v, want needs_refinement without selectable candidates", got)
	}
}

func TestResolveSecurityDoesNotOfferTruncatedCandidateList(t *testing.T) {
	items := make([]marketdataapp.SecuritySearchItem, 0, securitySearchDefaultLimit)
	for i := 0; i < securitySearchDefaultLimit; i++ {
		items = append(items, marketdataapp.SecuritySearchItem{
			Symbol: fmt.Sprintf("%06d.SH", i+1), Code: fmt.Sprintf("%06d", i+1),
			Name: fmt.Sprintf("测试证券%d", i+1), Exchange: "SH",
		})
	}
	got := ResolveSecurity(context.Background(), fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
		Total: securitySearchDefaultLimit + 1, TotalIsExact: true, Items: items,
		Source: "provider", QualityStatus: marketdataapp.QualityValid,
	}}, "测试证券")
	if got.Status != SecurityNeedsRefinement || len(got.Candidates) != 0 {
		t.Fatalf("truncated candidate result = %+v, want needs_refinement without selectable candidates", got)
	}
	if !strings.Contains(got.Reason, "请缩小证券查询范围") {
		t.Fatalf("truncated candidate reason = %q, want query refinement guidance", got.Reason)
	}
}
