package app

import "time"

// CloseSeriesInputReason 是 Data 对 Close Series 输入"存在但不可用"原因的公开分类。
//
// 与该分类对应的是**基础设施或契约故障**：后者继续使用无分类的普通错误返回，
// 由调用方按失败处理并记录原始错误。把两者分开，是为了让 Quant Stage 能把
// 输入适用性问题投影为精确 reason code，而不是笼统的 execution_failed。
type CloseSeriesInputReason string

const (
	CloseSeriesInputPITUnavailable       CloseSeriesInputReason = "pit_unavailable"
	CloseSeriesInputQualityInvalid       CloseSeriesInputReason = "quality_invalid"
	CloseSeriesInputCalendarInvalid      CloseSeriesInputReason = "calendar_invalid"
	CloseSeriesInputCoverageInsufficient CloseSeriesInputReason = "coverage_insufficient"
	CloseSeriesInputBarsBelowMinimum     CloseSeriesInputReason = "bars_below_minimum"
)

// CloseSeriesInputDetails 保存输入不适用时实际参与判定的快照质量与覆盖证据。
// 这些字段只用于诊断，不改变 Data 或 Quant 的适用性判定。
type CloseSeriesInputDetails struct {
	Symbol                  string   `json:"symbol,omitempty"`
	StartDate               string   `json:"start_date,omitempty"`
	EndDate                 string   `json:"end_date,omitempty"`
	SystemAsOf              string   `json:"system_as_of,omitempty"`
	PITEvidenceAvailable    bool     `json:"pit_evidence_available"`
	SnapshotQuality         string   `json:"snapshot_quality,omitempty"`
	CalendarQuality         string   `json:"calendar_quality,omitempty"`
	CoverageBasis           string   `json:"coverage_basis,omitempty"`
	CoverageSufficient      bool     `json:"coverage_sufficient"`
	ObservedBars            int      `json:"observed_bars"`
	MinimumRequiredBars     int      `json:"minimum_required_bars"`
	ExpectedTradingDays     int      `json:"expected_trading_days"`
	RequestedLimit          int      `json:"requested_limit"`
	ExpectedSampleBars      int      `json:"expected_sample_bars"`
	TradingCalendarRef      string   `json:"trading_calendar_ref,omitempty"`
	SnapshotWarnings        []string `json:"snapshot_warnings,omitempty"`
	CoverageWarnings        []string `json:"coverage_warnings,omitempty"`
	BarQualities            []string `json:"bar_qualities,omitempty"`
}

// CloseSeriesInputError 表达 Data 已确认的 Close Series 输入不适用事实。
// 它只描述"这份输入不能用于本用例"，不携带重试语义，也不替代授权错误分类。
type CloseSeriesInputError struct {
	Reason      CloseSeriesInputReason
	Detail      string
	Diagnostics *CloseSeriesInputDetails
}

func (e *CloseSeriesInputError) Error() string {
	if e == nil {
		return "daily-bars close-series input is not applicable"
	}
	if e.Detail == "" {
		return "daily-bars close-series input is not applicable: " + string(e.Reason)
	}
	return "daily-bars close-series input is not applicable: " + string(e.Reason) + ": " + e.Detail
}

func newCloseSeriesInputError(reason CloseSeriesInputReason, detail string) *CloseSeriesInputError {
	return &CloseSeriesInputError{Reason: reason, Detail: detail}
}

func newCloseSeriesInputErrorWithDiagnostics(reason CloseSeriesInputReason, detail string, query DailyBarsQuery, snapshot DailyBarsV2Snapshot) *CloseSeriesInputError {
	asOf := ""
	pitAvailable := query.SystemObservedAtCutoff != nil && snapshot.SystemObservedAtCutoff != nil &&
		snapshot.SystemObservedAtCutoff.Equal(query.SystemObservedAtCutoff.UTC())
	if query.SystemObservedAtCutoff != nil {
		asOf = query.SystemObservedAtCutoff.UTC().Format(time.RFC3339Nano)
	}
	calendarRef := ""
	if snapshot.TradingCalendarRef != nil {
		calendarRef = *snapshot.TradingCalendarRef
	}
	expectedSampleBars := snapshot.CoverageEvidence.ExpectedTradingDays
	if query.Limit > 0 && expectedSampleBars > query.Limit {
		expectedSampleBars = query.Limit
	}
	barQualities := make([]string, 0, len(snapshot.Bars))
	for _, bar := range snapshot.Bars {
		barQualities = append(barQualities, string(bar.QualityStatus))
	}
	return &CloseSeriesInputError{
		Reason: reason, Detail: detail,
		Diagnostics: &CloseSeriesInputDetails{
			Symbol: query.Symbol, StartDate: query.StartDate, EndDate: query.EndDate, SystemAsOf: asOf,
			PITEvidenceAvailable: pitAvailable, SnapshotQuality: string(snapshot.QualityStatus),
			CalendarQuality: string(snapshot.CoverageEvidence.CalendarQualityStatus),
			CoverageBasis: snapshot.CoverageEvidence.CoverageBasis,
			CoverageSufficient: snapshot.CoverageEvidence.CoverageSufficient,
			ObservedBars: len(snapshot.Bars), MinimumRequiredBars: snapshot.CoverageEvidence.MinimumRequiredBars,
			ExpectedTradingDays: snapshot.CoverageEvidence.ExpectedTradingDays,
			RequestedLimit: query.Limit, ExpectedSampleBars: expectedSampleBars,
			TradingCalendarRef: calendarRef,
			SnapshotWarnings: append([]string(nil), snapshot.Warnings...),
			CoverageWarnings: append([]string(nil), snapshot.CoverageEvidence.Warnings...),
			BarQualities: barQualities,
		},
	}
}
