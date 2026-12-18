package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/quant/metric"
	"example.com/stock-analysis-flow/internal/quant/trend"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
)

var (
	quantTrendTestResultID    = "quant_result:sha256:" + strings.Repeat("d", 64)
	quantTrendTestSnapshotRef = "data_snapshot:sha256:" + strings.Repeat("e", 64)
)

type quantTrendStageAdapterStub struct {
	request quantstage.TrendRequest
	output  quantstage.TrendOutput
	quality quantstage.TrendQualitySummary
	err     error
	calls   int
}

func (stub *quantTrendStageAdapterStub) Execute(_ context.Context, request quantstage.TrendRequest) (quantstage.TrendOutput, quantstage.TrendQualitySummary, error) {
	stub.calls++
	stub.request = request
	return stub.output, stub.quality, stub.err
}

func quantTrendEvidence(t *testing.T, values [4]string, longAvailable bool) []metric.Metric {
	t.Helper()
	codes := [4]string{"ma20_distance", "momentum_5d", "momentum_20d", "momentum_60d"}
	periods := [4]string{"20d", "5d", "20d", "60d"}
	samples := [4]int{20, 6, 21, 61}
	evidence := make([]metric.Metric, 4)
	for index := range codes {
		value := json.RawMessage(`"` + values[index] + `"`)
		status := metric.StatusAvailable
		sampleCount := samples[index]
		if index == 3 && !longAvailable {
			value = json.RawMessage("null")
			status = metric.StatusInsufficientData
			sampleCount = 30
		}
		evidence[index] = metric.Metric{
			MetricCode: codes[index], Value: value, Unit: "ratio", Period: periods[index],
			SystemAsOf: "2026-11-20T08:00:00Z", QualityStatus: metric.QualityValid,
			MetricStatus: status, CalculationVersion: "1.0.0", SampleCount: &sampleCount,
			LowerBound: json.RawMessage("null"), UpperBound: json.RawMessage("null"),
		}
	}
	return evidence
}

func validQuantTrendStageAdapterStub(t *testing.T) *quantTrendStageAdapterStub {
	t.Helper()
	return &quantTrendStageAdapterStub{
		output: quantstage.TrendOutput{
			SchemaVersion: quantstage.TrendSchemaVersion, ResultID: quantTrendTestResultID,
			SnapshotRef: quantTrendTestSnapshotRef, ResultStatus: "completed",
			Result: trend.Result{
				TrendCode: trend.CloseTrendCode, Direction: trend.DirectionBullish,
				Phase: trend.PhaseUnknown, Period: trend.CloseTrendPeriod,
				EvidenceMetrics: quantTrendEvidence(t, [4]string{"0.0325", "0.011", "0.048", "0.092"}, true),
				ConflictRefs:    []string{}, QualityStatus: trend.QualityValid,
				SystemAsOf: "2026-11-20T08:00:00Z", AlgorithmVersion: trend.CloseTrendAlgorithmVersion,
			},
		},
		quality: quantstage.TrendQualitySummary{
			SchemaVersion: quantstage.TrendQualitySchemaVersion, TrendCode: trend.CloseTrendCode,
			QualityStatus: "valid", ResultQualityStatus: "valid", CalendarQualityStatus: "valid",
			ExpectedTradingDays: 61, ObservedBars: 61, MinimumRequiredBars: 20, CoverageSufficient: true,
		},
	}
}

func validQuantTrendStageParameters() json.RawMessage {
	return json.RawMessage(`{"symbol":"600036.SH","start_date":"2026-05-01","end_date":"2026-10-30","limit":61}`)
}
