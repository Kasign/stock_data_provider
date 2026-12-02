package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
)

var (
	quantFactorTestResultID    = "quant_result:sha256:" + strings.Repeat("a", 64)
	quantFactorTestSnapshotRef = "data_snapshot:sha256:" + strings.Repeat("b", 64)
)

type quantFactorStageAdapterStub struct {
	request quantstage.FactorRequest
	output  quantstage.FactorOutput
	quality quantstage.FactorQualitySummary
	err     error
	calls   int
}

func (stub *quantFactorStageAdapterStub) Execute(
	_ context.Context,
	request quantstage.FactorRequest,
) (quantstage.FactorOutput, quantstage.FactorQualitySummary, error) {
	stub.calls++
	stub.request = request
	return stub.output, stub.quality, stub.err
}

func validQuantFactorStageAdapterStub() *quantFactorStageAdapterStub {
	return &quantFactorStageAdapterStub{
		output: quantstage.FactorOutput{
			SchemaVersion:      quantstage.FactorSchemaVersion,
			ResultID:           quantFactorTestResultID,
			SnapshotRef:        quantFactorTestSnapshotRef,
			MetricCode:         "ma20_distance",
			Value:              json.RawMessage(`"0.904761904762"`),
			Unit:               "ratio",
			Period:             "20d",
			MetricStatus:       "available",
			SampleCount:        20,
			TradeDate:          "2026-10-30",
			SystemAsOf:         "2026-11-20T08:00:00Z",
			QualityStatus:      "valid",
			ResultStatus:       "completed",
			CalculationVersion: "1.0.0",
		},
		quality: quantstage.FactorQualitySummary{
			SchemaVersion: quantstage.FactorQualitySchemaVersion,
			MetricCode:    "ma20_distance",
			QualityStatus: "valid", CalendarQualityStatus: "valid",
			ExpectedTradingDays: 20, ObservedBars: 20, MinimumRequiredBars: 20, CoverageSufficient: true,
		},
	}
}

func validQuantFactorStagePolicy(t *testing.T) resourcepolicy.Snapshot {
	t.Helper()
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	policy, err := policies.Resolve(resourcepolicy.QuantDailyBarsProvidersRef, []string{quantstage.QuantProviderCode})
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func validQuantFactorStageParameters() json.RawMessage {
	return json.RawMessage(`{"factor_code":"ma20_distance","symbol":"600036.SH","start_date":"2026-10-01","end_date":"2026-10-30","limit":20}`)
}
