package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
)

type securityTradingStatusTestProvider struct {
	name     string
	snapshot *model.SecurityTradingStatusSnapshot
	err      error
	calls    int
}

func (p *securityTradingStatusTestProvider) Name() string { return p.name }

func (p *securityTradingStatusTestProvider) FetchSecurityTradingStatus(context.Context, string, string) (*model.SecurityTradingStatusSnapshot, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	if p.snapshot == nil {
		return nil, errors.New("test status is nil")
	}
	out := *p.snapshot
	out.QualityReasons = append([]string(nil), p.snapshot.QualityReasons...)
	return &out, nil
}

var _ provider.SecurityTradingStatusProvider = (*securityTradingStatusTestProvider)(nil)

func validSecurityTradingStatusFixture(source string) *model.SecurityTradingStatusSnapshot {
	// Fixture 来源明确声明了交易日收盘后的可用时间；本地观察时间不参与历史准入。
	availableAt := time.Date(2026, 10, 22, 7, 0, 0, 0, time.UTC)
	return &model.SecurityTradingStatusSnapshot{
		Symbol: "600519.SH", TradeDate: "2026-10-22", AvailableAt: &availableAt,
		SecurityName: "*ST贵州", NameEffectiveFrom: "2026-10-20",
		RiskWarningStatus: model.RiskWarningApplied, DelistingStatus: model.DelistingStatusNormal,
		ListingDate: "2026-10-20", ListingTradingDayNumber: 3, ListingStatusKnown: true,
		IsTradingDay: true, TradingDayKnown: true,
		SuspensionStatus: model.SuspensionStatusIntraday, SuspensionTiming: "09:30-10:00", SuspensionType: "S",
		Source: source, SourceVersion: "fixture-v1", FetchedAt: time.Now().UTC(),
		QualityStatus: model.QualityValid,
	}
}

func TestSecurityTradingStatusAcceptsExactDateNameOnlyWithProvenance(t *testing.T) {
	snapshot := validSecurityTradingStatusFixture("baostock")
	snapshot.NameEffectiveFrom = ""
	snapshot.NameEffectiveTo = ""
	snapshot.SecurityNameSource = "baostock"
	snapshot.SecurityNameSourceVersion = "baostock-query-all-stock-name-v1"
	if err := validateSecurityTradingStatusSnapshot(snapshot.Symbol, snapshot.TradeDate, snapshot.Source, snapshot); err != nil {
		t.Fatalf("dated name snapshot with source provenance should be accepted: %v", err)
	}
	snapshot.SecurityNameSourceVersion = ""
	if err := validateSecurityTradingStatusSnapshot(snapshot.Symbol, snapshot.TradeDate, snapshot.Source, snapshot); err == nil {
		t.Fatal("dated name snapshot without source version must be rejected")
	}
}

func TestSecurityTradingStatusAcceptsVerifiedPreListingDate(t *testing.T) {
	snapshot := &model.SecurityTradingStatusSnapshot{
		Symbol: "600519.SH", TradeDate: "2026-10-19",
		RiskWarningStatus: model.RiskWarningUnknown, DelistingStatus: model.DelistingStatusUnknown,
		ListingDate: "2026-10-20", ListingTradingDayNumber: 0, ListingStatusKnown: true,
		IsTradingDay: true, TradingDayKnown: true, SuspensionStatus: model.SuspensionStatusUnknown,
		Source: "tushare", SourceVersion: "fixture-v1", FetchedAt: time.Now().UTC(),
		QualityStatus: model.QualityUnknown, QualityReasons: []string{"security_not_yet_listed_on_requested_date"},
	}
	if err := validateSecurityTradingStatusSnapshot(snapshot.Symbol, snapshot.TradeDate, snapshot.Source, snapshot); err != nil {
		t.Fatalf("verified pre-listing status should be accepted as explicit evidence: %v", err)
	}
	snapshot.ListingTradingDayNumber = 1
	if err := validateSecurityTradingStatusSnapshot(snapshot.Symbol, snapshot.TradeDate, snapshot.Source, snapshot); err == nil {
		t.Fatal("pre-listing status must not claim a positive listing trading-day number")
	}
}

func TestSecurityTradingStatusReturnsValidatedHistoricalEvidence(t *testing.T) {
	first := &securityTradingStatusTestProvider{name: "bad-source", snapshot: validSecurityTradingStatusFixture("different-source")}
	second := &securityTradingStatusTestProvider{name: "good-source", snapshot: validSecurityTradingStatusFixture("good-source")}
	svc := &DataService{securityTradingStatusProviders: []provider.SecurityTradingStatusProvider{first, second}}
	got, err := svc.SecurityTradingStatus(context.Background(), "600519.SH", "2026-10-22")
	if err != nil {
		t.Fatalf("SecurityTradingStatus: %v", err)
	}
	if got.Source != "good-source" || got.RiskWarningStatus != model.RiskWarningApplied ||
		got.SuspensionStatus != model.SuspensionStatusIntraday || got.ListingTradingDayNumber != 3 {
		t.Fatalf("unexpected status result: %+v", got)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("expected invalid provider to fall back to the next provider, calls=%d/%d", first.calls, second.calls)
	}
}

func TestSecurityTradingStatusKeepsUnknownEvidenceUnknown(t *testing.T) {
	snapshot := validSecurityTradingStatusFixture("unknown-source")
	snapshot.RiskWarningStatus = model.RiskWarningUnknown
	snapshot.DelistingStatus = model.DelistingStatusUnknown
	snapshot.SecurityName = ""
	snapshot.NameEffectiveFrom = ""
	snapshot.ListingStatusKnown = false
	snapshot.ListingTradingDayNumber = 0
	snapshot.SuspensionStatus = model.SuspensionStatusUnknown
	snapshot.QualityStatus = model.QualityUnknown
	p := &securityTradingStatusTestProvider{name: "unknown-source", snapshot: snapshot}
	svc := &DataService{securityTradingStatusProviders: []provider.SecurityTradingStatusProvider{p}}
	got, err := svc.SecurityTradingStatus(context.Background(), "600519.SH", "2026-10-22")
	if err != nil {
		t.Fatalf("incomplete evidence should remain an explicit result, got %v", err)
	}
	if got.RiskWarningStatus != model.RiskWarningUnknown || got.SuspensionStatus != model.SuspensionStatusUnknown ||
		got.QualityStatus != model.QualityUnknown {
		t.Fatalf("unknown inputs were promoted to normal/valid: %+v", got)
	}
}

func TestSecurityTradingStatusRejectsFutureDateAndMissingProvider(t *testing.T) {
	svc := &DataService{}
	_, err := svc.SecurityTradingStatus(context.Background(), "600519.SH", "2026-10-22")
	if err == nil || !strings.Contains(err.Error(), "no enabled") {
		t.Fatalf("missing provider should fail explicitly, got %v", err)
	}
	pastSnapshot := validSecurityTradingStatusFixture("future-date-provider")
	futureProvider := &securityTradingStatusTestProvider{name: "future-date-provider", snapshot: pastSnapshot}
	svc.SetSecurityTradingStatusProviders([]provider.SecurityTradingStatusProvider{futureProvider})
	futureDate := time.Now().In(marketLocation()).AddDate(0, 0, 1).Format("2006-01-02")
	_, err = svc.SecurityTradingStatus(context.Background(), "600519.SH", futureDate)
	if err == nil || !strings.Contains(err.Error(), "must not be in the future") {
		t.Fatalf("future date must be rejected before provider calls, got %v", err)
	}
	if futureProvider.calls != 0 {
		t.Fatalf("future date must not call provider, calls=%d", futureProvider.calls)
	}
}

func TestReusableHistoricalSecurityTradingStatusRequiresCompleteCoreFacts(t *testing.T) {
	now := time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)
	valid := validSecurityTradingStatusFixture("tushare")
	valid.FetchedAt = now.Add(-2 * time.Hour)
	valid.SystemObservedAt = nil
	got := reusableHistoricalSecurityTradingStatus([]model.SecurityTradingStatusSnapshot{*valid}, valid.Symbol, valid.TradeDate, now)
	if got == nil || got.Source != "tushare" {
		t.Fatalf("expected reusable historical revision, got %+v", got)
	}
	if got == valid {
		t.Fatal("cached revision must be returned as a defensive copy")
	}

	missingRisk := *valid
	missingRisk.RiskWarningStatus = model.RiskWarningUnknown
	missingRisk.SecurityName = ""
	missingRisk.NameEffectiveFrom = ""
	missingRisk.QualityStatus = model.QualityDegraded
	if got := reusableHistoricalSecurityTradingStatus([]model.SecurityTradingStatusSnapshot{missingRisk}, valid.Symbol, valid.TradeDate, now); got != nil {
		t.Fatal("revision without risk-warning evidence must be refreshed")
	}

	missingSuspension := *valid
	missingSuspension.SuspensionStatus = model.SuspensionStatusUnknown
	missingSuspension.QualityStatus = model.QualityDegraded
	if got := reusableHistoricalSecurityTradingStatus([]model.SecurityTradingStatusSnapshot{missingSuspension}, valid.Symbol, valid.TradeDate, now); got != nil {
		t.Fatal("revision without suspension evidence must be refreshed")
	}

	futureObservation := *valid
	futureObservedAt := now.Add(time.Second)
	futureObservation.SystemObservedAt = &futureObservedAt
	if got := reusableHistoricalSecurityTradingStatus([]model.SecurityTradingStatusSnapshot{futureObservation}, valid.Symbol, valid.TradeDate, now); got == nil {
		t.Fatal("future local observation time must not block a revision with verified source availability")
	}

	futureAvailability := *valid
	futureAvailableAt := now.Add(time.Second)
	futureAvailability.AvailableAt = &futureAvailableAt
	if got := reusableHistoricalSecurityTradingStatus([]model.SecurityTradingStatusSnapshot{futureAvailability}, valid.Symbol, valid.TradeDate, now); got != nil {
		t.Fatal("source availability after now must not be reused")
	}

	unknownAvailability := *valid
	unknownAvailability.AvailableAt = nil
	if got := reusableHistoricalSecurityTradingStatus([]model.SecurityTradingStatusSnapshot{unknownAvailability}, valid.Symbol, valid.TradeDate, now); got != nil {
		t.Fatal("revision without verified source availability must not be reused")
	}
}
