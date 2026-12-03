package contract

import "errors"

// InputInapplicableReasonCode 将 Quant 输入适用性原因映射为 Stage 稳定原因码。
// 未知原因保留“不可用”事实，但不伪造更具体的原因。
func InputInapplicableReasonCode(stagePrefix string, err error) (string, bool) {
	var applicability *InputNotApplicableError
	if !errors.As(err, &applicability) {
		return "", false
	}
	switch applicability.ReasonCode {
	case ReasonInputPITUnavailable:
		return stagePrefix + "input_pit_unavailable", true
	case ReasonInputQualityInvalid:
		return stagePrefix + "input_quality_invalid", true
	case ReasonInputCalendarInvalid:
		return stagePrefix + "input_calendar_quality_invalid", true
	case ReasonInputCoverageInsufficient:
		return stagePrefix + "input_coverage_insufficient", true
	case ReasonInputBarsBelowMinimum:
		return stagePrefix + "input_bars_below_minimum", true
	case ReasonInputCoverageBelowPolicy:
		return stagePrefix + "input_coverage_below_policy", true
	case ReasonInputBarQualityInvalid:
		return stagePrefix + "input_bar_quality_invalid", true
	default:
		return stagePrefix + "input_not_applicable", true
	}
}
