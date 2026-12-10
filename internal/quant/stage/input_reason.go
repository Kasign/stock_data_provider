package stage

import (
	"errors"
	"fmt"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	"example.com/stock-analysis-flow/internal/quant/application"
)

// closeSeriesInputNotApplicable 把 Data 已确认的 Close Series 输入不适用事实
// 映射为 Quant 的精确输入原因。
//
// 只在 Data 明确给出原因时转换：基础设施故障、契约不一致或未知原因保持原错误，
// 由 Stage 层按执行失败处理并记录原始错误，不做猜测式归类。
//
// 返回值同时保留 *InputNotApplicableError（供 Stage 层投影 reason code）和原始
// Data 错误（供日志定位缺口），因此用双 %w 包装而不是丢弃 cause。
func closeSeriesInputNotApplicable(err error) error {
	var input *marketdatacontract.CloseSeriesInputError
	if !errors.As(err, &input) || input == nil {
		return err
	}
	var reasonCode string
	switch input.Reason {
	case marketdatacontract.CloseSeriesInputPITUnavailable:
		reasonCode = application.ReasonInputPITUnavailable
	case marketdatacontract.CloseSeriesInputQualityInvalid:
		reasonCode = application.ReasonInputQualityInvalid
	case marketdatacontract.CloseSeriesInputCalendarInvalid:
		reasonCode = application.ReasonInputCalendarInvalid
	case marketdatacontract.CloseSeriesInputCoverageInsufficient:
		reasonCode = application.ReasonInputCoverageInsufficient
	case marketdatacontract.CloseSeriesInputBarsBelowMinimum:
		reasonCode = application.ReasonInputBarsBelowMinimum
	default:
		return err
	}
	return fmt.Errorf("%w: %w", &application.InputNotApplicableError{ReasonCode: reasonCode}, err)
}

// tradingFactsInputNotApplicable 把 Data 已确认的交易事实输入缺口映射为
// Risk 的精确输入原因。未分类的存储故障保持原错误，由 Stage 层记 execution_failed。
func tradingFactsInputNotApplicable(err error) error {
	var input *marketdatacontract.TradingFactsInputError
	if !errors.As(err, &input) || input == nil {
		return err
	}
	switch input.Reason {
	case marketdatacontract.TradingFactsInputPITUnavailable:
		return fmt.Errorf("%w: %w", &application.InputNotApplicableError{
			ReasonCode: application.ReasonInputTradingFactsUnavailable,
		}, err)
	default:
		return err
	}
}


func orderBookFactsInputNotApplicable(err error) error {
 var input *marketdatacontract.OrderBookFactsInputError
 if !errors.As(err, &input) || input == nil { return err }
 var reason string
 switch input.Reason {
 case marketdatacontract.OrderBookFactsInputSourceUnavailable: reason = application.ReasonInputOrderBookUnavailable
 case marketdatacontract.OrderBookFactsInputSourceIncomplete: reason = application.ReasonInputOrderBookIncomplete
 default: return err
 }
 return fmt.Errorf("%w: %w", &application.InputNotApplicableError{ReasonCode: reason}, err)
}

func limitPoolFactsInputNotApplicable(err error) error {
 var input *marketdatacontract.LimitPoolFactsInputError
 if !errors.As(err, &input) || input == nil { return err }
 var reason string
 switch input.Reason {
 case marketdatacontract.LimitPoolFactsInputSourceUnavailable: reason = application.ReasonInputLimitPoolUnavailable
 case marketdatacontract.LimitPoolFactsInputSourceIncomplete: reason = application.ReasonInputLimitPoolIncomplete
 default: return err
 }
 return fmt.Errorf("%w: %w", &application.InputNotApplicableError{ReasonCode: reason}, err)
}
 
// orderBookFactsInputNotApplicable maps only Data's explicit exhausted-source classifications.
// Authorization, persistence, PIT binding and payload-validation failures remain execution errors.
func orderBookFactsInputNotApplicable(err error) error {
	var input *marketdatacontract.OrderBookFactsInputError
	if !errors.As(err, &input) || input == nil {
		return err
	}
	var reason string
	switch input.Reason {
	case marketdatacontract.OrderBookFactsInputSourceUnavailable:
		reason = application.ReasonInputOrderBookUnavailable
	case marketdatacontract.OrderBookFactsInputSourceIncomplete:
		reason = application.ReasonInputOrderBookIncomplete
	default:
		return err
	}
	return fmt.Errorf("%w: %w", &application.InputNotApplicableError{ReasonCode: reason}, err)
}

func limitPoolFactsInputNotApplicable(err error) error {
	var input *marketdatacontract.LimitPoolFactsInputError
	if !errors.As(err, &input) || input == nil {
		return err
	}
	var reason string
	switch input.Reason {
	case marketdatacontract.LimitPoolFactsInputSourceUnavailable:
		reason = application.ReasonInputLimitPoolUnavailable
	case marketdatacontract.LimitPoolFactsInputSourceIncomplete:
		reason = application.ReasonInputLimitPoolIncomplete
	default:
		return err
	}
	return fmt.Errorf("%w: %w", &application.InputNotApplicableError{ReasonCode: reason}, err)
}
