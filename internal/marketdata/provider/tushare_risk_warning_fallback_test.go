package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

type fixedHistoricalRiskWarningProvider struct {
	name   string
	status model.RiskWarningStatus
	err    error
}

func (p fixedHistoricalRiskWarningProvider) Name() string { return p.name }
func (p fixedHistoricalRiskWarningProvider) HistoricalRiskWarningSourceVersion() string {
	return "fixture-risk-warning-v1"
}
func (p fixedHistoricalRiskWarningProvider) FetchHistoricalRiskWarningStatus(context.Context, string, string) (model.RiskWarningStatus, error) {
	return p.status, p.err
}

func TestTushareHistoricalRiskWarningFallsBackWhenStockSTPermissionDenied(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 40203, "msg": "permission denied", "data": nil})
	}))
	defer server.Close()
	client := NewTushareConfigured(2*time.Second, server.URL, "fixture-token")
	client.SetHistoricalRiskWarningFallbackProviders([]HistoricalRiskWarningProvider{
		fixedHistoricalRiskWarningProvider{name: "baostock", status: model.RiskWarningApplied},
	})
	status, source, version, err := client.fetchHistoricalRiskWarningStatusWithFallback(context.Background(), "600519.SH", "20261204")
	if err != nil {
		t.Fatalf("fetchHistoricalRiskWarningStatusWithFallback: %v", err)
	}
	if status != model.RiskWarningApplied || source != "baostock" || version != "fixture-risk-warning-v1" {
		t.Fatalf("unexpected fallback evidence: status=%q source=%q version=%q", status, source, version)
	}
}

func TestTushareHistoricalRiskWarningDoesNotAcceptUnknownFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 40203, "msg": "permission denied", "data": nil})
	}))
	defer server.Close()
	client := NewTushareConfigured(2*time.Second, server.URL, "fixture-token")
	client.SetHistoricalRiskWarningFallbackProviders([]HistoricalRiskWarningProvider{
		fixedHistoricalRiskWarningProvider{name: "baostock", status: model.RiskWarningUnknown},
	})
	if _, _, _, err := client.fetchHistoricalRiskWarningStatusWithFallback(context.Background(), "600519.SH", "20261204"); err == nil {
		t.Fatal("unknown fallback status must not be accepted")
	}
}
