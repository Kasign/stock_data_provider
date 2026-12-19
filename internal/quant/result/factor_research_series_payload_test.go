package result

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/manifest"
	researchfactor "example.com/stock-analysis-flow/internal/quant/research/factor"
)

func seriesString(value string) *string { return &value }

func validFactorResearchSeriesPayload(t *testing.T) FactorResearchSeriesPayload {
	t.Helper()
	dates := []string{"2026-11-23", "2026-11-24", "2026-11-25"}
	ics := []float64{0.2, -0.1, 0.3}
	lows := []string{"0.010000000000", "0.020000000000", "0.030000000000"}
	highs := []string{"0.030000000000", "0.040000000000", "0.050000000000"}
	decisions := make([]FactorResearchSeriesDecision, 0, len(dates))
	icInputs := make([]researchfactor.ICObservation, 0, len(dates))
	groupInputs := make([]researchfactor.DatedGroupReturnObservation, 0, len(dates))
	for index, date := range dates {
		start := time.Date(2026, 11, 26+index, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		end := time.Date(2026, 12, 2+index, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		decisions = append(decisions, FactorResearchSeriesDecision{
			DecisionDate: date, DecisionAsOf: date + "T07:59:59Z",
			ForwardReturnStartDate: start, ForwardReturnEndDate: end,
			SampleCount: 4, RankICStatus: "completed", RankIC: &ics[index],
			GroupReturnStatus: "completed",
			Groups: []FactorResearchGroupReturn{
				{Group: 1, SampleCount: 2, Return: seriesString(lows[index])},
				{Group: 2, SampleCount: 2, Return: seriesString(highs[index])},
			},
			TopBottomSpread: seriesString("0.020000000000"),
			Exclusions:      []FactorResearchExclusion{},
		})
		icInputs = append(icInputs, researchfactor.ICObservation{DecisionDate: date, RankIC: ics[index]})
		groupInputs = append(groupInputs, researchfactor.DatedGroupReturnObservation{
			DecisionDate: date,
			Groups: []researchfactor.GroupReturn{
				{Group: 1, SampleCount: 2, Return: seriesString(lows[index])},
				{Group: 2, SampleCount: 2, Return: seriesString(highs[index])},
			},
			TopBottomSpread: seriesString("0.020000000000"),
		})
	}
	ic, err := researchfactor.AnalyzeICSeries(icInputs)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := researchfactor.AnalyzeGroupReturnSeries(groupInputs)
	if err != nil {
		t.Fatal(err)
	}
	value := FactorResearchSeriesPayload{
		FactorCode:               "momentum_20d",
		BatchSnapshotRef:         "data_snapshot_batch:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ForwardReturnTradingDays: 5, ResearchSystemAsOf: "2026-12-10T16:00:00Z",
		GroupCount: 2, DecisionCount: len(decisions), Decisions: decisions,
		ICSeries: &FactorResearchSeriesICSummary{
			SampleCount: ic.SampleCount, Mean: ic.Mean, SampleStdDev: ic.SampleStdDev,
			PositiveRatio: ic.PositiveRatio, ICIR: cloneFloatPointer(ic.ICIR),
			FirstDecisionDate: ic.FirstDecisionDate, LastDecisionDate: ic.LastDecisionDate,
		},
		GroupReturnSeries: FactorResearchSeriesGroupReturnSummary{
			Groups: []FactorResearchSeriesGroupSummary{
				{Group: 1, DecisionCount: groups.Groups[0].DecisionCount, MeanReturn: cloneStringPointer(groups.Groups[0].MeanReturn)},
				{Group: 2, DecisionCount: groups.Groups[1].DecisionCount, MeanReturn: cloneStringPointer(groups.Groups[1].MeanReturn)},
			},
			TopBottomSpreadDecisionCount: groups.TopBottomSpreadDecisionCount,
			MeanTopBottomSpread:          cloneStringPointer(groups.MeanTopBottomSpread),
		},
	}
	result, err := NewFactorResearchSeriesPayload(value)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestFactorResearchSeriesPayloadRoundTripsAndUsesSingleBatchSnapshot(t *testing.T) {
	payload := validFactorResearchSeriesPayload(t)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePayload("factor_research_series", "1.0.0", raw)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := decoded.(FactorResearchSeriesPayload)
	if !ok || got.Summary().DecisionCount != 3 {
		t.Fatalf("decoded payload = %#v", decoded)
	}

	asOf, _ := time.Parse(time.RFC3339Nano, payload.ResearchSystemAsOf)
	record, err := BuildRecord(manifest.Input{
		ResultType: "factor_research_series", Scope: "market", Period: "5d",
		QualityStatus: "valid", ResultStatus: "completed",
		SchemaVersion: EnvelopeSchemaVersion, PayloadSchemaVersion: "1.0.0",
		AlgorithmVersion:     "factor-research-series.v1",
		ParameterFingerprint: "sha256:factor-research-series-parameters",
		SystemAsOf:           asOf, InputSnapshotRefs: []string{payload.BatchSnapshotRef},
	}, payload)
	if err != nil {
		t.Fatalf("BuildRecord: %v", err)
	}
	if !reflect.DeepEqual(record.Manifest.InputSnapshotRefs, []string{payload.BatchSnapshotRef}) {
		t.Fatalf("Manifest must contain only the parent BatchSnapshotRef: %#v", record.Manifest.InputSnapshotRefs)
	}
	repository := NewMemoryRepository()
	if err := repository.Save(context.Background(), record); err != nil {
		t.Fatalf("Save: %v", err)
	}
	envelope, err := BuildEnvelope(record.Manifest, "authorization-ref:series", payload)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip Envelope
	if err := json.Unmarshal(encoded, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if err := roundTrip.ValidateAgainstManifest(record.Manifest); err != nil {
		t.Fatalf("ValidateAgainstManifest: %v", err)
	}
}

func TestFactorResearchSeriesKeepsInsufficientDecisionDates(t *testing.T) {
	value := validFactorResearchSeriesPayload(t)
	value.Decisions[1].SampleCount = 1
	value.Decisions[1].RankICStatus = "insufficient_sample"
	value.Decisions[1].RankIC = nil
	value.Decisions[1].GroupReturnStatus = "insufficient_sample"
	value.Decisions[1].Groups = []FactorResearchGroupReturn{{Group: 1}, {Group: 2}}
	value.Decisions[1].TopBottomSpread = nil
	icInputs := []researchfactor.ICObservation{
		{DecisionDate: value.Decisions[0].DecisionDate, RankIC: *value.Decisions[0].RankIC},
		{DecisionDate: value.Decisions[2].DecisionDate, RankIC: *value.Decisions[2].RankIC},
	}
	ic, err := researchfactor.AnalyzeICSeries(icInputs)
	if err != nil {
		t.Fatal(err)
	}
	value.ICSeries = &FactorResearchSeriesICSummary{
		SampleCount: ic.SampleCount, Mean: ic.Mean, SampleStdDev: ic.SampleStdDev,
		PositiveRatio: ic.PositiveRatio, ICIR: cloneFloatPointer(ic.ICIR),
		FirstDecisionDate: ic.FirstDecisionDate, LastDecisionDate: ic.LastDecisionDate,
	}
	groupInputs := make([]researchfactor.DatedGroupReturnObservation, 0, len(value.Decisions))
	for _, day := range value.Decisions {
		groupInputs = append(groupInputs, researchfactor.DatedGroupReturnObservation{
			DecisionDate: day.DecisionDate, Groups: toResearchGroupReturns(day.Groups),
			TopBottomSpread: cloneStringPointer(day.TopBottomSpread),
		})
	}
	groups, err := researchfactor.AnalyzeGroupReturnSeries(groupInputs)
	if err != nil {
		t.Fatal(err)
	}
	value.GroupReturnSeries = FactorResearchSeriesGroupReturnSummary{
		Groups: []FactorResearchSeriesGroupSummary{
			{Group: 1, DecisionCount: groups.Groups[0].DecisionCount, MeanReturn: cloneStringPointer(groups.Groups[0].MeanReturn)},
			{Group: 2, DecisionCount: groups.Groups[1].DecisionCount, MeanReturn: cloneStringPointer(groups.Groups[1].MeanReturn)},
		},
		TopBottomSpreadDecisionCount: groups.TopBottomSpreadDecisionCount,
		MeanTopBottomSpread:          cloneStringPointer(groups.MeanTopBottomSpread),
	}
	if _, err := NewFactorResearchSeriesPayload(value); err != nil {
		t.Fatalf("valid series with an insufficient decision date was rejected: %v", err)
	}
}

func TestFactorResearchSeriesRejectsInconsistentSummariesAndManifest(t *testing.T) {
	base := validFactorResearchSeriesPayload(t)
	mutations := []struct {
		name   string
		mutate func(*FactorResearchSeriesPayload)
	}{
		{"duplicate date", func(v *FactorResearchSeriesPayload) { v.Decisions[1].DecisionDate = v.Decisions[0].DecisionDate }},
		{"missing date row", func(v *FactorResearchSeriesPayload) {
			v.Decisions = v.Decisions[:2]
			v.DecisionCount = 3
		}},
		{"future decision timestamp", func(v *FactorResearchSeriesPayload) { v.Decisions[0].DecisionAsOf = "2026-11-23T16:00:00Z" }},
		{"unknown IC status", func(v *FactorResearchSeriesPayload) { v.Decisions[0].RankICStatus = "unknown" }},
		{"incorrect IC summary", func(v *FactorResearchSeriesPayload) { v.ICSeries.Mean = 0.99 }},
		{"incorrect group mean", func(v *FactorResearchSeriesPayload) {
			v.GroupReturnSeries.Groups[0].MeanReturn = seriesString("0.990000000000")
		}},
		{"daily spread does not match endpoint returns", func(v *FactorResearchSeriesPayload) {
			v.Decisions[0].TopBottomSpread = seriesString("0.030000000000")
		}},
		{"missing batch reference", func(v *FactorResearchSeriesPayload) { v.BatchSnapshotRef = "" }},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			value := cloneFactorResearchSeriesPayload(base)
			tc.mutate(&value)
			if _, err := NewFactorResearchSeriesPayload(value); !errors.Is(err, ErrInvalidFactorResearchSeriesPayload) {
				t.Fatalf("error = %v", err)
			}
		})
	}
	payload := validFactorResearchSeriesPayload(t)
	asOf, _ := time.Parse(time.RFC3339Nano, payload.ResearchSystemAsOf)
	_, err := BuildRecord(manifest.Input{
		ResultType: "factor_research_series", Scope: "market", Period: "5d",
		QualityStatus: "valid", ResultStatus: "completed",
		SchemaVersion: EnvelopeSchemaVersion, PayloadSchemaVersion: "1.0.0",
		AlgorithmVersion: "factor-research-series.v1", ParameterFingerprint: "sha256:series-parameters",
		SystemAsOf: asOf, InputSnapshotRefs: []string{"child-snapshot-not-parent"},
	}, payload)
	if !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("BuildRecord must reject child snapshot refs: %v", err)
	}
}

func TestDecodeFactorResearchSeriesRejectsMissingFieldsAndUnknownVersion(t *testing.T) {
	payload := validFactorResearchSeriesPayload(t)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "batch_snapshot_ref")
	missing, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeFactorResearchSeriesPayload(missing); !errors.Is(err, ErrInvalidFactorResearchSeriesPayload) {
		t.Fatalf("missing batch_snapshot_ref error = %v", err)
	}
	if _, err := DecodePayload("factor_research_series", "9.9.9", raw); !errors.Is(err, ErrUnsupportedPayload) {
		t.Fatalf("unknown version error = %v", err)
	}
}

func TestFactorResearchSeriesPayloadMatchesGolden(t *testing.T) {
	payload := validFactorResearchSeriesPayload(t)
	path := filepath.Join("..", "..", "..", "doc", "quant", "golden", "result", "factor-research-series-1.0.0.golden.json")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read series golden: %v", err)
	}
	var golden FactorResearchSeriesPayload
	if err := json.Unmarshal(content, &golden); err != nil {
		t.Fatalf("decode series golden: %v", err)
	}
	if !reflect.DeepEqual(payload, golden) {
		t.Fatalf("series payload differs from golden: got=%+v want=%+v", payload, golden)
	}
}
