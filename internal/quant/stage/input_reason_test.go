package stage

import (
	"errors"
	"fmt"
	"testing"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	"example.com/stock-analysis-flow/internal/quant/application"
)

func TestCloseSeriesInputNotApplicableMapsDataReasons(t *testing.T) {
	tests := []struct {
		dataReason marketdatacontract.CloseSeriesInputReason
		want       string
	}{
		{marketdatacontract.CloseSeriesInputPITUnavailable, application.ReasonInputPITUnavailable},
		{marketdatacontract.CloseSeriesInputQualityInvalid, application.ReasonInputQualityInvalid},
		{marketdatacontract.CloseSeriesInputCalendarInvalid, application.ReasonInputCalendarInvalid},
		{marketdatacontract.CloseSeriesInputCoverageInsufficient, application.ReasonInputCoverageInsufficient},
		{marketdatacontract.CloseSeriesInputBarsBelowMinimum, application.ReasonInputBarsBelowMinimum},
	}
	for _, testCase := range tests {
		t.Run(string(testCase.dataReason), func(t *testing.T) {
			dataErr := &marketdatacontract.CloseSeriesInputError{Reason: testCase.dataReason, Detail: "fixture"}
			wrapped := fmt.Errorf("create authorized Data Snapshot: %w", dataErr)
			mapped := closeSeriesInputNotApplicable(wrapped)

			var applicability *application.InputNotApplicableError
			if !errors.As(mapped, &applicability) {
				t.Fatalf("mapped error %v lost the applicability classification", mapped)
			}
			if applicability.ReasonCode != testCase.want {
				t.Fatalf("reason = %q, want %q", applicability.ReasonCode, testCase.want)
			}
			// 原始 Data 原因必须仍在链上，供服务端日志定位具体缺口。
			var preserved *marketdatacontract.CloseSeriesInputError
			if !errors.As(mapped, &preserved) || preserved.Reason != testCase.dataReason {
				t.Fatalf("mapped error %v did not preserve the Data cause", mapped)
			}
		})
	}
}

func TestCloseSeriesInputNotApplicableLeavesOtherErrorsUntouched(t *testing.T) {
	original := errors.New("database is unreachable")
	if mapped := closeSeriesInputNotApplicable(original); mapped != original {
		t.Fatalf("unrelated error was rewritten: %v", mapped)
	}
	var applicability *application.InputNotApplicableError
	if errors.As(closeSeriesInputNotApplicable(original), &applicability) {
		t.Fatal("unrelated error was classified as input not applicable")
	}
}

func TestTradingFactsInputNotApplicableMapsPITAbsence(t *testing.T) {
	dataErr := &marketdatacontract.TradingFactsInputError{
		Reason: marketdatacontract.TradingFactsInputPITUnavailable,
		Detail: "no usable security-trading-status revision",
	}
	wrapped := fmt.Errorf("create authorized trading-status facts Snapshot: %w", dataErr)

	mapped := tradingFactsInputNotApplicable(wrapped)
	var applicability *application.InputNotApplicableError
	if !errors.As(mapped, &applicability) {
		t.Fatalf("mapped error %v lost the applicability classification", mapped)
	}
	if applicability.ReasonCode != application.ReasonInputTradingFactsUnavailable {
		t.Fatalf("reason = %q, want %q", applicability.ReasonCode, application.ReasonInputTradingFactsUnavailable)
	}
	// 原始 Data 原因必须在链上，日志才能定位是哪个事实缺口。
	var preserved *marketdatacontract.TradingFactsInputError
	if !errors.As(mapped, &preserved) || preserved.Reason != dataErr.Reason {
		t.Fatalf("mapped error %v did not preserve the Data cause", mapped)
	}
}

func TestTradingFactsInputNotApplicableLeavesOtherErrorsUntouched(t *testing.T) {
	original := errors.New("point-in-time storage query failed")
	if mapped := tradingFactsInputNotApplicable(original); mapped != original {
		t.Fatalf("unrelated error was rewritten: %v", mapped)
	}
	// 未在封闭分类内的原因不得被猜测归类。
	unknown := &marketdatacontract.TradingFactsInputError{Reason: "brand_new_reason"}
	mapped := tradingFactsInputNotApplicable(unknown)
	var applicability *application.InputNotApplicableError
	if errors.As(mapped, &applicability) {
		t.Fatalf("unknown reason was classified as %q", applicability.ReasonCode)
	}
}
