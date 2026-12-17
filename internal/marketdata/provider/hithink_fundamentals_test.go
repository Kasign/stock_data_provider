package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

func newHithinkFundamentalsTestServer(t *testing.T, abilitiesJSON string) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	statementRequests := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-api-key") != "unit-test-key" {
			http.Error(w, "missing API key header", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/a-share/financials/indicators":
			if r.URL.Query().Get("thscode") != "600519.SH" || r.URL.Query().Get("report") != "2026-2" {
				http.Error(w, "unexpected indicators query", http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprintf(w, `{"code":0,"data":{"thscode":"600519.SH","report":"2026-2","abilities":%s}}`, abilitiesJSON)
		case "/api/a-share/financials/income-statements",
			"/api/a-share/financials/balance-sheets",
			"/api/a-share/financials/cash-flow-statements":
			statementRequests.Add(1)
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"item":[]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server, statementRequests
}

func TestHithinkFundamentalsMissingStandardAbilityBecomesUnknown(t *testing.T) {
	abilities := `[
		{"ability":"profitability","indicators":[{"index_id":"roe","value":"0.1"}]},
		{"ability":"operation","indicators":[{"index_id":"turnover_rate","value":"1.2"}]},
		{"ability":"growth","indicators":[{"index_id":"revenue_growth","value":"0.08"}]},
		{"ability":"solvency","indicators":[{"index_id":"current_ratio","value":"1.5"}]},
		{"ability":"cash-flow","indicators":[{"index_id":"cash_flow_ratio","value":"0.7"}]}
	]`
	server, _ := newHithinkFundamentalsTestServer(t, abilities)
	hithink := NewHithinkConfigured(3*time.Second, server.URL, "unit-test-key")

	got, err := hithink.FetchFundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil {
		t.Fatalf("FetchFundamentals should preserve the partial snapshot: %v", err)
	}
	if !got.HasData || got.QualityStatus != model.QualityDegraded {
		t.Fatalf("partial fundamentals must be available but degraded: %+v", got)
	}

	var found bool
	for _, section := range got.Sections {
		if section.Category != "dupont" {
			continue
		}
		found = true
		if section.HasData || len(section.Metrics) != 0 || section.QualityStatus != model.QualityUnknown {
			t.Fatalf("missing standard ability must be unknown and empty, got %+v", section)
		}
		if !containsHithinkReason(section.QualityReasons, "provider_fundamental_ability_not_returned") {
			t.Fatalf("missing standard ability reason not recorded: %+v", section.QualityReasons)
		}
	}
	if !found {
		t.Fatalf("missing standard ability should still have an explicit section: %+v", got.Sections)
	}
	if !containsHithinkReason(got.QualityReasons, "provider_fundamental_ability_missing:dupont") {
		t.Fatalf("snapshot-level missing ability reason not recorded: %+v", got.QualityReasons)
	}
}

func TestHithinkFundamentalsRejectsUnknownOrDuplicateAbilityBeforeStatementCalls(t *testing.T) {
	cases := []struct {
		name      string
		abilities string
		wantError string
	}{
		{
			name:      "unknown ability",
			abilities: `[{"ability":"invented-group","indicators":[]}] `,
			wantError: "未知能力分区",
		},
		{
			name: "duplicate normalized category",
			abilities: `[
				{"ability":"operation","indicators":[]},
				{"ability":"operating","indicators":[]}
			]`,
			wantError: "重复能力分区",
		},
		{
			name:      "duplicate metric identifier",
			abilities: `[{"ability":"profitability","indicators":[{"index_id":"roe","value":"0.1"},{"index_id":"ROE","value":"0.2"}]}]`,
			wantError: "重复指标 ID",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server, statementRequests := newHithinkFundamentalsTestServer(t, tc.abilities)
			hithink := NewHithinkConfigured(3*time.Second, server.URL, "unit-test-key")
			_, err := hithink.FetchFundamentals(context.Background(), "600519.SH", 2026, 2)
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("expected error containing %q, got %v", tc.wantError, err)
			}
			if got := statementRequests.Load(); got != 0 {
				t.Fatalf("invalid ability response should be rejected before statement calls, got %d calls", got)
			}
		})
	}
}

func containsHithinkReason(reasons []string, expected string) bool {
	for _, reason := range reasons {
		if reason == expected {
			return true
		}
	}
	return false
}

func TestHithinkFundamentalsRejectsDuplicateStatementRowsForTargetReport(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	periodEnd := time.Date(2026, time.June, 30, 0, 0, 0, 0, location).UnixMilli()
	publicationDate := time.Date(2026, time.August, 25, 0, 0, 0, 0, location).UnixMilli()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/a-share/financials/indicators":
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"thscode":"600519.SH","report":"2026-2","abilities":[]}}`)
		case "/api/a-share/financials/income-statements":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"item": []map[string]any{
					{"thscode": "600519.SH", "period_end_ms": periodEnd, "report_date_ms": publicationDate, "operating_income": 1000.0},
					{"thscode": "600519.SH", "period_end_ms": periodEnd, "report_date_ms": publicationDate, "operating_income": 2000.0},
				}},
			})
		case "/api/a-share/financials/balance-sheets", "/api/a-share/financials/cash-flow-statements":
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"item":[]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewHithinkConfigured(3*time.Second, server.URL, "unit-test-key")
	got, err := provider.FetchFundamentals(context.Background(), "600519.SH", 2026, 2)
	if err != nil {
		t.Fatalf("partial fundamentals should remain usable when one statement endpoint is ambiguous: %v", err)
	}
	var income *model.FundamentalSection
	for i := range got.Sections {
		if got.Sections[i].Category == "income_statement" {
			income = &got.Sections[i]
			break
		}
	}
	if income == nil {
		t.Fatalf("income-statement section is missing: %+v", got.Sections)
	}
	if income.HasData || len(income.Metrics) != 0 {
		t.Fatalf("ambiguous duplicate rows must not be used as a statement: %+v", *income)
	}
	if !containsHithinkReason(income.QualityReasons, "provider_statement_unavailable_or_target_period_missing") {
		t.Fatalf("duplicate report rows should be represented as unavailable, got %+v", *income)
	}
	if !containsHithinkReason(got.QualityReasons, "income_statement_provider_unavailable") {
		t.Fatalf("snapshot should preserve statement-unavailable reason, got %+v", got.QualityReasons)
	}
}

func TestHithinkFundamentalsReportsFieldLevelParseIssues(t *testing.T) {
	abilities := `[
		{"ability":"profitability","indicators":[
			{"index_id":"roe","value":"0.1"},
			{"index_id":"net_profit_margin","value":null},
			{"index_id":"gross_profit_margin","value":"not-a-number"},
			{"index_id":"net_profit","value":{}},
			{"value":"1.2"}
		]}
	]`
	server, _ := newHithinkFundamentalsTestServer(t, abilities)
	provider := NewHithinkConfigured(3*time.Second, server.URL, "unit-test-key")
	reporter := validation.NewReporter(validation.DefaultMaxIssues)
	ctx := validation.WithReporter(context.Background(), reporter)
	got, err := provider.FetchFundamentals(ctx, "600519.SH", 2026, 2)
	if err != nil {
		t.Fatalf("partial fundamentals should be retained: %v", err)
	}
	if got.QualityStatus != model.QualityDegraded {
		t.Fatalf("invalid/missing indicator values must degrade the snapshot: %+v", got)
	}
	issues := reporter.Snapshot().Issues
	want := map[string]string{
		"net_profit_margin":   "missing_value",
		"gross_profit_margin": "invalid_number",
		"net_profit":          "invalid_number",
		"metric_key":          "missing_field",
	}
	for field, code := range want {
		found := false
		for _, issue := range issues {
			if issue.Field == field && issue.Code == code && issue.Stage == validation.StageParse &&
				issue.ProviderField != "" && issue.RowIndex != nil && *issue.RowIndex >= 0 &&
				issue.Symbol == "600519.SH" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected field-level issue %s/%s, got %+v", field, code, issues)
		}
	}
}

func TestHithinkFundamentalStatementDoesNotInferPublicationTimeFromReportDate(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	periodEnd := time.Date(2026, time.June, 30, 0, 0, 0, 0, location).UnixMilli()
	unverifiedReportDate := time.Date(2026, time.August, 25, 0, 0, 0, 0, location).UnixMilli()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/a-share/financials/indicators":
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"thscode":"600519.SH","report":"2026-2","abilities":[]}}`)
		case "/api/a-share/financials/income-statements":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"item": []map[string]any{
				{"thscode": "600519.SH", "period_end_ms": "not-a-timestamp", "report_date_ms": nil, "operating_income": 100.0},
				{"thscode": "600519.SH", "period_end_ms": periodEnd, "report_date_ms": unverifiedReportDate, "operating_income": 200.0},
			}}})
		case "/api/a-share/financials/balance-sheets", "/api/a-share/financials/cash-flow-statements":
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"item":[]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	reporter := validation.NewReporter(validation.DefaultMaxIssues)
	ctx := validation.WithReporter(context.Background(), reporter)
	got, err := NewHithinkConfigured(3*time.Second, server.URL, "unit-test-key").FetchFundamentals(ctx, "600519.SH", 2026, 2)
	if err != nil {
		t.Fatalf("invalid optional statement evidence should preserve partial snapshot: %v", err)
	}
	var income *model.FundamentalSection
	for i := range got.Sections {
		if got.Sections[i].Category == "income_statement" {
			income = &got.Sections[i]
			break
		}
	}
	if income == nil || !income.HasData || income.QualityStatus != model.QualityDegraded {
		t.Fatalf("statement should retain valid metric but remain degraded without verified publication time: %+v", income)
	}
	if income.PublicationDate != "" || income.AvailableAt != nil {
		t.Fatalf("unverified report_date_ms must not become publication/availability time: %+v", income)
	}
	if !containsHithinkReason(income.QualityReasons, "publication_date_not_exposed_by_provider") {
		t.Fatalf("statement must explain unavailable publication time: %+v", income.QualityReasons)
	}
	foundPeriod := false
	for _, issue := range reporter.Snapshot().Issues {
		if issue.ProviderField == "period_end_ms" && issue.Field == "report_date" &&
			issue.Code == "invalid_date" && issue.RowIndex != nil && *issue.RowIndex == 0 {
			foundPeriod = true
		}
	}
	if !foundPeriod {
		t.Fatalf("expected invalid report-period issue, got %+v", reporter.Snapshot().Issues)
	}
}

func TestHithinkFundamentalsRejectPathsReportIdentityIssues(t *testing.T) {
	validData := `{"thscode":"600519.SH","report":"2026-2","abilities":[]}`
	cases := []struct {
		name, data, field, providerField, code string
		rowIndex                               int
	}{
		{name: "symbol mismatch", data: strings.Replace(validData, "600519.SH", "600036.SH", 1), field: "symbol", providerField: "thscode", code: "symbol_mismatch", rowIndex: -1},
		{name: "report mismatch", data: strings.Replace(validData, "2026-2", "2026-1", 1), field: "report_period", providerField: "report", code: "report_period_mismatch", rowIndex: -1},
		{name: "unknown category", data: `{"thscode":"600519.SH","report":"2026-2","abilities":[{"ability":"unexpected","indicators":[]}]}`, field: "category", providerField: "ability", code: "unknown_category", rowIndex: 0},
		{name: "duplicate category", data: `{"thscode":"600519.SH","report":"2026-2","abilities":[{"ability":"profitability","indicators":[]},{"ability":"profitability","indicators":[]}]}`, field: "category", providerField: "ability", code: "duplicate_category", rowIndex: 1},
		{name: "duplicate metric", data: `{"thscode":"600519.SH","report":"2026-2","abilities":[{"ability":"profitability","indicators":[{"index_id":"ROE","value":1},{"index_id":"roe","value":2}]}]}`, field: "metric_key", providerField: "index_id", code: "duplicate_metric_identity", rowIndex: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"code":0,"data":%s}`, tc.data)
			}))
			defer server.Close()
			reporter := validation.NewReporter(20)
			ctx := validation.WithReporter(context.Background(), reporter)
			_, err := NewHithinkConfigured(3*time.Second, server.URL, "unit-test-key").FetchFundamentals(ctx, "600519.SH", 2026, 2)
			if err == nil {
				t.Fatal("expected fail-fast validation error")
			}
			found := false
			for _, issue := range reporter.Snapshot().Issues {
				if issue.Stage != validation.StageValidate || issue.Field != tc.field || issue.ProviderField != tc.providerField || issue.Code != tc.code {
					continue
				}
				if tc.rowIndex < 0 && issue.RowIndex == nil {
					found = true
				}
				if tc.rowIndex >= 0 && issue.RowIndex != nil && *issue.RowIndex == tc.rowIndex {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected Reporter issue %s/%s/%s row=%d, got %+v", tc.field, tc.providerField, tc.code, tc.rowIndex, reporter.Snapshot().Issues)
			}
		})
	}
}
