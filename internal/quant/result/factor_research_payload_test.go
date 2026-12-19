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
)

func stringPointer(value string) *string { return &value }

func validFactorResearchPayload(t *testing.T) FactorResearchPayload {
	t.Helper()
	rankIC := 0.625
	value, err := NewFactorResearchPayload(FactorResearchPayload{
		FactorCode:               "momentum_20d",
		SnapshotRef:              "data_snapshot:sha256:abc",
		ForwardReturnTradingDays: 5,
		DecisionDate:             "2026-11-23",
		DecisionAsOf:             "2026-11-23T07:59:59Z",
		ResearchSystemAsOf:       "2026-11-30T16:00:00Z",
		ForwardReturnStartDate:   "2026-11-24",
		ForwardReturnEndDate:     "2026-11-30",
		SampleCount:              20,
		RankICStatus:             "completed",
		RankIC:                   &rankIC,
		GroupCount:               3,
		GroupReturnStatus:        "completed",
		Groups: []FactorResearchGroupReturn{
			{Group: 1, SampleCount: 7, Return: stringPointer("0.010000000000")},
			{Group: 2, SampleCount: 7, Return: stringPointer("0.020000000000")},
			{Group: 3, SampleCount: 6, Return: stringPointer("0.030000000000")},
		},
		TopBottomSpread: stringPointer("0.020000000000"),
		Exclusions: []FactorResearchExclusion{
			{Symbol: "600001.SH", ReasonCode: "feature_window_unavailable"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestFactorResearchPayloadIsRegisteredAndRoundTrips(t *testing.T) {
	payload := validFactorResearchPayload(t)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePayload("factor_research", "3.0.0", raw)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := decoded.(FactorResearchPayload)
	if !ok || got.Summary().SampleCount != 20 ||
		got.Summary().RankIC == nil || *got.Summary().RankIC != 0.625 {
		t.Fatalf("decoded factor research payload = %#v", decoded)
	}
	if _, err := DecodePayload("factor_research", "9.9.9", raw); !errors.Is(err, ErrUnsupportedPayload) {
		t.Fatalf("unsupported schema error = %v", err)
	}
}

func TestFactorResearchRecordPersistsThroughExistingResultRepositoryPort(t *testing.T) {
	payload := validFactorResearchPayload(t)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	asOf, _ := time.Parse(time.RFC3339Nano, payload.ResearchSystemAsOf)
	record, err := BuildRecord(manifest.Input{
		ResultType:           "factor_research",
		Scope:                "market",
		Period:               "5d",
		QualityStatus:        "valid",
		ResultStatus:         "completed",
		SchemaVersion:        EnvelopeSchemaVersion,
		PayloadSchemaVersion: "3.0.0",
		AlgorithmVersion:     "factor-research.v2",
		ParameterFingerprint: "sha256:factor-research-params",
		SystemAsOf:           asOf,
		InputSnapshotRefs:    []string{payload.SnapshotRef},
	}, payload)
	if err != nil {
		t.Fatalf("BuildRecord: %v (payload bytes %s)", err, raw)
	}
	repository := NewMemoryRepository()
	if err := repository.Save(context.Background(), record); err != nil {
		t.Fatalf("Save: %v", err)
	}
}

func TestFactorResearchPayloadRejectsPITAndStatisticErrors(t *testing.T) {
	base := validFactorResearchPayload(t)
	mutations := []struct {
		name   string
		mutate func(*FactorResearchPayload)
	}{
		{"future decision data", func(value *FactorResearchPayload) {
			value.DecisionAsOf = "2026-11-23T16:00:00Z"
		}},
		{"outcome overlaps decision", func(value *FactorResearchPayload) {
			value.ForwardReturnStartDate = value.DecisionDate
		}},
		{"research cutoff before outcome", func(value *FactorResearchPayload) {
			value.ResearchSystemAsOf = "2026-11-25T16:00:00Z"
		}},
		{"rank ic out of range", func(value *FactorResearchPayload) {
			rankIC := 1.1
			value.RankIC = &rankIC
		}},
		{"sample missing statistic", func(value *FactorResearchPayload) {
			value.RankIC = nil
		}},
		{"undefined rank ic with numeric value", func(value *FactorResearchPayload) {
			value.RankICStatus = "undefined"
		}},
		{"completed rank ic without numeric value", func(value *FactorResearchPayload) {
			value.RankICStatus = "completed"
			value.RankIC = nil
		}},
		{"duplicate exclusions", func(value *FactorResearchPayload) {
			value.Exclusions = append(value.Exclusions, value.Exclusions[0])
		}},
		{"missing exclusions", func(value *FactorResearchPayload) {
			value.Exclusions = nil
		}},
	}
	for _, testCase := range mutations {
		t.Run(testCase.name, func(t *testing.T) {
			value := cloneFactorResearchPayload(base)
			testCase.mutate(&value)
			if _, err := NewFactorResearchPayload(value); !errors.Is(err, ErrInvalidFactorResearchPayload) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestFactorResearchInsufficientSampleHasNoRankIC(t *testing.T) {
	value := validFactorResearchPayload(t)
	value.SampleCount = 2
	value.RankICStatus = "insufficient_sample"
	value.RankIC = nil
	value.GroupReturnStatus = "insufficient_sample"
	value.Groups = []FactorResearchGroupReturn{{Group: 1}, {Group: 2}, {Group: 3}}
	value.TopBottomSpread = nil
	if _, err := NewFactorResearchPayload(value); err != nil {
		t.Fatalf("insufficient sample payload rejected: %v", err)
	}
}

func TestFactorResearchRecordRejectsManifestMismatch(t *testing.T) {
	payload := validFactorResearchPayload(t)
	input := manifest.Input{
		ResultType:           "factor_research",
		Scope:                "market",
		Period:               "10d",
		QualityStatus:        "valid",
		ResultStatus:         "completed",
		SchemaVersion:        EnvelopeSchemaVersion,
		PayloadSchemaVersion: "1.0.0",
		AlgorithmVersion:     "rank-ic.v1",
		ParameterFingerprint: "sha256:factor-research-params",
		SystemAsOf:           time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC),
		InputSnapshotRefs:    []string{"different_snapshot"},
	}
	if _, err := BuildRecord(input, payload); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("BuildRecord() error = %v, want ErrInvalidEnvelope", err)
	}
}

func TestFactorResearchPayloadMatchesGolden(t *testing.T) {
	payload := validFactorResearchPayload(t)
	path := filepath.Join("..", "..", "..", "doc", "quant", "golden", "result", "factor-research-group-returns-3.0.0.golden.json")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read factor research golden: %v", err)
	}
	var golden FactorResearchPayload
	if err := json.Unmarshal(content, &golden); err != nil {
		t.Fatalf("decode factor research golden: %v", err)
	}
	if !reflect.DeepEqual(payload, golden) {
		t.Fatalf("factor research payload differs from golden: got=%+v want=%+v", payload, golden)
	}
}

func TestDecodeFactorResearchPayloadRejectsMissingRequiredFields(t *testing.T) {
	payload := validFactorResearchPayload(t)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "rank_ic")
	missingRankIC, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeFactorResearchPayload(missingRankIC); !errors.Is(err, ErrInvalidFactorResearchPayload) {
		t.Fatalf("missing rank_ic error = %v", err)
	}
}

func TestFactorResearchPayloadRejectsInconsistentGroupReturns(t *testing.T) {
	base := validFactorResearchPayload(t)
	mutations := []struct {
		name   string
		mutate func(*FactorResearchPayload)
	}{
		{"wrong group index", func(v *FactorResearchPayload) { v.Groups[0].Group = 2 }},
		{"sample count mismatch", func(v *FactorResearchPayload) { v.Groups[0].SampleCount++ }},
		{"missing non-empty return", func(v *FactorResearchPayload) { v.Groups[0].Return = nil }},
		{"invalid decimal precision", func(v *FactorResearchPayload) { v.Groups[0].Return = stringPointer("0.01") }},
		{"spread without endpoint", func(v *FactorResearchPayload) { v.TopBottomSpread = nil }},
		{"spread does not match endpoints", func(v *FactorResearchPayload) {
			v.TopBottomSpread = stringPointer("0.030000000000")
		}},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			value := cloneFactorResearchPayload(base)
			tc.mutate(&value)
			if _, err := NewFactorResearchPayload(value); !errors.Is(err, ErrInvalidFactorResearchPayload) {
				t.Fatalf("error = %v, want invalid payload", err)
			}
		})
	}
}

func TestFactorResearchInsufficientGroupSampleKeepsEmptyGroupSlots(t *testing.T) {
	value := validFactorResearchPayload(t)
	value.SampleCount = 2
	value.RankICStatus = "insufficient_sample"
	value.RankIC = nil
	value.GroupReturnStatus = "insufficient_sample"
	value.Groups = []FactorResearchGroupReturn{{Group: 1}, {Group: 2}, {Group: 3}}
	value.TopBottomSpread = nil
	if _, err := NewFactorResearchPayload(value); err != nil {
		t.Fatalf("insufficient group sample payload rejected: %v", err)
	}
}
