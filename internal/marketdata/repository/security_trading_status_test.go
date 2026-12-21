package repository

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func TestSecurityTradingStatusRevisionHashIgnoresObservationTimestamps(t *testing.T) {
	fetchedAt := time.Date(2026, 10, 28, 2, 0, 0, 0, time.UTC)
	observedAt := time.Date(2026, 10, 28, 2, 0, 2, 0, time.UTC)
	snapshot := model.SecurityTradingStatusSnapshot{
		Symbol: "600519.SH", TradeDate: "2026-10-27",
		SecurityName: "贵州茅台", NameEffectiveFrom: "2001-08-27",
		RiskWarningStatus: model.RiskWarningNormal, DelistingStatus: model.DelistingStatusNormal,
		ListingDate: "2001-08-27", ListingTradingDayNumber: 6000, ListingStatusKnown: true,
		IsTradingDay: true, TradingDayKnown: true, SuspensionStatus: model.SuspensionStatusNoEvent,
		Source: "tushare", SourceVersion: "tushare-namechange-suspend-d-trade-cal-v1",
		FetchedAt: fetchedAt, SystemObservedAt: &observedAt, QualityStatus: model.QualityValid,
	}
	first, err := securityTradingStatusRevisionHash(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.FetchedAt = fetchedAt.Add(5 * time.Minute)
	laterObserved := observedAt.Add(5 * time.Minute)
	snapshot.SystemObservedAt = &laterObserved
	second, err := securityTradingStatusRevisionHash(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("fetch/record timestamps alone must not create a new content revision")
	}
	snapshot.SuspensionStatus = model.SuspensionStatusSuspended
	third, err := securityTradingStatusRevisionHash(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if first == third {
		t.Fatal("changed suspension evidence must create a new content revision")
	}
	snapshot.QualityDiagnostics = []model.SecurityTradingStatusQualityDiagnostic{{
		Fact: "historical_security_name", Detail: "tushare permission denied; baostock timeout",
	}}
	fourth, err := securityTradingStatusRevisionHash(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if third == fourth {
		t.Fatal("changed provider failure diagnostics must create a new content revision")
	}
	publicJSON, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(publicJSON), "quality_diagnostics") {
		t.Fatalf("internal quality diagnostics must not be part of the public snapshot JSON: %s", publicJSON)
	}
	encoded, err := marshalSecurityTradingStatusRevisionMetadata(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := unmarshalSecurityTradingStatusRevisionMetadata(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.QualityDiagnostics) != 1 || decoded.QualityDiagnostics[0].Detail != snapshot.QualityDiagnostics[0].Detail {
		t.Fatalf("quality diagnostics were not retained by repository metadata JSON: %+v", decoded.QualityDiagnostics)
	}
}
