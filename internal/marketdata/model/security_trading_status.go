package model

import "time"

type DelistingStatus string

const (
	DelistingStatusUnknown         DelistingStatus = "unknown"
	DelistingStatusNormal          DelistingStatus = "normal"
	DelistingStatusDelistingRisk   DelistingStatus = "delisting_risk"
	DelistingStatusDelistingPeriod DelistingStatus = "delisting_period"
)

type SuspensionStatus string

const (
	SuspensionStatusUnknown       SuspensionStatus = "unknown"
	SuspensionStatusNotTradingDay SuspensionStatus = "not_trading_day"
	SuspensionStatusNoEvent       SuspensionStatus = "no_suspension_event"
	SuspensionStatusSuspended     SuspensionStatus = "suspended"
	SuspensionStatusIntraday      SuspensionStatus = "intraday_suspension"
	SuspensionStatusResumed       SuspensionStatus = "resumed"
)

// SecurityTradingStatusQualityDiagnostic preserves the reason a required historical fact could not be verified.
type SecurityTradingStatusQualityDiagnostic struct {
	Fact   string `json:"fact"`
	Detail string `json:"detail"`
}

// AvailableAt 只有在来源明确给出完整交易状态快照的业务可用时间时才能填写，不能由 TradeDate/FetchedAt/SystemObservedAt 推导。
// SecurityTradingStatusSnapshot records exchange-calendar, effective-name and suspension evidence
// for a specific symbol/date. Unknown fields are deliberately separate from normal status.
type SecurityTradingStatusSnapshot struct {
	Symbol                    string                                   `json:"symbol"`
	TradeDate                 string                                   `json:"trade_date"`
	SecurityName              string                                   `json:"security_name,omitempty"`
	NameEffectiveFrom         string                                   `json:"name_effective_from,omitempty"`
	NameEffectiveTo           string                                   `json:"name_effective_to,omitempty"`
	SecurityNameSource        string                                   `json:"security_name_source,omitempty"`
	SecurityNameSourceVersion string                                   `json:"security_name_source_version,omitempty"`
	RiskWarningStatus         RiskWarningStatus                        `json:"risk_warning_status"`
	RiskWarningSource         string                                   `json:"risk_warning_source,omitempty"`
	RiskWarningSourceVersion  string                                   `json:"risk_warning_source_version,omitempty"`
	DelistingStatus           DelistingStatus                          `json:"delisting_status"`
	ListingDate               string                                   `json:"listing_date,omitempty"`
	ListingDateSource         string                                   `json:"listing_date_source,omitempty"`
	ListingDateSourceVersion  string                                   `json:"listing_date_source_version,omitempty"`
	ListingTradingDayNumber   int                                      `json:"listing_trading_day_number,omitempty"`
	ListingStatusKnown        bool                                     `json:"listing_status_known"`
	IsTradingDay              bool                                     `json:"is_trading_day"`
	TradingDayKnown           bool                                     `json:"trading_day_known"`
	SuspensionStatus          SuspensionStatus                         `json:"suspension_status"`
	SuspensionSource          string                                   `json:"suspension_source,omitempty"`
	SuspensionSourceVersion   string                                   `json:"suspension_source_version,omitempty"`
	SuspensionTiming          string                                   `json:"suspension_timing,omitempty"`
	SuspensionType            string                                   `json:"suspension_type,omitempty"`
	Source                    string                                   `json:"source"`
	SourceVersion             string                                   `json:"source_version"`
	AvailableAt               *time.Time                               `json:"available_at,omitempty"`
	FetchedAt                 time.Time                                `json:"fetched_at"`
	SystemObservedAt          *time.Time                               `json:"system_observed_at,omitempty"`
	RecordedAt                *time.Time                               `json:"recorded_at,omitempty"`
	QualityStatus             QualityStatus                            `json:"quality_status"`
	QualityReasons            []string                                 `json:"quality_reasons,omitempty"`
	QualityDiagnostics        []SecurityTradingStatusQualityDiagnostic `json:"-"`
}
