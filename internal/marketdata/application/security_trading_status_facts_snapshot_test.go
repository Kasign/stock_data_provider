package application

import (
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
)

func validTradingStatusRecord() *model.SecurityTradingStatusSnapshot {
	return &model.SecurityTradingStatusSnapshot{
		Symbol:             "600519.SH",
		TradeDate:          "2026-11-25",
		RiskWarningStatus:  model.RiskWarningNormal,
		DelistingStatus:    model.DelistingStatusNormal,
		ListingDate:        "2001-08-27",
		ListingStatusKnown: true,
		IsTradingDay:       true,
		TradingDayKnown:    true,
		SuspensionStatus:   model.SuspensionStatusNoEvent,
		Source:             "tushare",
		SourceVersion:      "tushare-status-v1",
		AvailableAt:        utcPointer(time.Date(2026, 11, 25, 8, 59, 0, 0, time.UTC)),
		FetchedAt:          time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC),
		AvailableAt:        utcPointer(time.Date(2026, 11, 25, 8, 59, 0, 0, time.UTC)),
		SystemObservedAt:   utcPointer(time.Date(2026, 11, 25, 9, 0, 5, 0, time.UTC)),
		QualityStatus:      model.QualityValid,
	}
}

func utcPointer(value time.Time) *time.Time { return &value }

func TestBuildTradingStatusFactsPayloadMapsAllAvailableFacts(t *testing.T) {
	payload, err := buildTradingStatusFactsPayload(validTradingStatusRecord(), "600519.SH", "2026-11-25")
	if err != nil {
		t.Fatalf("buildTradingStatusFactsPayload() error = %v", err)
	}
	if payload.QualityStatus != app.QualityValid || len(payload.Facts) != 5 {
		t.Fatalf("unexpected payload quality/facts: %+v", payload)
	}
	wantKeys := []string{"risk_warning_status", "suspension_status", "delisting_status", "listing_date", "is_trading_day"}
	wantValues := []string{"normal", "no_suspension_event", "normal", "2001-08-27", "true"}
	for index, fact := range payload.Facts {
		if fact.Key != wantKeys[index] || fact.Availability != app.TradingFactAvailable || fact.Value != wantValues[index] {
			t.Fatalf("fact %d = %+v, want key=%q value=%q", index, fact, wantKeys[index], wantValues[index])
		}
	}
}

func TestBuildTradingStatusFactsPayloadMarksUnknownEnumsAsUnavailable(t *testing.T) {
	record := validTradingStatusRecord()
	record.RiskWarningStatus = model.RiskWarningUnknown
	record.SuspensionStatus = model.SuspensionStatusUnknown
	record.DelistingStatus = model.DelistingStatusUnknown
	record.ListingStatusKnown = false
	record.ListingDate = ""
	record.TradingDayKnown = false

	payload, err := buildTradingStatusFactsPayload(record, "600519.SH", "2026-11-25")
	if err != nil {
		t.Fatalf("buildTradingStatusFactsPayload() error = %v", err)
	}
	if payload.QualityStatus != app.QualityDegraded {
		t.Fatalf("quality_status = %q, want degraded", payload.QualityStatus)
	}
	wantReasons := []string{
		"risk_warning_status_unknown", "suspension_status_unknown", "delisting_status_unknown",
		"listing_status_unknown", "trading_day_unknown",
	}
	for index, fact := range payload.Facts {
		if fact.Availability != app.TradingFactUnavailable || fact.UnavailableReason != wantReasons[index] || fact.Value != "" {
			t.Fatalf("fact %d = %+v, want unavailable with reason %q", index, fact, wantReasons[index])
		}
	}
	if err := payload.Validate(); err != nil {
		t.Fatalf("derived payload must satisfy its own validator: %v", err)
	}
}

func TestBuildTradingStatusFactsPayloadKeepsNonTradingDayAvailable(t *testing.T) {
	record := validTradingStatusRecord()
	record.IsTradingDay = false
	payload, err := buildTradingStatusFactsPayload(record, "600519.SH", "2026-11-25")
	if err != nil {
		t.Fatalf("buildTradingStatusFactsPayload() error = %v", err)
	}
	last := payload.Facts[4]
	// "不是交易日"是已核验的事实，不是缺失：写成 unavailable 会让下游误以为没查过。
	if last.Availability != app.TradingFactAvailable || last.Value != "false" {
		t.Fatalf("is_trading_day = %+v, want available/false", last)
	}
	if payload.QualityStatus != app.QualityValid {
		t.Fatalf("quality_status = %q, want valid", payload.QualityStatus)
	}
}

func TestBuildTradingStatusFactsPayloadRejectsUnusableRecords(t *testing.T) {
	for name, mutate := range map[string]func(*model.SecurityTradingStatusSnapshot){
		"invalid quality":     func(record *model.SecurityTradingStatusSnapshot) { record.QualityStatus = model.QualityInvalid },
		"missing source":      func(record *model.SecurityTradingStatusSnapshot) { record.Source = "" },
		"symbol mismatch":     func(record *model.SecurityTradingStatusSnapshot) { record.Symbol = "000001.SZ" },
		"trade date mismatch": func(record *model.SecurityTradingStatusSnapshot) { record.TradeDate = "2026-11-24" },
	} {
		t.Run(name, func(t *testing.T) {
			record := validTradingStatusRecord()
			mutate(record)
			if _, err := buildTradingStatusFactsPayload(record, "600519.SH", "2026-11-25"); err == nil {
				t.Fatal("buildTradingStatusFactsPayload() accepted an unusable source record")
			}
		})
	}
	if _, err := buildTradingStatusFactsPayload(nil, "600519.SH", "2026-11-25"); err == nil {
		t.Fatal("buildTradingStatusFactsPayload() accepted a nil record")
	}
}

func TestBuildTradingStatusFactsPayloadPreservesKnownFactsFromUnknownRecord(t *testing.T) {
	record := validTradingStatusRecord()
	record.QualityStatus = model.QualityUnknown
	record.SuspensionStatus = model.SuspensionStatusUnknown
	record.DelistingStatus = model.DelistingStatusUnknown

	payload, err := buildTradingStatusFactsPayload(record, "600519.SH", "2026-11-25")
	if err != nil {
		t.Fatalf("buildTradingStatusFactsPayload() error = %v", err)
	}
	if payload.QualityStatus != app.QualityDegraded {
		t.Fatalf("quality_status = %q, want degraded", payload.QualityStatus)
	}
	if payload.Facts[0].Availability != app.TradingFactAvailable || payload.Facts[0].Value != "normal" {
		t.Fatalf("risk-warning fact lost despite known source value: %+v", payload.Facts[0])
	}
	if payload.Facts[1].Availability != app.TradingFactUnavailable ||
		payload.Facts[1].UnavailableReason != "suspension_status_unknown" {
		t.Fatalf("suspension fact = %+v, want unavailable", payload.Facts[1])
	}
	if payload.Facts[2].Availability != app.TradingFactUnavailable ||
		payload.Facts[2].UnavailableReason != "delisting_status_unknown" {
		t.Fatalf("delisting fact = %+v, want unavailable", payload.Facts[2])
	}
	if payload.Facts[3].Availability != app.TradingFactAvailable ||
		payload.Facts[4].Availability != app.TradingFactAvailable {
		t.Fatalf("known listing/trading-day facts were not preserved: %+v", payload.Facts[3:])
	}
	if err := payload.Validate(); err != nil {
		t.Fatalf("derived payload must satisfy its own validator: %v", err)
	}
}

// Data 判定为 degraded/unknown、但五项事实恰好齐全时不得输出 valid。
func TestBuildTradingStatusFactsPayloadRejectsNonValidRecordWithCompleteFacts(t *testing.T) {
	for _, quality := range []model.QualityStatus{model.QualityDegraded, model.QualityUnknown} {
		t.Run(string(quality), func(t *testing.T) {
			record := validTradingStatusRecord()
			record.QualityStatus = quality
			if _, err := buildTradingStatusFactsPayload(record, "600519.SH", "2026-11-25"); err == nil {
				t.Fatalf("%s record with complete facts was upgraded to a valid payload", quality)
			}
		})
	}
}

func TestBuildTradingStatusFactsPayloadNeverDerivesPriceLimitOrTradableVolume(t *testing.T) {
	payload, err := buildTradingStatusFactsPayload(validTradingStatusRecord(), "600519.SH", "2026-11-25")
	if err != nil {
		t.Fatalf("buildTradingStatusFactsPayload() error = %v", err)
	}
	for _, fact := range payload.Facts {
		if fact.Key == "price_limit" || fact.Key == "tradable_volume" {
			t.Fatalf("payload must not carry derived fact %q", fact.Key)
		}
	}
}

func TestTradingStatusFactsSourcesKeepOnlyRecordedSource(t *testing.T) {
	record := validTradingStatusRecord()
	record.SourceVersion = ""
	sources := tradingStatusFactsSources(record)
	if len(sources) != 1 || sources[0].SourceRef != "tushare" || sources[0].SourceVersion != nil {
		t.Fatalf("sources = %+v, want source ref without invented version", sources)
	}
}

func TestTradingStatusFactsSourcesIncludeIndependentListingDateProvider(t *testing.T) {
	record := validTradingStatusRecord()
	record.ListingDateSource = "eastmoney"
	record.ListingDateSourceVersion = "eastmoney-stock-basic-v1"
	record.RiskWarningSource = "baostock"
	record.RiskWarningSourceVersion = "baostock-daily-isST-v1"
	record.SecurityNameSource = "baostock"
	record.SuspensionSource = "baostock"
	record.SuspensionSourceVersion = "baostock-daily-tradestatus-v1"
	record.SecurityNameSourceVersion = "baostock-query-all-stock-name-v1"

	sources := tradingStatusFactsSources(record)
	if len(sources) != 5 {
		t.Fatalf("sources = %+v, want trading-status, listing-date, risk-warning, suspension and security-name providers", sources)
	}
	if sources[0].SourceRef != "tushare" || sources[1].SourceRef != "eastmoney" ||
		sources[2].SourceRef != "baostock" || sources[3].SourceRef != "baostock" || sources[4].SourceRef != "baostock" {
		t.Fatalf("source order = %+v, want tushare, eastmoney, then three BaoStock capability versions", sources)
	}
	if sources[1].SourceVersion == nil || *sources[1].SourceVersion != "eastmoney-stock-basic-v1" {
		t.Fatalf("listing-date provider version was not retained: %+v", sources[1])
	}
	if sources[2].SourceVersion == nil || *sources[2].SourceVersion != "baostock-daily-isST-v1" {
		t.Fatalf("risk-warning provider version was not retained: %+v", sources[2])
	}
	if sources[3].SourceVersion == nil || *sources[3].SourceVersion != "baostock-daily-tradestatus-v1" {
		t.Fatalf("suspension provider version was not retained: %+v", sources[3])
	}
	if sources[4].SourceVersion == nil || *sources[4].SourceVersion != "baostock-query-all-stock-name-v1" {
		t.Fatalf("security-name provider version was not retained: %+v", sources[4])
	}
}
