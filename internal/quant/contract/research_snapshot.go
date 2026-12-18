package contract

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	ResearchDataSnapshotPayloadKind           = "cross_sectional_research_panel"
	ResearchDataSnapshotManifestSchemaVersion = "1.0.0"
	ResearchDataSnapshotPayloadSchemaVersion  = "1.0.0"
	ResearchDataPurposeCode                   = QuantPurposeCode
)

var ErrInvalidResearchDataSnapshotRequest = errors.New("invalid Quant research data snapshot request")

type ResearchUniverseKind string

const (
	ResearchUniverseAllAShares       ResearchUniverseKind = "all_a_shares"
	ResearchUniverseIndexConstituent ResearchUniverseKind = "index_constituents"
	ResearchUniverseExplicitSymbols  ResearchUniverseKind = "explicit_symbols"
)

// ResearchUniverseSpec 描述决策日的证券池。显式证券清单必须规范排序且不重复。
type ResearchUniverseSpec struct {
	Kind      ResearchUniverseKind `json:"kind"`
	IndexCode string               `json:"index_code,omitempty"`
	Symbols   []string             `json:"symbols,omitempty"`
}

// ResearchDataSnapshotRequest 是 Quant 向 Data 请求一次不可变横截面研究数据快照的协议。
// 所有时间戳使用 UTC；DecisionDate 是北京时间交易日。Data 必须按业务有效时间筛选，
// 不能用 FetchedAt、RecordedAt、NormalizedAt 或 SystemObservedAt 代替。
type ResearchDataSnapshotRequest struct {
	Universe                    ResearchUniverseSpec
	DecisionDate                string
	DecisionAsOf                time.Time
	ResearchSystemAsOf          time.Time
	HistoryStartDate            string
	MaxForwardReturnTradingDays int
	AdjustmentBasis             string
	RequiredFields              []string
	AllowedProviderCodes        []string
}

// Validate 在调用 Data 前拒绝含糊的证券池、时间边界和数据要求。
func (request ResearchDataSnapshotRequest) Validate() error {
	if !validResearchDate(request.DecisionDate) ||
		!validResearchDate(request.HistoryStartDate) ||
		request.HistoryStartDate > request.DecisionDate ||
		request.DecisionAsOf.IsZero() || request.DecisionAsOf.Location() != time.UTC ||
		request.ResearchSystemAsOf.IsZero() || request.ResearchSystemAsOf.Location() != time.UTC ||
		request.ResearchSystemAsOf.Before(request.DecisionAsOf) ||
		request.MaxForwardReturnTradingDays <= 0 ||
		!validResearchAdjustmentBasis(request.AdjustmentBasis) ||
		!validResearchStringSet(request.RequiredFields, true) ||
		!containsResearchString(request.RequiredFields, "close") ||
		!validResearchStringSet(request.AllowedProviderCodes, false) {
		return ErrInvalidResearchDataSnapshotRequest
	}
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil || request.DecisionAsOf.In(shanghai).Format("2006-01-02") != request.DecisionDate {
		return ErrInvalidResearchDataSnapshotRequest
	}
	switch request.Universe.Kind {
	case ResearchUniverseAllAShares:
		if request.Universe.IndexCode != "" || len(request.Universe.Symbols) != 0 {
			return ErrInvalidResearchDataSnapshotRequest
		}
	case ResearchUniverseIndexConstituent:
		if strings.TrimSpace(request.Universe.IndexCode) == "" || request.Universe.IndexCode != strings.TrimSpace(request.Universe.IndexCode) ||
			len(request.Universe.Symbols) != 0 {
			return ErrInvalidResearchDataSnapshotRequest
		}
	case ResearchUniverseExplicitSymbols:
		if request.Universe.IndexCode != "" || !validResearchStringSet(request.Universe.Symbols, false) {
			return ErrInvalidResearchDataSnapshotRequest
		}
	default:
		return ErrInvalidResearchDataSnapshotRequest
	}
	for _, field := range request.RequiredFields {
		switch field {
		case "open", "high", "low", "close", "volume", "amount":
		default:
			return ErrInvalidResearchDataSnapshotRequest
		}
	}
	return nil
}

// ResearchDataSnapshotReferences 是 Data 创建快照后返回给 Quant 的不可变引用。
type ResearchDataSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

// ResearchDataSnapshotCreator 由 Server 的 Data Adapter 实现。
// Data 负责历史证券池解析、PIT 事实筛选、快照持久化和授权签发；Quant 不直接调用 Provider。
type ResearchDataSnapshotReadRequest struct {
	SnapshotRef      string
	AuthorizationRef string
	PurposeCode      string
}

type ResearchDataSnapshotCreator interface {
	CreateResearchDataSnapshot(context.Context, ResearchDataSnapshotRequest) (ResearchDataSnapshotReferences, error)
}

// ResearchDataSnapshotReader 由 Server 的 Data Adapter 实现。
// Data 必须在读取时重新验证授权、撤销状态、调用方和 Purpose；Quant 不自行解释授权事实。
type ResearchDataSnapshotReader interface {
	ReadAuthorizedResearchDataSnapshot(context.Context, ResearchDataSnapshotReadRequest) (ResearchDataSnapshot, error)
}

// ResearchDataSnapshot 是 Data 授权读取后交给 Quant 的稳定 Application DTO。
// FeatureBars 与 OutcomeBars 分开，防止未来标签数据误入因子特征计算。
type ResearchDataSnapshot struct {
	SnapshotRef           string
	ManifestSchemaVersion string
	PayloadSchemaVersion  string
	PayloadKind           string
	CallerRef             string
	PurposeCode           string
	DecisionDate          string
	DecisionAsOf          string
	ResearchSystemAsOf    string
	HistoryStartDate      string
	OutcomeEndDate        string
	AdjustmentBasis       string
	TradingCalendarRef    string
	FeatureTradingDates   []string
	OutcomeTradingDates   []string
	UniverseKind          ResearchUniverseKind
	UniverseComplete      bool
	ExpectedMemberCount   int
	Securities            []ResearchSecurityPanel
	QualityStatus         string
	Warnings              []string
}

// ResearchSecurityPanel 必须为证券池中的每只证券保留一条记录。
// 即使行情缺失、停牌或质量不合格，也不能由 Data 静默删除证券。
type ResearchSecurityPanel struct {
	Membership     ResearchUniverseMembership
	FeatureBars    []ResearchDailyBar
	OutcomeBars    []ResearchDailyBar
	QualityStatus  string
	MissingReasons []string
}

// ResearchUniverseMembership 是证券在 DecisionDate 的历史成员资格证据。
// 后来退市的证券，只要在 DecisionDate 属于该证券池，就必须保留。
type ResearchUniverseMembership struct {
	SecurityID          string
	Symbol              string
	Name                string
	ListedDate          string
	DelistedDate        string
	StatusOnDecision    string
	BusinessAvailableAt string
	SourceRef           string
	QualityStatus       string
}

// ResearchDailyBar 是横截面研究用日线事实。计算字段使用十进制字符串，禁止 float64 回传。
// BusinessAvailableAt 是来源业务可用时间；其余系统时间仅用于审计。
type ResearchDailyBar struct {
	TradeDate           string
	Open                *string
	High                *string
	Low                 *string
	Close               *string
	Volume              *string
	Amount              *string
	AdjustmentBasis     string
	BusinessAvailableAt string
	SourceRef           string
	ProviderCode        string
	QualityStatus       string
	QualityReasons      []string
	OpenEvidence        *ResearchDecimalEvidence
	HighEvidence        *ResearchDecimalEvidence
	LowEvidence         *ResearchDecimalEvidence
	CloseEvidence       *ResearchDecimalEvidence
	VolumeEvidence      *ResearchDecimalEvidence
	AmountEvidence      *ResearchDecimalEvidence
	FetchedAt           *time.Time
	RecordedAt          *time.Time
	SystemObservedAt    *time.Time
}

// ResearchDecimalEvidence 说明精确值如何从 Provider 原始值转换而来。
type ResearchDecimalEvidence struct {
	EvidenceKind         string
	SourceToken          string
	SourceFractionDigits *int
	ProtocolScale        *int
	UnitConversionFactor string
}

func validResearchDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validResearchAdjustmentBasis(value string) bool {
	switch value {
	case "none", "forward_adjusted", "backward_adjusted":
		return true
	default:
		return false
	}
}

func validResearchStringSet(values []string, allowEmpty bool) bool {
	if len(values) == 0 {
		return allowEmpty
	}
	for index, value := range values {
		if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) ||
			(index > 0 && values[index-1] >= value) {
			return false
		}
	}
	return true
}

func containsResearchString(values []string, expected string) bool {
	index := sort.SearchStrings(values, expected)
	return index < len(values) && values[index] == expected
}

// Validate 检查 Data 返回值是否仍与请求的证券池和双时间边界一致。
// 缺少某证券的行情允许以 MissingReasons 表达，但证券成员本身不能被省略。
func (snapshot ResearchDataSnapshot) Validate(request ResearchDataSnapshotRequest) error {
	if request.Validate() != nil ||
		snapshot.SnapshotRef == "" || snapshot.CallerRef == "" ||
		snapshot.ManifestSchemaVersion != ResearchDataSnapshotManifestSchemaVersion ||
		snapshot.PayloadSchemaVersion != ResearchDataSnapshotPayloadSchemaVersion ||
		snapshot.PurposeCode != ResearchDataPurposeCode ||
		snapshot.PayloadKind != ResearchDataSnapshotPayloadKind ||
		snapshot.DecisionDate != request.DecisionDate ||
		snapshot.DecisionAsOf != request.DecisionAsOf.Format(time.RFC3339Nano) ||
		snapshot.ResearchSystemAsOf != request.ResearchSystemAsOf.Format(time.RFC3339Nano) ||
		snapshot.HistoryStartDate != request.HistoryStartDate ||
		!validResearchDate(snapshot.OutcomeEndDate) || snapshot.OutcomeEndDate <= request.DecisionDate ||
		snapshot.AdjustmentBasis != request.AdjustmentBasis ||
		snapshot.TradingCalendarRef == "" ||
		snapshot.UniverseKind != request.Universe.Kind ||
		snapshot.ExpectedMemberCount != len(snapshot.Securities) ||
		snapshot.ExpectedMemberCount <= 0 ||
		!validResearchDate(snapshot.DecisionDate) ||
		!validCanonicalResearchUTC(snapshot.DecisionAsOf) ||
		!validCanonicalResearchUTC(snapshot.ResearchSystemAsOf) {
		return fmt.Errorf("invalid Quant research data snapshot identity or request binding")
	}
	if !snapshot.UniverseComplete {
		return fmt.Errorf("historical research universe snapshot is incomplete")
	}
	if request.Universe.Kind == ResearchUniverseExplicitSymbols && snapshot.ExpectedMemberCount != len(request.Universe.Symbols) {
		return fmt.Errorf("explicit research universe member count mismatch")
	}
	if !validResearchTradingDates(snapshot.FeatureTradingDates, request.HistoryStartDate, request.DecisionDate, true) ||
		!validResearchTradingDates(snapshot.OutcomeTradingDates, request.DecisionDate, snapshot.OutcomeEndDate, false) ||
		len(snapshot.OutcomeTradingDates) != request.MaxForwardReturnTradingDays {
		return fmt.Errorf("trading calendar dates do not cover the requested research windows")
	}
	seen := make(map[string]struct{}, len(snapshot.Securities))
	for _, security := range snapshot.Securities {
		member := security.Membership
		if member.SecurityID == "" || member.Symbol == "" || member.SourceRef == "" || member.StatusOnDecision == "" || member.QualityStatus == "" ||
			!validResearchDate(member.ListedDate) || member.ListedDate > request.DecisionDate ||
			(member.DelistedDate != "" && (!validResearchDate(member.DelistedDate) || member.DelistedDate < request.DecisionDate)) ||
			!validCanonicalResearchUTC(member.BusinessAvailableAt) {
			return fmt.Errorf("invalid historical universe membership for %q", member.Symbol)
		}
		if _, exists := seen[member.Symbol]; exists {
			return fmt.Errorf("duplicate research universe symbol %q", member.Symbol)
		}
		seen[member.Symbol] = struct{}{}
		if request.Universe.Kind == ResearchUniverseExplicitSymbols && !containsResearchString(request.Universe.Symbols, member.Symbol) {
			return fmt.Errorf("unexpected research universe symbol %q", member.Symbol)
		}
		membershipAvailableAt, _ := time.Parse(time.RFC3339Nano, member.BusinessAvailableAt)
		if membershipAvailableAt.After(request.DecisionAsOf) {
			return fmt.Errorf("membership for %q was not business-available at DecisionAsOf", member.Symbol)
		}
		if len(security.FeatureBars) != len(snapshot.FeatureTradingDates) && len(security.MissingReasons) == 0 {
			return fmt.Errorf("feature bar coverage gap for %q has no explicit reason", member.Symbol)
		}
		if err := validateResearchBars(security.FeatureBars, request.HistoryStartDate, request.DecisionDate, request.DecisionAsOf, request.RequiredFields, request.AdjustmentBasis, request.AllowedProviderCodes, false); err != nil {
			return fmt.Errorf("feature bars for %q: %w", member.Symbol, err)
		}
		for _, bar := range security.FeatureBars {
			if !containsResearchString(snapshot.FeatureTradingDates, bar.TradeDate) {
				return fmt.Errorf("feature bar %s is not in the snapshot trading calendar", bar.TradeDate)
			}
		}
		if len(security.OutcomeBars) != len(snapshot.OutcomeTradingDates) && len(security.MissingReasons) == 0 {
			return fmt.Errorf("outcome bar coverage gap for %q has no explicit reason", member.Symbol)
		}
		if err := validateResearchBars(security.OutcomeBars, request.DecisionDate, snapshot.OutcomeEndDate, request.ResearchSystemAsOf, request.RequiredFields, request.AdjustmentBasis, request.AllowedProviderCodes, true); err != nil {
			return fmt.Errorf("outcome bars for %q: %w", member.Symbol, err)
		}
		for _, bar := range security.OutcomeBars {
			if !containsResearchString(snapshot.OutcomeTradingDates, bar.TradeDate) {
				return fmt.Errorf("outcome bar %s is not in the snapshot trading calendar", bar.TradeDate)
			}
		}
	}
	if request.Universe.Kind == ResearchUniverseExplicitSymbols {
		for _, symbol := range request.Universe.Symbols {
			if _, exists := seen[symbol]; !exists {
				return fmt.Errorf("Data omitted explicit universe member %q", symbol)
			}
		}
	}
	return nil
}

func validResearchTradingDates(dates []string, startDate, endDate string, includeStart bool) bool {
	if len(dates) == 0 {
		return false
	}
	previous := ""
	for _, date := range dates {
		if !validResearchDate(date) || date < startDate || date > endDate ||
			(previous != "" && date <= previous) {
			return false
		}
		if !includeStart && date <= startDate {
			return false
		}
		previous = date
	}
	if includeStart {
		return dates[len(dates)-1] == endDate
	}
	return dates[len(dates)-1] == endDate
}

func validateResearchBars(bars []ResearchDailyBar, startDate, endDate string, availableCutoff time.Time, requiredFields []string, adjustmentBasis string, allowedProviderCodes []string, outcome bool) error {
	previousDate := ""
	for _, bar := range bars {
		if !validResearchDate(bar.TradeDate) || bar.TradeDate < startDate || bar.TradeDate > endDate ||
			(previousDate != "" && bar.TradeDate <= previousDate) ||
			!validCanonicalResearchUTC(bar.BusinessAvailableAt) ||
			bar.SourceRef == "" || bar.ProviderCode == "" || bar.QualityStatus == "" ||
			!validResearchAdjustmentBasis(bar.AdjustmentBasis) || bar.AdjustmentBasis != adjustmentBasis ||
			!containsResearchString(allowedProviderCodes, bar.ProviderCode) {
			return fmt.Errorf("invalid daily bar identity, order, or evidence")
		}
		if outcome && bar.TradeDate <= startDate {
			return fmt.Errorf("outcome bar must be after DecisionDate")
		}
		availableAt, _ := time.Parse(time.RFC3339Nano, bar.BusinessAvailableAt)
		if availableAt.After(availableCutoff) {
			return fmt.Errorf("daily bar %s was not business-available at its cutoff", bar.TradeDate)
		}
		for _, field := range requiredFields {
			if value, evidence := researchBarValueAndEvidence(bar, field); value != nil && (evidence == nil || evidence.EvidenceKind == "" || evidence.SourceToken == "") {
				return fmt.Errorf("daily bar %s field %s has no complete decimal evidence", bar.TradeDate, field)
			}
		}
		previousDate = bar.TradeDate
	}
	return nil
}

func researchBarValueAndEvidence(bar ResearchDailyBar, field string) (*string, *ResearchDecimalEvidence) {
	switch field {
	case "open":
		return bar.Open, bar.OpenEvidence
	case "high":
		return bar.High, bar.HighEvidence
	case "low":
		return bar.Low, bar.LowEvidence
	case "close":
		return bar.Close, bar.CloseEvidence
	case "volume":
		return bar.Volume, bar.VolumeEvidence
	case "amount":
		return bar.Amount, bar.AmountEvidence
	default:
		return nil, nil
	}
}

func validCanonicalResearchUTC(value string) bool {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	return err == nil && parsed.UTC().Format(time.RFC3339Nano) == value && strings.HasSuffix(value, "Z")
}
