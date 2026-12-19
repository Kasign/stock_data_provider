package application

import (
	"errors"
	"fmt"
)

// 输入质量事实 → Quant 适用性的正式映射（执行清单 1.5）。
//
// 背景：旧 Runner 用一个全局 `qualityAssessor.corePass`（"至少一只自选股有 ≥21 根
// 有效日 K"）决定 StrategyEligible，质量与适用性混在同一个全局开关里；新路径则
// 由 Data 与 Quant 各自提供事实与判定。本文件把 Quant 侧的判定收敛为一张封闭表：
// 输入只有 Data 已记录的 Snapshot 质量事实，输出只有"可计算 / 不可计算 + 唯一
// reason code"，不掺入算法窗口、策略偏好或综合评分。
//
// 与算法样本性的分界：Registry 的 100% 覆盖率阈值只作诊断，不再阻断。
// Data 自己的 coverage_sufficient 与 minimum_required_bars 仍表达最低输入完整度；
// 当输入满足该最低要求、但算法窗口仍不足时，由算法返回 insufficient_data。

// 不可计算原因的封闭取值。新增原因必须同时更新此处、表格与测试。
const (
	ReasonInputPITUnavailable       = "input_pit_unavailable"
	ReasonInputQualityInvalid       = "input_quality_invalid"
	ReasonInputCalendarInvalid      = "input_calendar_quality_invalid"
	ReasonInputCoverageInsufficient = "input_coverage_insufficient"
	ReasonInputBarsBelowMinimum     = "input_bars_below_minimum"
	ReasonInputBarQualityInvalid    = "input_bar_quality_invalid"
	// ReasonInputTradingFactsUnavailable 表达 Risk 门禁所需交易状态事实在
	// 请求的 as_of 时点没有可用的 PIT 记录。与 close-series 的 PIT 缺口分开命名，
	// 因为两者的补救动作不同（补日线 vs 补交易状态采集）。
	ReasonInputTradingFactsUnavailable = "input_trading_facts_unavailable"
	ReasonInputOrderBookUnavailable    = "input_order_book_unavailable"
	ReasonInputOrderBookIncomplete     = "input_order_book_incomplete"
	ReasonInputLimitPoolUnavailable    = "input_limit_pool_unavailable"
	ReasonInputLimitPoolIncomplete     = "input_limit_pool_incomplete"
)

// InputQualityFacts 是 Data Snapshot 已经记录的、用于适用性判定的全部事实。
// 其中 CoverageAtOrAbovePolicy 由调用方用精确有理数比较后给出，仅作质量诊断；
// ExpectedSampleBars 是 min(ExpectedTradingDays, RequestedLimit)，用于解释覆盖率分母。
//
// 除用于判定外，这些事实还作为诊断详情（Details）落库，让 Stage 层与前端诊断
// JSON 能还原"哪一天、哪份快照、为什么没过门禁"，而不只是一个 reason code。
type InputQualityFacts struct {
	PITEvidenceAvailable    bool     `json:"pit_evidence_available"`
	SnapshotQuality         string   `json:"snapshot_quality"`
	CalendarQuality         string   `json:"calendar_quality"`
	CoverageBasis           string   `json:"coverage_basis,omitempty"`
	CoverageWarnings        []string `json:"coverage_warnings,omitempty"`
	CoverageSufficient      bool     `json:"coverage_sufficient"`
	ObservedBars            int      `json:"observed_bars"`
	MinimumRequiredBars     int      `json:"minimum_required_bars"`
	ExpectedTradingDays     int      `json:"expected_trading_days"`
	RequestedLimit          int      `json:"requested_limit"`
	ExpectedSampleBars      int      `json:"expected_sample_bars"`
	ActualCoverage          float64  `json:"actual_coverage"`
	MinimumCoverage         float64  `json:"minimum_coverage"`
	CoverageAtOrAbovePolicy bool     `json:"coverage_at_or_above_policy"`
	BarQualities            []string `json:"bar_qualities,omitempty"`

	// 以下为诊断用途的上下文事实，不参与适用性判定顺序，仅随 Details 透出。
	Symbol             string `json:"symbol,omitempty"`
	SnapshotRef        string `json:"snapshot_ref,omitempty"`
	StartDate          string `json:"start_date,omitempty"`
	EndDate            string `json:"end_date,omitempty"`
	SystemAsOf         string `json:"system_as_of,omitempty"`
	TradingCalendarRef string `json:"trading_calendar_ref,omitempty"`
}

// InputNotApplicableError 表达"输入存在但不允许用于本用例"，并携带唯一原因。
// 它 unwrap 到 ErrCloseSeriesSnapshotQuality，保持既有错误分类不变，同时让 Stage
// 层能给出精确 reason code，而不是把质量门禁失败笼统记为 execution_failed。
//
// Details 携带判定时使用的事实快照，供 Stage 层落库为诊断记录，使诊断 JSON 能
// 还原具体上下文（日期区间、system_as_of、日历实际状态、bar 数等），而不仅是 code。
// Details 为 nil 时表示调用方未提供诊断上下文，不应视为错误。
type InputNotApplicableError struct {
	ReasonCode string
	Details    *InputQualityFacts
}

func (e *InputNotApplicableError) Error() string {
	return "Quant input snapshot is not applicable: " + e.ReasonCode
}

func (e *InputNotApplicableError) Unwrap() error {
	return ErrCloseSeriesSnapshotQuality
}

// EvaluateInputApplicability 按固定顺序返回第一个不满足的条件。
// 顺序即优先级：PIT 缺失优先于质量状态，质量状态优先于覆盖率，避免同一份坏输入
// 因检查顺序不同而给出不同原因。
func EvaluateInputApplicability(facts InputQualityFacts) (bool, string) {
	switch {
	case !facts.PITEvidenceAvailable:
		return false, ReasonInputPITUnavailable
	case facts.SnapshotQuality != "valid":
		return false, ReasonInputQualityInvalid
	case facts.CalendarQuality != "valid":
		return false, ReasonInputCalendarInvalid
	case !facts.CoverageSufficient:
		return false, ReasonInputCoverageInsufficient
	case facts.ObservedBars < 1 || facts.MinimumRequiredBars < 1:
		return false, ReasonInputBarsBelowMinimum
	case facts.ObservedBars < facts.MinimumRequiredBars:
		return false, ReasonInputBarsBelowMinimum
	}
	for _, quality := range facts.BarQualities {
		if quality != "valid" {
			return false, ReasonInputBarQualityInvalid
		}
	}
	return true, ""
}

// classifyCloseSeriesValidationError 是三个 Compute Facade 共用的错误分类：
// 保留各自既有的错误类型（SMA/Factor/Trend 语义不变），同时把适用性失败的
// reason code 挂在错误链上，避免 Facade 与 Stage 层各自解释一份质量判定。
//
// 不变量：返回值永远可 errors.Is 到 qualityError 或 invalidError 之一；
// 当输入属于"存在但不适用"时，错误链中必须仍可 errors.As 出 *InputNotApplicableError。
func classifyCloseSeriesValidationError(err, qualityError, invalidError error) error {
	if err == nil {
		return nil
	}
	var applicability *InputNotApplicableError
	if errors.As(err, &applicability) {
		return fmt.Errorf("%w: %w", qualityError, applicability)
	}
	if errors.Is(err, ErrCloseSeriesSnapshotQuality) {
		return qualityError
	}
	return invalidError
}
