package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

func wrappedQuantInputInapplicable(reasonCode string) error {
	facade := fmt.Errorf("%w: %w", quantapplication.ErrTrendSnapshotQuality, &quantapplication.InputNotApplicableError{ReasonCode: reasonCode})
	return fmt.Errorf("produce authorized Trend Quant Result: %w", facade)
}

func TestQuantInputInapplicableReasonCodeMapping(t *testing.T) {
	cases := []struct {
		reason string
		want   string
	}{
		{quantapplication.ReasonInputPITUnavailable, "stage_input_pit_unavailable"},
		{quantapplication.ReasonInputQualityInvalid, "stage_input_quality_invalid"},
		{quantapplication.ReasonInputCalendarInvalid, "stage_input_calendar_quality_invalid"},
		{quantapplication.ReasonInputCoverageInsufficient, "stage_input_coverage_insufficient"},
		{quantapplication.ReasonInputBarsBelowMinimum, "stage_input_bars_below_minimum"},
		{quantapplication.ReasonInputCoverageBelowPolicy, "stage_input_coverage_below_policy"},
		{quantapplication.ReasonInputBarQualityInvalid, "stage_input_bar_quality_invalid"},
	}
	seen := make(map[string]string, len(cases))
	for _, testCase := range cases {
		code, ok := quantcontract.InputInapplicableReasonCode("stage_", wrappedQuantInputInapplicable(testCase.reason))
		if !ok || code != testCase.want {
			t.Fatalf("reason %q mapped to (%q, %v), want (%q, true)", testCase.reason, code, ok, testCase.want)
		}
		if previous, duplicated := seen[code]; duplicated {
			t.Fatalf("reason %q and %q map to the same Stage code %q", previous, testCase.reason, code)
		}
		seen[code] = testCase.reason
	}
	if code, ok := quantcontract.InputInapplicableReasonCode("stage_", wrappedQuantInputInapplicable("input_brand_new_reason")); !ok || code != "stage_input_not_applicable" {
		t.Fatalf("unknown reason mapped to (%q, %v), want generic fallback", code, ok)
	}
	if code, ok := quantcontract.InputInapplicableReasonCode("stage_", errors.New("boom")); ok || code != "" {
		t.Fatalf("non-applicability error mapped to (%q, %v), want no mapping", code, ok)
	}
	if code, ok := quantcontract.InputInapplicableReasonCode("stage_", nil); ok || code != "" {
		t.Fatalf("nil error mapped to (%q, %v), want no mapping", code, ok)
	}
	if code, ok := quantcontract.InputInapplicableReasonCode("stage_", quantapplication.ErrTrendSnapshotQuality); ok || code != "" {
		t.Fatalf("reasonless quality error mapped to (%q, %v), want no mapping", code, ok)
	}
}

func TestQuantTrendStageExecutorMapsInputInapplicableReason(t *testing.T) {
	adapter := validQuantTrendStageAdapterStub(t)
	adapter.err = wrappedQuantInputInapplicable(quantapplication.ReasonInputCoverageBelowPolicy)
	result, err := (quantTrendStageExecutor{adapter: adapter}).ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		StageCode: quantstage.TrendStageCode, Parameters: validQuantTrendStageParameters(),
		SystemAsOf: time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC), ResourcePolicy: validQuantTrendStagePolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.AttemptStatus != stageport.AttemptFailed || result.StageStatus != stageport.StageFailed || result.ProviderResult != nil {
		t.Fatalf("inapplicable input must fail without an output: %+v", result)
	}
	if !reflect.DeepEqual(result.ReasonCodes, []string{"quant_trend_input_coverage_below_policy"}) {
		t.Fatalf("ReasonCodes = %v, want the exact applicability reason", result.ReasonCodes)
	}
}

func TestQuantFactorStageExecutorMapsInputInapplicableReason(t *testing.T) {
	adapter := validQuantFactorStageAdapterStub()
	adapter.err = wrappedQuantInputInapplicable(quantapplication.ReasonInputPITUnavailable)
	result, err := (quantFactorStageExecutor{adapter: adapter}).ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		StageCode: quantstage.FactorStageCode, Parameters: validQuantFactorStageParameters(),
		SystemAsOf: time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC), ResourcePolicy: validQuantFactorStagePolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.ReasonCodes, []string{"quant_factor_input_pit_unavailable"}) {
		t.Fatalf("ReasonCodes = %v, want quant_factor_input_pit_unavailable", result.ReasonCodes)
	}
}

func TestQuantSMA20StageExecutorMapsInputInapplicableReason(t *testing.T) {
	adapter := &quantSMA20StageAdapterStub{err: wrappedQuantInputInapplicable(quantapplication.ReasonInputBarsBelowMinimum)}
	result, err := (quantSMA20StageExecutor{adapter: adapter}).ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		StageCode:  quantstage.SMA20StageCode,
		Parameters: json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`),
		SystemAsOf: time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC), ResourcePolicy: validQuantSMA20StagePolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.ReasonCodes, []string{"quant_sma20_input_bars_below_minimum"}) {
		t.Fatalf("ReasonCodes = %v, want quant_sma20_input_bars_below_minimum", result.ReasonCodes)
	}
}
