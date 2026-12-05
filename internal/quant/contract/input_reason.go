package contract

import (
	"errors"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
)

// InputInapplicableReasonCode 将 Quant 输入适用性原因映射为 Stage 稳定原因码。
// 未知原因保留“不可用”事实，但不伪造更具体的原因。
func InputInapplicableReasonCode(stagePrefix string, err error) (string, bool) {
	var applicability *quantapplication.InputNotApplicableError
	if !errors.As(err, &applicability) {
		return "", false
	}
	switch applicability.ReasonCode {
	case quantapplication.ReasonInputPITUnavailable:
		return stagePrefix + "input_pit_unavailable", true
	case quantapplication.ReasonInputQualityInvalid:
		return stagePrefix + "input_quality_invalid", true
	case quantapplication.ReasonInputCalendarInvalid:
		return stagePrefix + "input_calendar_quality_invalid", true
	case quantapplication.ReasonInputCoverageInsufficient:
		return stagePrefix + "input_coverage_insufficient", true
	case quantapplication.ReasonInputBarsBelowMinimum:
		return stagePrefix + "input_bars_below_minimum", true
	case quantapplication.ReasonInputCoverageBelowPolicy:
		return stagePrefix + "input_coverage_below_policy", true
	case quantapplication.ReasonInputBarQualityInvalid:
		return stagePrefix + "input_bar_quality_invalid", true
	case quantapplication.ReasonInputTradingFactsUnavailable:
		return stagePrefix + "input_trading_facts_unavailable", true
	default:
		return stagePrefix + "input_not_applicable", true
	}
}
