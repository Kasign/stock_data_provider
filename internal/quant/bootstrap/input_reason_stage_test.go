package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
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
		{quantapplication.ReasonInputTradingFactsUnavailable, "stage_input_trading_facts_unavailable"},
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
	if result.AttemptStatus != stageport.AttemptFailed || result.StageStatus != stageport.StageBlocked || result.ProviderResult != nil {
		t.Fatalf("inapplicable input must block without an output: %+v", result)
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
	if result.StageStatus != stageport.StageBlocked || result.ProviderResult != nil {
		t.Fatalf("input gap must block without an output: %+v", result)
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
	if result.StageStatus != stageport.StageBlocked || result.ProviderResult != nil {
		t.Fatalf("input gap must block without an output: %+v", result)
	}
}

// TestQuantRiskStageExecutorMapsTradingFactsInputGap 覆盖现场故障：
// 交易状态 PIT 没有可用 revision 时，Risk 必须给出精确原因码，
// 而不是笼统的 quant_risk_execution_failed。
func TestQuantRiskStageExecutorMapsTradingFactsInputGap(t *testing.T) {
	adapter := validQuantRiskStageAdapterStub()
	// 模拟 Stage 层的真实输出：Data 分类错误已被投影为 InputNotApplicableError，
	// 且原始原因仍在链上。Executor 必须把 risk 前缀映射成稳定 reason code。
	dataErr := &marketdatacontract.TradingFactsInputError{
		Reason: marketdatacontract.TradingFactsInputPITUnavailable,
		Detail: "no usable security-trading-status revision was recorded",
	}
	stageErr := fmt.Errorf("%w: %w", &quantapplication.InputNotApplicableError{
		ReasonCode: quantapplication.ReasonInputTradingFactsUnavailable,
	}, dataErr)
	adapter.err = fmt.Errorf("create authorized trading-status facts Snapshot: %w", stageErr)
	result, err := (quantRiskStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:  quantstage.RiskStageCode,
			Parameters: validQuantRiskStageParameters(),
			SystemAsOf: time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.AttemptStatus != stageport.AttemptFailed || result.StageStatus != stageport.StageBlocked || result.ProviderResult != nil {
		t.Fatalf("input gap must block without an output: %+v", result)
	}
	if !reflect.DeepEqual(result.ReasonCodes, []string{"quant_risk_input_trading_facts_unavailable"}) {
		t.Fatalf("ReasonCodes = %v, want quant_risk_input_trading_facts_unavailable", result.ReasonCodes)
	}
}

func TestQuantRiskStageExecutorKeepsStorageFailureAsExecutionFailed(t *testing.T) {
	adapter := validQuantRiskStageAdapterStub()
	adapter.err = errors.New("point-in-time storage query failed: connection refused")
	result, err := (quantRiskStageExecutor{adapter: adapter}).ExecuteStage(
		context.Background(), stageport.StageExecutionRequest{
			StageCode:  quantstage.RiskStageCode,
			Parameters: validQuantRiskStageParameters(),
			SystemAsOf: time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.ReasonCodes, []string{"quant_risk_execution_failed"}) {
		t.Fatalf("ReasonCodes = %v, want the frozen execution_failed code", result.ReasonCodes)
	}
	if result.StageStatus != stageport.StageFailed {
		t.Fatalf("storage failure must stay a failed Stage, got %+v", result)
	}
}

// TestQuantStageExecutionFailureIsLoggedWithoutLeakingInternals 固定住失败可观测性：
// 对外 reason code 仍是冻结枚举内的 execution_failed，底层错误只进服务端日志。
// 没有这条日志，四个 Stage 同时失败时无法区分"输入缺失"与"基础设施故障"。
func TestQuantStageExecutionFailureIsLoggedWithoutLeakingInternals(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	adapter := &quantSMA20StageAdapterStub{err: errors.New("database is unreachable")}
	result, err := (quantSMA20StageExecutor{adapter: adapter}).ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		StageCode:  quantstage.SMA20StageCode,
		RunRef:     "run:observability",
		StageRef:   "stage:observability",
		AttemptRef: "attempt:observability",
		Parameters: json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`),
		SystemAsOf: time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC), ResourcePolicy: validQuantSMA20StagePolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.ReasonCodes, []string{"quant_sma20_execution_failed"}) {
		t.Fatalf("ReasonCodes = %v, want the frozen execution_failed code", result.ReasonCodes)
	}
	output := logged.String()
	for _, expected := range []string{
		"stage_code=quant.sma20",
		"reason_code=quant_sma20_execution_failed",
		"run_ref=run:observability",
		"stage_ref=stage:observability",
		"attempt_ref=attempt:observability",
		"database is unreachable",
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("failure log is missing %q: %s", expected, output)
		}
	}
}

// TestQuantStageBlockedPersistsDiagnosticDetails 锁定诊断落库路径：输入不适用时，
// quantStageBlocked 必须把"请求参数（含日期区间）+ system_as_of + 输入质量事实"
// 序列化进 DiagnosticRefs，使诊断 JSON 能还原请求了哪天数据、系统按哪天算、
// 日历/覆盖率实际是什么状态，而不是只剩一个 reason code。
func TestQuantStageBlockedPersistsDiagnosticDetails(t *testing.T) {
	details := &quantapplication.InputQualityFacts{
		PITEvidenceAvailable:    true,
		SnapshotQuality:         "valid",
		CalendarQuality:         "degraded",
		CoverageSufficient:      true,
		ObservedBars:            21,
		MinimumRequiredBars:     21,
		CoverageAtOrAbovePolicy: true,
		BarQualities:            []string{"valid"},
		Symbol:                  "600150.SH",
		SnapshotRef:             "snapshot:diag",
		StartDate:               "2026-11-01",
		EndDate:                 "2026-12-04",
		SystemAsOf:              "2026-12-06T03:57:25Z",
		TradingCalendarRef:      "calendar:diag",
	}
	cause := fmt.Errorf("%w: %w", quantapplication.ErrTrendSnapshotQuality,
		&quantapplication.InputNotApplicableError{
			ReasonCode: quantapplication.ReasonInputCalendarInvalid,
			Details:    details,
		})

	request := stageport.StageExecutionRequest{
		StageCode:  quantstage.TrendStageCode,
		Parameters: json.RawMessage(`{"symbol":"600150.SH","start_date":"2026-10-08","end_date":"2026-12-04","limit":61}`),
		SystemAsOf: time.Date(2026, 12, 6, 3, 57, 25, 0, time.UTC),
	}
	result := quantStageBlocked(request, "quant_trend_input_calendar_quality_invalid", cause)

	if result.StageStatus != stageport.StageBlocked {
		t.Fatalf("StageStatus = %v, want blocked", result.StageStatus)
	}
	if len(result.DiagnosticRefs) != 1 {
		t.Fatalf("DiagnosticRefs = %v, want exactly one diagnostic entry", result.DiagnosticRefs)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(result.DiagnosticRefs[0]), &decoded); err != nil {
		t.Fatalf("diagnostic ref must be a JSON object: %v (raw=%s)", err, result.DiagnosticRefs[0])
	}
	if decoded["reason_code"] != "quant_trend_input_calendar_quality_invalid" {
		t.Fatalf("diagnostic reason_code = %v", decoded["reason_code"])
	}
	if decoded["system_as_of"] != "2026-12-06T03:57:25Z" {
		t.Fatalf("diagnostic system_as_of = %v", decoded["system_as_of"])
	}
	params, ok := decoded["parameters"].(map[string]any)
	if !ok {
		t.Fatalf("diagnostic parameters missing or not an object: %s", result.DiagnosticRefs[0])
	}
	if params["start_date"] != "2026-10-08" || params["end_date"] != "2026-12-04" {
		t.Fatalf("diagnostic parameters carry wrong date range: %v", params)
	}
	quality, ok := decoded["input_quality"].(map[string]any)
	if !ok {
		t.Fatalf("diagnostic input_quality missing or not an object: %s", result.DiagnosticRefs[0])
	}
	if quality["calendar_quality"] != "degraded" {
		t.Fatalf("diagnostic input_quality.calendar_quality = %v", quality["calendar_quality"])
	}
}
