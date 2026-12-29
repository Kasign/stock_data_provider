package contract

import "context"

const (
	DailyBarsBacktestPayloadKind          = "daily_bars_backtest"
	DailyBarsBacktestPayloadSchemaVersion = "3.0.0"
)

// DailyBarsBacktestDecimalEvidence 是跨模块传递的精确十进制来源证据。
type DailyBarsBacktestDecimalEvidence struct {
	EvidenceKind         string `json:"evidence_kind"`
	SourceToken          string `json:"source_token"`
	SourceFractionDigits *int   `json:"source_fraction_digits,omitempty"`
	ProtocolScale        *int   `json:"protocol_scale,omitempty"`
	UnitConversionFactor string `json:"unit_conversion_factor,omitempty"`
}

type DailyBarsBacktestCoverage struct {
	CalendarQualityStatus string   `json:"calendar_quality_status"`
	ExpectedTradingDays   int      `json:"expected_trading_days"`
	RequestedLimit        int      `json:"requested_limit"`
	MinimumRequiredBars   int      `json:"minimum_required_bars"`
	CoverageBasis         string   `json:"coverage_basis"`
	CoverageSufficient    bool     `json:"coverage_sufficient"`
	Warnings              []string `json:"warnings"`
}

type DailyBarsBacktestBar struct {
	TradeDate            string                            `json:"trade_date"`
	Open                 string                            `json:"open"`
	High                 string                            `json:"high"`
	Low                  string                            `json:"low"`
	Close                string                            `json:"close"`
	OpenEvidence         DailyBarsBacktestDecimalEvidence  `json:"open_evidence"`
	HighEvidence         DailyBarsBacktestDecimalEvidence  `json:"high_evidence"`
	LowEvidence          DailyBarsBacktestDecimalEvidence  `json:"low_evidence"`
	CloseEvidence        DailyBarsBacktestDecimalEvidence  `json:"close_evidence"`
	RawVolume            *string                           `json:"raw_volume,omitempty"`
	RawVolumeUnit        string                            `json:"raw_volume_unit,omitempty"`
	RawVolumeEvidence    *DailyBarsBacktestDecimalEvidence `json:"raw_volume_evidence,omitempty"`
	RawAmount            *string                           `json:"raw_amount,omitempty"`
	RawAmountUnit        string                            `json:"raw_amount_unit,omitempty"`
	RawAmountField       string                            `json:"raw_amount_field,omitempty"`
	RawAmountEvidence    *DailyBarsBacktestDecimalEvidence `json:"raw_amount_evidence,omitempty"`
	AmountCNY            *string                           `json:"amount_cny,omitempty"`
	AmountCNYEvidence    *DailyBarsBacktestDecimalEvidence `json:"amount_cny_evidence,omitempty"`
	VolumeUnit           string                            `json:"volume_unit,omitempty"`
	AmountUnit           string                            `json:"amount_unit,omitempty"`
	SourceRef            string                            `json:"source_ref"`
	SourceVersion        string                            `json:"source_version"`
	NormalizationVersion string                            `json:"normalization_version"`
	FetchedAt            *string                           `json:"fetched_at,omitempty"`
	NormalizedAt         *string                           `json:"normalized_at,omitempty"`
	RecordedAt           *string                           `json:"recorded_at,omitempty"`
	SystemObservedAt     *string                           `json:"system_observed_at,omitempty"`
	QualityStatus        string                            `json:"quality_status"`
	QualityReasons       []string                          `json:"quality_reasons"`
}

// DailyBarsBacktestPayload 是 Quant 的强类型消费 DTO，与 DATA-CTR-009 Schema 同步。
// DailyBarsBacktestExcludedBar 记录 Data 未纳入回测的日线及排除原因。
type DailyBarsBacktestExcludedBar struct {
	TradeDate string `json:"trade_date,omitempty"`
	SourceRef string `json:"source_ref,omitempty"`
	Reason    string `json:"reason"`
}

type DailyBarsBacktestWarmup struct {
	Status                     string                         `json:"status"`
	StartDate                  string                         `json:"start_date,omitempty"`
	EndDate                    string                         `json:"end_date,omitempty"`
	TradingCalendarRef         string                         `json:"trading_calendar_ref,omitempty"`
	CoverageTradingCalendarRef string                         `json:"coverage_trading_calendar_ref,omitempty"`
	CalendarQualityStatus      string                         `json:"calendar_quality_status"`
	CalendarQualityReasons     []string                       `json:"calendar_quality_reasons"`
	TradingDates               []string                       `json:"trading_dates"`
	CoverageEvidence           DailyBarsBacktestCoverage      `json:"coverage_evidence"`
	Sources                    []DailyBarsBacktestSource      `json:"sources"`
	Bars                       []DailyBarsBacktestBar         `json:"bars"`
	ExcludedBars               []DailyBarsBacktestExcludedBar `json:"excluded_bars"`
	Warnings                   []string                       `json:"warnings"`
}

type DailyBarsBacktestPayload struct {
	SchemaVersion      string                         `json:"schema_version"`
	PayloadKind        string                         `json:"payload_kind"`
	Symbol             string                         `json:"symbol"`
	Interval           string                         `json:"interval"`
	StartDate          string                         `json:"start_date"`
	EndDate            string                         `json:"end_date"`
	AdjustmentBasis    string                         `json:"adjustment_basis"`
	TradingCalendarRef string                         `json:"trading_calendar_ref"`
	QualityStatus      string                         `json:"quality_status"`
	Warnings           []string                       `json:"warnings"`
	CoverageEvidence   DailyBarsBacktestCoverage      `json:"coverage_evidence"`
	Bars               []DailyBarsBacktestBar         `json:"bars"`
	ExcludedBars       []DailyBarsBacktestExcludedBar `json:"excluded_bars"`
	Warmup             DailyBarsBacktestWarmup        `json:"warmup"`
}

// DailyBarsBacktestSnapshot 是 Quant 消费的完整日线输入契约。
// Data 已完成精度、PIT、授权和指纹验证；Server 只做类型映射，不重算行情值。
type DailyBarsBacktestSnapshot struct {
	SnapshotRef           string
	ManifestFingerprint   string
	ManifestSchemaVersion string
	PayloadSchemaVersion  string
	PayloadKind           string
	CallerRef             string
	PurposeCode           string
	Symbol                string
	StartDate             string
	EndDate               string
	AdjustmentBasis       string
	SystemAsOf            string
	Sources               []DailyBarsBacktestSource
	PayloadFingerprint    string
	Payload               DailyBarsBacktestPayload
}

type DailyBarsBacktestSource struct {
	SourceRef                string  `json:"source_ref"`
	SourceVersion            *string `json:"source_version,omitempty"`
	ProviderInterfaceVersion string  `json:"provider_interface_version"`
}

// DailyBarsBacktestSnapshotCreator 由 Root Server 的 Data Adapter 实现。
type DailyBarsBacktestSnapshotCreator interface {
	CreateDailyBarsBacktestSnapshot(context.Context, SnapshotCreateRequest) (SnapshotReferences, error)
}

// DailyBarsBacktestSnapshotReader 只能通过 Data 授权读取完整回测输入。
type DailyBarsBacktestSnapshotReader interface {
	ReadAuthorizedDailyBarsBacktestSnapshot(context.Context, string, string, string) (DailyBarsBacktestSnapshot, error)
}
