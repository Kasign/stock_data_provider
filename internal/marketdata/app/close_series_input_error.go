package app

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

// CloseSeriesInputError 表达 Data 已确认的 Close Series 输入不适用事实。
// 它只描述"这份输入不能用于本用例"，不携带重试语义，也不替代授权错误分类。
type CloseSeriesInputError struct {
	Reason CloseSeriesInputReason
	Detail string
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
