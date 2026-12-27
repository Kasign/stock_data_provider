// Package app 定义 Market Data 对其他模块公开的 Application Port。
// 该包不暴露 Provider、Repository、Cache 或 HTTP 传输类型。
package app

import (
	"context"
	"time"
)

// AdjustmentBasis 表示返回行情或日线数据的复权口径。
type AdjustmentBasis string

const (
	AdjustmentNone     AdjustmentBasis = "none"
	AdjustmentForward  AdjustmentBasis = "forward_adjusted"
	AdjustmentBackward AdjustmentBasis = "backward_adjusted"
	AdjustmentUnknown  AdjustmentBasis = "unknown"
)

// QualityStatus 表示由 Data 负责判定的数据质量状态。
type QualityStatus string

const (
	QualityValid    QualityStatus = "valid"
	QualityDegraded QualityStatus = "degraded"
	QualityStale    QualityStatus = "stale"
	QualityInvalid  QualityStatus = "invalid"
	QualityUnknown  QualityStatus = "unknown"
)

// QuoteSnapshot 是 Application DTO，不复用 Data HTTP JSON 响应结构。
// 字段来源与 model.Quote 一一对应；可空数值继续使用指针，Volume 使用 int64 保留股数精度。
type QuoteSnapshot struct {
	Symbol               string
	Name                 string
	CurrentPrice         *float64
	Change               *float64
	ChangePercent        *float64
	Open                 *float64
	High                 *float64
	Low                  *float64
	PrevClose            *float64
	Volume               *int64
	Amount               *float64
	VolumeRatio          *float64
	TurnoverRate         *float64
	QuoteTime            *time.Time
	QuoteTimeSemantics   string
	FetchedAt            time.Time
	NormalizedAt         time.Time
	Source               string
	SourceVersion        string
	RawVolume            *float64
	RawVolumeUnit        string
	RawAmount            *float64
	RawAmountUnit        string
	RawAmountField       string
	VolumeUnit           string
	AmountUnit           string
	AdjustmentBasis      AdjustmentBasis
	QualityStatus        QualityStatus
	QualityReasons       []string
	FallbackFrom         string
	FallbackReason       string
	RequestID            string
	NormalizationVersion string
}

// DailyBarExactValues 保留 Provider 入口解析出的精确十进制值，不从 float64 反向生成。
// OHLC 是请求复权口径下的最终值；RawVolume/RawAmount 是单位归一化前的来源值。
type DailyBarDecimalEvidence struct {
	EvidenceKind         string
	SourceToken          string
	SourceFractionDigits *int
	ProtocolScale        *int
	UnitConversionFactor string
}

type DailyBarExactValues struct {
	Open                     string
	High                     string
	Low                      string
	Close                    string
	RawVolume                string
	RawAmount                *string
	AmountCNY                *string
	ChangePercent            *string
	ChangePercentSourceField string
	ChangePercentEvidence    *DailyBarDecimalEvidence
	OpenEvidence             *DailyBarDecimalEvidence
	HighEvidence             *DailyBarDecimalEvidence
	LowEvidence              *DailyBarDecimalEvidence
	CloseEvidence            *DailyBarDecimalEvidence
	RawVolumeEvidence        *DailyBarDecimalEvidence
	RawAmountEvidence        *DailyBarDecimalEvidence
	AmountCNYEvidence        *DailyBarDecimalEvidence
}

// DailyBar 是供下游分析使用的 Application DTO，字段来源与 model.DailyBar 一一对应。
// 保留来源和采集审计元数据；未知数值字段保持 nil，不使用零值代替未知。
type DailyBar struct {
	Symbol                                string
	TradeDate                             string
	IsPartial                             bool
	Period                                string
	Open                                  float64
	High                                  float64
	Low                                   float64
	Close                                 float64
	MA5                                   *float64
	MA20                                  *float64
	MA120                                 *float64
	MA250                                 *float64
	Volume                                *int64
	Amount                                *float64
	ChangePercent                         *float64
	AdjustmentBasis                       AdjustmentBasis
	AdjustmentMethod                      string
	AdjustmentReferenceDate               string
	AdjustmentFactorSource                string
	AdjustmentFactorSourceVersion         string
	AdjustmentFactorRevisionHash          string
	AdjustmentFactorSetHash               string
	AdjustmentFactorReferenceRevisionHash string
	AdjustmentAlgorithmVersion            string
	AdjustmentFactorSystemObservedAt      *time.Time
	Source                                string
	SourceVersion                         string
	FetchedAt                             time.Time
	NormalizedAt                          time.Time
	RecordedAt                            *time.Time
	SystemObservedAt                      *time.Time
	RawVolume                             *float64
	RawVolumeUnit                         string
	RawAmount                             *float64
	RawAmountUnit                         string
	RawAmountField                        string
	VolumeUnit                            string
	AmountUnit                            string
	QualityStatus                         QualityStatus
	QualityReasons                        []string
	FallbackFrom                          string
	FallbackReason                        string
	RequestID                             string
	NormalizationVersion                  string
	ExactValues                           *DailyBarExactValues
}

// DailyBarsQuery 定义当前视图或历史日线读取的显式参数。
// SystemObservedAtCutoff 是历史研究截止时间（字段名暂沿用旧名）。
// PIT 查询按 trade_date 和来源业务修订时间筛选，不得过滤 FetchedAt/NormalizedAt/SystemObservedAt。
// 请求 EndDate 晚于截止日期时，Data 会自动截到截止日期；该字段为 nil 时读取当前视图。
type DailyBarsQuery struct {
	Symbol                 string
	StartDate              string // 包含边界，格式为 YYYY-MM-DD；空值由 DataService 按现有规则处理。
	EndDate                string // 包含边界，格式为 YYYY-MM-DD；PIT 查询晚于截止日时会自动截断。
	Limit                  int    // 请求日线条数；非正数和上限由 DataService 现有配置规则处理。
	AdjustmentBasis        AdjustmentBasis
	SystemObservedAtCutoff *time.Time
	AllowedProviderCodes   []string // 可选的来源约束；非空时必须为规范排序集合，且只允许用于 PIT 读取。
}

// DailyBarsSnapshot 保留逐条日线元数据和 Data 汇总质量判定。
// QualityStatus 根据返回日线的质量状态及 Data warnings 汇总得出。
type DailyBarsSnapshot struct {
	Symbol                 string
	AdjustmentBasis        AdjustmentBasis
	QualityStatus          QualityStatus
	Warnings               []string
	SystemObservedAtCutoff *time.Time
	Bars                   []DailyBar
}

// DailyBarCoverageEvidence 是一次覆盖率评估实际使用的日历与阈值证据。
type DailyBarCoverageEvidence struct {
	CalendarQualityStatus QualityStatus
	ExpectedTradingDays   int
	MinimumRequiredBars   int
	CoverageBasis         string
	CoverageSufficient    bool
	Warnings              []string
}

// DailyBarsV2Snapshot 是版本化日线 Snapshot。CalendarRef 必须来自同一次覆盖率评估，
// 不允许在读取完成后再次查询交易日历补写。
type DailyBarsV2Snapshot struct {
	Symbol                 string
	Interval               string
	AdjustmentBasis        AdjustmentBasis
	QualityStatus          QualityStatus
	Warnings               []string
	SystemObservedAtCutoff *time.Time
	TradingCalendarRef     *string
	CoverageEvidence       DailyBarCoverageEvidence
	Bars                   []DailyBar
}

// DailyBarsV2Reader 提供带有日历版本证据的版本化日线读取用例。
// 与 v1 DailyBarsReader 分离，避免改变既有消费者契约。
type DailyBarsV2Reader interface {
	GetDailyBarsV2(ctx context.Context, query DailyBarsQuery) (DailyBarsV2Snapshot, error)
}

// HistoricalSecurityIdentitySnapshot 是显式证券池在指定交易日的历史身份事实。
// Identifier 是由规范化交易代码派生的稳定键，不是 Provider 提供的独立证券 ID。
// ListedByDate 只证明上市日期不晚于目标日；当前事实模型没有实际退市日期，不能据此断言目标日仍在上市。
type HistoricalSecurityIdentitySnapshot struct {
	Symbol                  string
	Identifier              string
	IdentifierKind          string
	TradeDate               string
	SecurityName            string
	NameEffectiveFrom       string
	NameEffectiveTo         string
	ListingDate             string
	ListingStatusKnown      bool
	ListedByDate            bool
	MembershipStatus        string
	MembershipQualityStatus QualityStatus
	DelistingStatus         string
	TradingDayKnown         bool
	IsTradingDay            bool
	QualityStatus           QualityStatus
	QualityReasons          []string
	Source                  string
	SourceVersion           string
	AvailableAt             *time.Time
	SystemObservedAt        *time.Time
}

// HistoricalSecurityIdentityReader 只读取 Data 已持久化的历史交易状态，不回落实时 Provider。
type HistoricalSecurityIdentityReader interface {
	GetHistoricalSecurityIdentityAsOf(ctx context.Context, symbol, tradeDate string, asOf time.Time) (HistoricalSecurityIdentitySnapshot, error)
}

// TradingCalendarSnapshot 是 Data 在指定业务截止时点确认的交易日历。
type TradingCalendarSnapshot struct {
	CalendarRef      string
	StartDate        string
	EndDate          string
	QualityStatus    QualityStatus
	QualityReasons   []string
	TradingDates     []string
	SystemObservedAt *time.Time
}

// TradingCalendarReader 提供历史研究需要的完整交易日列表，不从证券成交日反推日历。
type TradingCalendarReader interface {
	GetTradingCalendarAsOf(ctx context.Context, startDate, endDate string, asOf time.Time) (TradingCalendarSnapshot, error)
}

// FundamentalsQuery 定义单证券、单报告期的财务数据读取请求。
// SystemObservedAtCutoff 沿用既有字段名；非 nil 时表示研究业务截止时间，按分区披露/来源可用时间筛选，
// 不按系统观察、采集或入库时间限制事后补采的历史财务事实。
type FundamentalsQuery struct {
	Symbol                 string
	Year                   int
	Quarter                int
	SystemObservedAtCutoff *time.Time
}

// FundamentalMetric 保留财务指标标准键、展示名称、值、单位和源字段映射。
type FundamentalMetric struct {
	Key         string
	Name        string
	Value       float64
	Unit        string
	SourceField string
}

// FundamentalSection 是具有独立披露时间和质量状态的财务数据分区。
type FundamentalSection struct {
	Category        string
	ReportDate      string
	PublicationDate string
	AvailableAt     *time.Time
	HasData         bool
	Metrics         []FundamentalMetric
	QualityStatus   QualityStatus
	QualityReasons  []string
}

// FundamentalsSnapshot 是 Data 对外提供的财务快照；SystemObservedAt 不等于源端披露时间。
type FundamentalsSnapshot struct {
	Symbol           string
	Year             int
	Quarter          int
	HasData          bool
	Sections         []FundamentalSection
	Source           string
	SourceVersion    string
	FetchedAt        time.Time
	SystemObservedAt *time.Time
	QualityStatus    QualityStatus
	QualityReasons   []string
}

// ValuationsQuery 定义批量估值读取请求。Symbols 的数量、格式和去重由 DataService 校验。
// SystemObservedAtCutoff 沿用既有字段名；非 nil 时表示研究业务截止时间，按来源时间戳/报告日期筛选，
// 不按系统观察或采集时间限制事后补采的历史估值事实。
type ValuationsQuery struct {
	Symbols                []string
	SystemObservedAtCutoff *time.Time
}

// ValuationItem 是单证券估值数据；源端缺失指标保持 nil，不补零。
type ValuationItem struct {
	Symbol                   string
	Code                     string
	Name                     string
	PETTM                    *float64
	PEMRQ                    *float64
	PEStatic                 *float64
	PBMRQ                    *float64
	PSTTM                    *float64
	PCFTTM                   *float64
	TurnoverRatePercent      *float64
	FloatTurnoverRatePercent *float64
	VolumeRatio              *float64
	DividendYieldPercent     *float64
	DividendYieldTTMPercent  *float64
	Source                   string
	SourceVersion            string
	FetchedAt                time.Time
	QualityStatus            QualityStatus
	QualityReasons           []string
}

// ValuationsSnapshot 是一次批量估值快照。ProviderTimestamp 是聚合时间，不代表每项指标更新时间。
type ValuationsSnapshot struct {
	RequestedSymbols   []string
	Total              int
	Items              []ValuationItem
	MissingSymbols     []string
	ProviderReportDate string
	ProviderTimestamp  *time.Time
	Source             string
	SourceVersion      string
	FetchedAt          time.Time
	SystemObservedAt   *time.Time
	QualityStatus      QualityStatus
	QualityReasons     []string
}

// QuoteReader 是窄化的行情读取用例，不暴露 Provider 选择与调度。
type QuoteReader interface {
	GetQuote(ctx context.Context, symbol string) (QuoteSnapshot, error)
}

// DailyBarsReader 是窄化的历史日线读取用例。
// SystemObservedAtCutoff 非 nil 时表示研究业务截止时间；必须基于已记录的历史业务修订版本重建，
// 事后采集的截止日前真实日线仍可使用，系统观察时间只保留作审计。
type DailyBarsReader interface {
	GetDailyBars(ctx context.Context, query DailyBarsQuery) (DailyBarsSnapshot, error)
}

// FundamentalsReader 是窄化的财务数据读取用例。
type FundamentalsReader interface {
	GetFundamentals(ctx context.Context, query FundamentalsQuery) (FundamentalsSnapshot, error)
}

// ValuationsReader 是窄化的批量估值读取用例。
type ValuationsReader interface {
	GetValuations(ctx context.Context, query ValuationsQuery) (ValuationsSnapshot, error)
}

// MarketDataReader 是 Data 对外提供的完整首批只读 Application Port。
// 消费者仍应优先依赖自己实际需要的最窄接口。
type MarketDataReader interface {
	QuoteReader
	DailyBarsReader
	FundamentalsReader
	ValuationsReader
}
