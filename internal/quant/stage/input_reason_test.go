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


func TestCloseSeriesInputNotApplicablePreservesStructuredInputDetails(t *testing.T) {
	dataErr := &marketdatacontract.CloseSeriesInputError{
		Reason: marketdatacontract.CloseSeriesInputCalendarInvalid,
		Diagnostics: &marketdatacontract.CloseSeriesInputDetails{
			Symbol: "600396.SH", StartDate: "2026-10-18", EndDate: "2026-12-16",
			SystemAsOf: "2026-12-16T15:59:59Z", PITEvidenceAvailable: true,
			SnapshotQuality: "degraded", CalendarQuality: "degraded",
			CoverageBasis: "weekday_estimate", CoverageSufficient: true,
			ObservedBars: 6, MinimumRequiredBars: 5, ExpectedTradingDays: 20,
			RequestedLimit: 6, ExpectedSampleBars: 6,
			SnapshotWarnings: []string{"calendar_snapshot_unavailable"},
		},
	}
	mapped := closeSeriesInputNotApplicable(dataErr)
	var applicability *application.InputNotApplicableError
	if !errors.As(mapped, &applicability) || applicability.Details == nil {
		t.Fatalf("mapped error lost structured input details: %v", mapped)
	}
	got := applicability.Details
	if got.Symbol != "600396.SH" || got.StartDate != "2026-10-18" ||
		got.SystemAsOf != "2026-12-16T15:59:59Z" || got.CalendarQuality != "degraded" ||
		got.CoverageBasis != "weekday_estimate" || got.ObservedBars != 6 ||
		got.ExpectedTradingDays != 20 || got.TradingCalendarRef != "" ||
		len(got.CoverageWarnings) != 0 {
		t.Fatalf("structured input details were not preserved: %+v", got)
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

func TestOrderBookAndLimitPoolInputNotApplicableMapDataReasons(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		mapper func(error) error
		want   string
	}{
		{
			name: "order book unavailable",
			err: &marketdatacontract.OrderBookFactsInputError{
				Reason: marketdatacontract.OrderBookFactsInputSourceUnavailable,
			},
			mapper: orderBookFactsInputNotApplicable,
			want:   application.ReasonInputOrderBookUnavailable,
		},
		{
			name: "order book incomplete",
			err: &marketdatacontract.OrderBookFactsInputError{
				Reason: marketdatacontract.OrderBookFactsInputSourceIncomplete,
			},
			mapper: orderBookFactsInputNotApplicable,
			want:   application.ReasonInputOrderBookIncomplete,
		},
		{
			name: "limit pool unavailable",
			err: &marketdatacontract.LimitPoolFactsInputError{
				Reason: marketdatacontract.LimitPoolFactsInputSourceUnavailable,
			},
			mapper: limitPoolFactsInputNotApplicable,
			want:   application.ReasonInputLimitPoolUnavailable,
		},
		{
			name: "limit pool incomplete",
			err: &marketdatacontract.LimitPoolFactsInputError{
				Reason: marketdatacontract.LimitPoolFactsInputSourceIncomplete,
			},
			mapper: limitPoolFactsInputNotApplicable,
			want:   application.ReasonInputLimitPoolIncomplete,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mapped := tc.mapper(fmt.Errorf("create facts: %w", tc.err))
			var applicability *application.InputNotApplicableError
			if !errors.As(mapped, &applicability) || applicability.ReasonCode != tc.want {
				t.Fatalf("mapped = %v, want reason %q", mapped, tc.want)
			}
		})
	}
}

func TestOrderBookAndLimitPoolInputNotApplicableDoNotHideInfrastructureErrors(t *testing.T) {
	original := errors.New("snapshot storage failed")
	for _, mapper := range []func(error) error{orderBookFactsInputNotApplicable, limitPoolFactsInputNotApplicable} {
		if got := mapper(original); got != original {
			t.Fatalf("infrastructure error was rewritten: %v", got)
		}
	}
}
