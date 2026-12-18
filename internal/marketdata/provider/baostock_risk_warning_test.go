package provider

import (
	"context"
	"testing"

	"example.com/stock-analysis-flow/internal/marketdata/baostock"
	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func TestBaostockHistoricalRiskWarningUsesExactDateIsST(t *testing.T) {
	for _, tc := range []struct {
		name string
		isST string
		want model.RiskWarningStatus
	}{
		{name: "normal", isST: "0", want: model.RiskWarningNormal},
		{name: "risk warning", isST: "1", want: model.RiskWarningApplied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
				Date: "2026-12-04", Code: "sh.600519", IsST: tc.isST,
			}}}
			got, err := NewBaostock(client).FetchHistoricalRiskWarningStatus(context.Background(), "600519.SH", "2026-12-04")
			if err != nil {
				t.Fatalf("FetchHistoricalRiskWarningStatus: %v", err)
			}
			if got != tc.want {
				t.Fatalf("status = %q, want %q", got, tc.want)
			}
			if client.gotStart != "2026-12-04" || client.gotEnd != "2026-12-04" || client.gotAdjust != "3" {
				t.Fatalf("unexpected BaoStock query: %+v", client)
			}
		})
	}
}

func TestBaostockHistoricalRiskWarningRejectsUnknownIsST(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-12-04", Code: "sh.600519", IsST: "",
	}}}
	if _, err := NewBaostock(client).FetchHistoricalRiskWarningStatus(context.Background(), "600519.SH", "2026-12-04"); err == nil {
		t.Fatal("missing isST must not be treated as normal")
	}
}

func TestBaostockHistoricalRiskWarningRejectsWrongDate(t *testing.T) {
	client := &fakeBaostockClient{rows: []baostock.DailyKLine{{
		Date: "2026-12-03", Code: "sh.600519", IsST: "0",
	}}}
	if _, err := NewBaostock(client).FetchHistoricalRiskWarningStatus(context.Background(), "600519.SH", "2026-12-04"); err == nil {
		t.Fatal("wrong-date isST must be rejected")
	}
}
