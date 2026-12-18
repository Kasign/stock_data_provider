package app

// TradingFactsInputReason 是 Data 对交易事实输入"存在但不可用"原因的公开分类。
//
// 与 CloseSeriesInputReason 同一设计：只有 Data 已确认的输入缺口才带分类，
// 基础设施故障与契约不一致保持无分类的普通错误，由调用方按失败处理并记录原始错误。
type TradingFactsInputReason string

const (
	// TradingFactsInputPITUnavailable 表示该 symbol/trade_date 在请求的 as_of
	// 时点上没有任何可用的交易状态 revision。
	TradingFactsInputPITUnavailable TradingFactsInputReason = "pit_unavailable"
)

// TradingFactsInputError 表达 Data 已确认的交易事实输入不适用事实。
// 它只描述"这份输入不能用于本用例"，不携带重试语义，也不替代授权错误分类。
type TradingFactsInputError struct {
	Reason TradingFactsInputReason
	Detail string
}

func (e *TradingFactsInputError) Error() string {
	if e == nil {
		return "trading-status facts input is not applicable"
	}
	if e.Detail == "" {
		return "trading-status facts input is not applicable: " + string(e.Reason)
	}
	return "trading-status facts input is not applicable: " + string(e.Reason) + ": " + e.Detail
}
