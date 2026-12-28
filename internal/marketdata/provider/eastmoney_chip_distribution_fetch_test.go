package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type chipQueryEastmoneyHTTPDoer struct {
	body string
	url  string
}

func (d *chipQueryEastmoneyHTTPDoer) Do(request *http.Request) (*http.Response, error) {
	d.url = request.URL.String()
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(d.body)),
		Request:    request,
	}, nil
}

func TestFetchChipDistributionUsesForwardAdjustedDailyBars(t *testing.T) {
	doer := &chipQueryEastmoneyHTTPDoer{
		body: `{"rc":0,"data":{"code":"600519","klines":["2026-12-25,10,11,12,9,100,1000,30,1,0.1,5"]}}`,
	}
	provider := NewEastmoney(time.Second, "", "https://push2his.example.test/api/kline").WithHTTPDoers(map[string]HTTPDoer{
		"https://push2his.example.test": doer,
	})

	result, err := provider.FetchChipDistribution(context.Background(), "600519.SH")
	if err != nil {
		t.Fatalf("FetchChipDistribution() error = %v", err)
	}
	requestURL, err := http.NewRequest(http.MethodGet, doer.url, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 前复权把历史价格换算到当前价格基准，避免除权除息前后的筹码成本混在不同坐标系。
	if got := requestURL.URL.Query().Get("fqt"); got != "1" {
		t.Fatalf("chip distribution daily bars fqt = %q, want forward-adjusted fqt=1", got)
	}
	if got, want := requestURL.URL.Query().Get("end"), providerMarketDate(providerNowUTC()); got != want {
		t.Fatalf("chip distribution end date = %q, want A-share market date %q", got, want)
	}
	if result == nil || result.SourceVersion != "eastmoney-cyq-go-v3" || result.AverageCost <= 0 {
		t.Fatalf("expected a calculated chip snapshot, got %+v", result)
	}
}


func TestProviderMarketDateUsesAshareMarketTimezone(t *testing.T) {
	// UTC 已进入次日，但中国市场仍按东八区日历日期请求行情。
	utc := time.Date(2026, 1, 1, 16, 30, 0, 0, time.UTC)
	if got := providerMarketDate(utc); got != "20260102" {
		t.Fatalf("providerMarketDate() = %q, want A-share market date 20260102", got)
	}
}
