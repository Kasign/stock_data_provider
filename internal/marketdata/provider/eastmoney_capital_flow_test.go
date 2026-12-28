package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

func TestEastmoneyCapitalFlowRetainsTwentyObservationsAndAggregatesLatestTen(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*60*60)
	}
	today := time.Now().In(loc)
	rows := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		date := today.AddDate(0, 0, -i).Format("2006-01-02")
		rows = append(rows, fmt.Sprintf("%s,%d", date, 20-i))
	}
	encodedRows, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("encode fixture rows: %v", err)
	}
	body := fmt.Sprintf(`{"rc":0,"data":{"code":"600519","klines":%s}}`, encodedRows)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("lmt") != "20" {
			t.Errorf("expected 20 observations, got lmt=%s", r.URL.Query().Get("lmt"))
		}
		if r.URL.Query().Get("fields2") != "f51,f52" {
			t.Errorf("unexpected fields2: %s", r.URL.Query().Get("fields2"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	p := NewEastmoney(time.Second, "", "").WithCapitalFlowURL(server.URL)
	got, err := p.FetchCapitalFlow(context.Background(), "600519.SH")
	if err != nil {
		t.Fatalf("FetchCapitalFlow returned error: %v", err)
	}
	if got.ProviderDate != today.Format("2006-01-02") || got.Observations != 20 || len(got.History) != 20 {
		t.Fatalf("unexpected date/observations/history: date=%s observations=%d history=%d", got.ProviderDate, got.Observations, len(got.History))
	}
	if got.History[0].TradeDate != got.ProviderDate || got.History[0].MainNetInflow == nil || *got.History[0].MainNetInflow != 20 ||
		got.History[19].TradeDate != today.AddDate(0, 0, -19).Format("2006-01-02") {
		t.Fatalf("unexpected capital-flow history: %+v", got.History)
	}
	if got.MainNetInflow == nil || *got.MainNetInflow != 20 {
		t.Fatalf("unexpected latest main net inflow: %#v", got.MainNetInflow)
	}
	if got.Inflow5D == nil || *got.Inflow5D != 90 {
		t.Fatalf("unexpected 5-day sum: %#v", got.Inflow5D)
	}
	if got.Inflow10D == nil || *got.Inflow10D != 155 {
		t.Fatalf("unexpected 10-day sum: %#v", got.Inflow10D)
	}
	if got.QualityStatus != "degraded" {
		t.Fatalf("capital-flow quality must remain degraded, got %q", got.QualityStatus)
	}
}

func TestEastmoneyCapitalFlowRejectsSymbolMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rc":0,"data":{"code":"000001","klines":["2026-10-26,100"]}}`))
	}))
	defer server.Close()

	p := NewEastmoney(time.Second, "", "").WithCapitalFlowURL(server.URL)
	_, err := p.FetchCapitalFlow(context.Background(), "600519.SH")
	if err == nil || !strings.Contains(err.Error(), "symbol mismatch") {
		t.Fatalf("expected symbol mismatch, got %v", err)
	}
}

func TestEastmoneyCapitalFlowRejectsMissingSecurityIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rc":0,"data":{"klines":["2026-10-26,100"]}}`))
	}))
	defer server.Close()

	p := NewEastmoney(time.Second, "", "").WithCapitalFlowURL(server.URL)
	_, err := p.FetchCapitalFlow(context.Background(), "600519.SH")
	if err == nil || !strings.Contains(err.Error(), "missing security code") {
		t.Fatalf("missing returned security identity must be rejected, got %v", err)
	}
}

func TestEastmoneyCapitalFlowRejectsMalformedSecurityIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rc":0,"data":{"code":"60051","klines":["2026-10-26,100"]}}`))
	}))
	defer server.Close()

	p := NewEastmoney(time.Second, "", "").WithCapitalFlowURL(server.URL)
	_, err := p.FetchCapitalFlow(context.Background(), "600519.SH")
	if err == nil || !strings.Contains(err.Error(), "invalid security code") {
		t.Fatalf("malformed returned security identity must be rejected, got %v", err)
	}
}

func TestEastmoneyCapitalFlowReportsFieldAndRowParseIssue(t *testing.T) {
	cases := []struct {
		name, row, wantField, wantProviderField, wantCode string
	}{
		{name: "invalid date", row: "bad-date,100", wantField: "trade_date", wantProviderField: "f51", wantCode: "invalid_date"},
		{name: "invalid amount", row: "2026-10-26,not-a-number", wantField: "main_net_inflow", wantProviderField: "f52", wantCode: "invalid_number"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"rc":0,"data":{"code":"600519","klines":[%q]}}`, tc.row)
			}))
			defer server.Close()
			ctx := validation.WithReporter(context.Background(), validation.NewReporter(10))
			_, err := NewEastmoney(time.Second, "", "").WithCapitalFlowURL(server.URL).FetchCapitalFlow(ctx, "600519.SH")
			if err == nil {
				t.Fatal("malformed source row must retain fail-fast behavior")
			}
			report := validation.ReporterFromContext(ctx).Snapshot()
			if report.TotalCount != 1 || len(report.Issues) != 1 {
				t.Fatalf("expected one parse issue, got %+v", report)
			}
			issue := report.Issues[0]
			if issue.Stage != validation.StageParse || issue.RowIndex == nil || *issue.RowIndex != 0 ||
				issue.Field != tc.wantField || issue.ProviderField != tc.wantProviderField || issue.Code != tc.wantCode {
				t.Fatalf("unexpected parse issue: %+v", issue)
			}
		})
	}
}

func TestEastmoneyCapitalFlowReportsDegradedSnapshotAndIncompleteWindows(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rc":0,"data":{"code":"600519","klines":["2026-10-26,-","2026-10-25,100"]}}`))
	}))
	defer server.Close()
	reporter := validation.NewReporter(10)
	ctx := validation.WithReporter(context.Background(), reporter)
	_, err := NewEastmoney(time.Second, "", "").WithCapitalFlowURL(server.URL).FetchCapitalFlow(ctx, "600519.SH")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{
		"provider_time": false, "main_net_inflow": false, "inflow_5d": false, "inflow_10d": false,
	}
	for _, issue := range reporter.Snapshot().Issues {
		if _, ok := found[issue.Field]; ok && issue.Stage == validation.StageValidate && issue.Severity == validation.SeverityWarning {
			found[issue.Field] = true
		}
	}
	for field, ok := range found {
		if !ok {
			t.Errorf("missing degraded capital-flow evidence for %s: %+v", field, reporter.Snapshot().Issues)
		}
	}
}

func TestEastmoneyCapitalFlowReportsResponseRejections(t *testing.T) {
	cases := []struct {
		name, body, wantCode string
	}{
		{name: "provider error", body: `{"rc":1,"data":{"code":"600519","klines":["2026-10-26,100"]}}`, wantCode: "provider_error"},
		{name: "missing data", body: `{"rc":0}`, wantCode: "missing_data"},
		{name: "empty klines", body: `{"rc":0,"data":{"code":"600519","klines":[]}}`, wantCode: "empty_result"},
		{name: "missing identity", body: `{"rc":0,"data":{"klines":["2026-10-26,100"]}}`, wantCode: "missing_requested_identity"},
		{name: "invalid identity", body: `{"rc":0,"data":{"code":"60051","klines":["2026-10-26,100"]}}`, wantCode: "invalid_symbol"},
		{name: "identity mismatch", body: `{"rc":0,"data":{"code":"000001","klines":["2026-10-26,100"]}}`, wantCode: "symbol_mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			reporter := validation.NewReporter(10)
			ctx := validation.WithReporter(context.Background(), reporter)
			_, err := NewEastmoney(time.Second, "", "").WithCapitalFlowURL(server.URL).FetchCapitalFlow(ctx, "600519.SH")
			if err == nil {
				t.Fatal("expected rejection")
			}
			for _, issue := range reporter.Snapshot().Issues {
				if issue.Code != tc.wantCode {
					continue
				}
				if issue.Stage != validation.StageParse || issue.Severity != validation.SeverityError || issue.RowIndex != nil {
					t.Fatalf("response-level issue must be Parse/Error without row index: %+v", issue)
				}
				return
			}
			t.Fatalf("missing Reporter code %q: %+v", tc.wantCode, reporter.Snapshot().Issues)
		})
	}
}

func TestEastmoneyCapitalFlowReportsMalformedJSONRequestFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{"))
	}))
	defer server.Close()
	reporter := validation.NewReporter(10)
	ctx := validation.WithReporter(context.Background(), reporter)
	_, err := NewEastmoney(time.Second, "", "").WithCapitalFlowURL(server.URL).FetchCapitalFlow(ctx, "600519.SH")
	if err == nil {
		t.Fatal("invalid JSON must be rejected")
	}
	for _, issue := range reporter.Snapshot().Issues {
		if issue.Code == "request_error" && issue.Stage == validation.StageParse && issue.RowIndex == nil {
			return
		}
	}
	t.Fatalf("missing request-level Reporter evidence: %+v", reporter.Snapshot().Issues)
}
