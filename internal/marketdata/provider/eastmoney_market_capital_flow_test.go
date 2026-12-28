package provider

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

type eastmoneyMarketCapitalFlowTestDoer struct {
	body string
	url  string
}

func (d *eastmoneyMarketCapitalFlowTestDoer) Do(request *http.Request) (*http.Response, error) {
	d.url = request.URL.String()
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(d.body)),
		Request:    request,
	}, nil
}

func TestFetchMarketCapitalFlowMapsEastmoneyMarketRows(t *testing.T) {
	doer := &eastmoneyMarketCapitalFlowTestDoer{
		body: `{"rc":0,"data":{"klines":[
			"2026-12-23,999,90,80,70,60,9,0.9,0.8,0.7,0.6,3450,1.5,11000,1.2",
			"2026-12-25,-200,-20,-40,-60,-80,-1,-0.1,-0.2,-0.3,-0.4,3350,-0.5,10900,-0.6",
			"2026-12-24,100,10,20,30,40,1,0.1,0.2,0.3,0.4,3400,1.2,11000,0.9"
		]}}`,
	}
	provider := NewEastmoney(time.Second, "", "https://push2his.example.test/api/qt/stock/kline/get").WithHTTPDoers(map[string]HTTPDoer{
		"https://push2his.example.test": doer,
	})

	got, err := provider.FetchMarketCapitalFlow(context.Background(), "2026-12-24", "2026-12-25")
	if err != nil {
		t.Fatalf("FetchMarketCapitalFlow() error = %v", err)
	}
	if got.Total != 2 || len(got.Items) != 2 || got.Items[0].TradeDate != "2026-12-24" || got.Items[1].TradeDate != "2026-12-25" {
		t.Fatalf("expected sorted rows within the requested date range, got %+v", got)
	}
	first := got.Items[0]
	if first.NetAmountCNY == nil || *first.NetAmountCNY != 100 ||
		first.SmallNetInflowCNY == nil || *first.SmallNetInflowCNY != 10 ||
		first.MediumNetInflowCNY == nil || *first.MediumNetInflowCNY != 20 ||
		first.LargeNetInflowCNY == nil || *first.LargeNetInflowCNY != 30 ||
		first.ExtraLargeNetInflowCNY == nil || *first.ExtraLargeNetInflowCNY != 40 ||
		first.CloseSH == nil || *first.CloseSH != 3400 ||
		first.ChangePercentSH == nil || *first.ChangePercentSH != 1.2 ||
		first.CloseSZ == nil || *first.CloseSZ != 11000 ||
		first.ChangePercentSZ == nil || *first.ChangePercentSZ != 0.9 {
		t.Fatalf("market capital-flow columns were not mapped correctly: %+v", first)
	}
	if got.Source != "eastmoney" || got.SourceVersion != eastmoneyMarketCapitalFlowVersion ||
		got.QualityStatus != model.QualityDegraded || got.FetchedAt.IsZero() {
		t.Fatalf("expected a timestamp-degraded Eastmoney snapshot, got %+v", got)
	}

	requestURL, err := url.Parse(doer.url)
	if err != nil {
		t.Fatal(err)
	}
	query := requestURL.Query()
	if requestURL.Path != "/api/qt/stock/fflow/daykline/get" ||
		query.Get("secid") != "1.000001" || query.Get("secid2") != "0.399001" ||
		query.Get("klt") != "101" || query.Get("lmt") != "0" {
		t.Fatalf("unexpected Eastmoney market-flow request: %s", doer.url)
	}
}

func TestFetchMarketCapitalFlowPreservesMissingValuesAsNil(t *testing.T) {
	doer := &eastmoneyMarketCapitalFlowTestDoer{
		body: `{"rc":0,"data":{"klines":["2026-12-25,100,-,20,30,40,1,-,0.2,0.3,0.4,3400,1.2,11000,0.9"]}}`,
	}
	provider := NewEastmoney(time.Second, "", "https://push2his.example.test/api/qt/stock/kline/get").WithHTTPDoers(map[string]HTTPDoer{
		"https://push2his.example.test": doer,
	})
	got, err := provider.FetchMarketCapitalFlow(context.Background(), "2026-12-25", "2026-12-25")
	if err != nil {
		t.Fatalf("FetchMarketCapitalFlow() error = %v", err)
	}
	item := got.Items[0]
	if item.NetAmountCNY == nil || *item.NetAmountCNY != 100 || item.SmallNetInflowCNY != nil || item.SmallNetInflowRatePercent != nil {
		t.Fatalf("missing source values must remain nil, not zero: %+v", item)
	}
	found := false
	for _, reason := range got.QualityReasons {
		if reason == "market_flow_field_missing_or_null" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing market-flow metrics should be explained, reasons=%v", got.QualityReasons)
	}
}

func TestFetchMarketCapitalFlowRejectsFutureEndDate(t *testing.T) {
	provider := NewEastmoney(time.Second, "", "https://push2his.example.test/api/qt/stock/kline/get")
	today := providerNowUTC().In(providerMarketLocation()).Format("2006-01-02")
	future := providerNowUTC().In(providerMarketLocation()).AddDate(0, 0, 1).Format("2006-01-02")
	_, err := provider.FetchMarketCapitalFlow(context.Background(), today, future)
	if err == nil {
		t.Fatal("future end date must be rejected")
	}
}

func TestFetchMarketCapitalFlowRejectsNonFiniteAmounts(t *testing.T) {
	for _, rawAmount := range []string{"NaN", "+Inf", "-Inf"} {
		doer := &eastmoneyMarketCapitalFlowTestDoer{
			body: `{"rc":0,"data":{"klines":["2026-12-25,` + rawAmount + `,10,20,30,40,1,0.1,0.2,0.3,0.4,3400,1.2,11000,0.9"]}}`,
		}
		provider := NewEastmoney(time.Second, "", "https://push2his.example.test/api/qt/stock/kline/get").WithHTTPDoers(map[string]HTTPDoer{
			"https://push2his.example.test": doer,
		})
		if _, err := provider.FetchMarketCapitalFlow(context.Background(), "2026-12-25", "2026-12-25"); err == nil {
			t.Errorf("non-finite market-flow amount %q must be rejected", rawAmount)
		}
	}
}
