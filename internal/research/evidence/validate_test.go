package evidence

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

const goldenFingerprint = "e7c0c653ea54db1fdccc75e9eeb1ca4bb2aac3d88564020e1da1ace2da4af4e5"

func goldenEvidence(t *testing.T) Evidence {
	t.Helper()
	publishedAt := mustTime(t, "2026-11-05T08:00:00Z")
	observedAt := mustTime(t, "2026-11-05T08:01:00Z")
	systemAsOf := mustTime(t, "2026-11-06T05:00:00Z")
	sourceVersion := "v1"
	sourceLocator := "news://news_001/version/v1"
	return Evidence{
		EvidenceID:              "evidence:research:0001",
		EvidenceType:            TypeReportedFact,
		SourceOwner:             SourceNews,
		SourceRef:               "news_evidence_version:news_001:v1",
		SourceVersion:           &sourceVersion,
		SourceLocator:           &sourceLocator,
		DerivedFromRefs:         []string{},
		ClaimRef:                nil,
		SubjectRefs:             []string{"600000.SH"},
		PublishedAt:             &publishedAt,
		SystemObservedAt:        observedAt,
		ValidTimeStart:          nil,
		ValidTimeEnd:            nil,
		SystemAsOf:              systemAsOf,
		Stance:                  StanceSupports,
		Confidence:              nil,
		ConfidenceMethod:        nil,
		ConfidenceMethodVersion: nil,
		QualityStatus:           QualityValid,
		ContentLevel:            ContentSnippet,
		Limitations:             []string{"source_attribution_required", "snippet_only"},
		ContentFingerprint:      goldenFingerprint,
	}
}

func mustTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatalf("parse time %q: %v", value, err)
	}
	return parsed
}

func setFingerprint(t *testing.T, value *Evidence) {
	t.Helper()
	fingerprint, err := value.ComputeContentFingerprint()
	if err != nil {
		t.Fatalf("ComputeContentFingerprint() error = %v", err)
	}
	value.ContentFingerprint = fingerprint
}

func TestEvidenceFingerprintMatchesRSCCTR001Golden(t *testing.T) {
	value := goldenEvidence(t)
	fingerprint, err := value.ComputeContentFingerprint()
	if err != nil {
		t.Fatalf("ComputeContentFingerprint() error = %v", err)
	}
	if fingerprint != goldenFingerprint {
		t.Fatalf("fingerprint = %s, want %s", fingerprint, goldenFingerprint)
	}
	if err := value.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestEvidenceValidateRejectsInvalidContractValues(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Evidence)
		want   string
	}{
		{"invalid evidence type", func(e *Evidence) { e.EvidenceType = "assertion" }, "evidence_type"},
		{"invalid source owner", func(e *Evidence) { e.SourceOwner = "platform" }, "source_owner"},
		{"news evidence without source version", func(e *Evidence) { e.SourceVersion = nil }, "source_version is required"},
		{"missing source ref", func(e *Evidence) { e.SourceRef = " " }, "source_ref"},
		{"blank discovery provider", func(e *Evidence) { value := " "; e.DiscoveryProvider = &value; setFingerprint(t, e) }, "discovery_provider"},
		{"blank publisher name", func(e *Evidence) { value := ""; e.PublisherName = &value; setFingerprint(t, e) }, "publisher_name"},
		{"padded publisher domain", func(e *Evidence) { value := " publisher.example "; e.PublisherDomain = &value; setFingerprint(t, e) }, "publisher_domain"},
		{"padded source ref", func(e *Evidence) { e.SourceRef = " news_ref" }, "surrounding whitespace"},
		{"nil derived refs", func(e *Evidence) { e.DerivedFromRefs = nil }, "non-null arrays"},
		{"duplicate subject refs", func(e *Evidence) { e.SubjectRefs = []string{"600000.SH", "600000.SH"} }, "duplicate"},
		{"inference without lineage", func(e *Evidence) { e.EvidenceType = TypeInference }, "requires derived_from_refs"},
		{"invalid confidence", func(e *Evidence) { v := 1.1; e.Confidence = &v }, "within [0,1]"},
		{"confidence without method", func(e *Evidence) { v := 0.8; e.Confidence = &v }, "confidence_method is required"},
		{"confidence without method version", func(e *Evidence) { v := 0.8; m := "method"; e.Confidence = &v; e.ConfidenceMethod = &m }, "confidence_method_version is required"},
		{"unpaired valid time", func(e *Evidence) { v := mustTime(t, "2026-11-01T00:00:00Z"); e.ValidTimeStart = &v }, "both be null or both be set"},
		{"reversed valid time", func(e *Evidence) {
			start := mustTime(t, "2026-11-02T00:00:00Z")
			end := mustTime(t, "2026-11-01T00:00:00Z")
			e.ValidTimeStart = &start
			e.ValidTimeEnd = &end
		}, "must not be after"},
		{"non-UTC observed time", func(e *Evidence) {
			e.SystemObservedAt = time.Date(2026, 11, 5, 16, 1, 0, 0, time.FixedZone("CST", 8*60*60))
		}, "must be UTC"},
		{"uppercase fingerprint", func(e *Evidence) { e.ContentFingerprint = strings.ToUpper(e.ContentFingerprint) }, "lowercase SHA-256"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value := goldenEvidence(t)
			tt.mutate(&value)
			if err := value.Validate(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestEvidenceAcceptsZeroOffsetTimeWithDifferentLocationObject(t *testing.T) {
	value := goldenEvidence(t)
	zeroOffset := time.FixedZone("UTC+0", 0)
	value.SystemObservedAt = value.SystemObservedAt.In(zeroOffset)
	value.SystemAsOf = value.SystemAsOf.In(zeroOffset)
	published := value.PublishedAt.In(zeroOffset)
	value.PublishedAt = &published
	setFingerprint(t, &value)
	if err := value.Validate(); err != nil {
		t.Fatalf("same UTC instants must not depend on Go Location pointer identity: %v", err)
	}
}

func TestEvidenceStrictPITUsesPublishedAtAndKeepsObservationAudit(t *testing.T) {
	value := goldenEvidence(t)
	if err := value.ValidateForStrictPIT(value.SystemAsOf); err != nil {
		t.Fatalf("strict PIT validation unexpectedly failed: %v", err)
	}

	futurePublication := goldenEvidence(t)
	future := futurePublication.SystemAsOf.Add(time.Second)
	futurePublication.PublishedAt = &future
	setFingerprint(t, &futurePublication)
	if err := futurePublication.ValidateForStrictPIT(futurePublication.SystemAsOf); err == nil || !strings.Contains(err.Error(), "published_at is later") {
		t.Fatalf("future PublishedAt should be rejected, got %v", err)
	}

	withoutPublication := goldenEvidence(t)
	withoutPublication.PublishedAt = nil
	setFingerprint(t, &withoutPublication)
	if err := withoutPublication.ValidateForStrictPIT(withoutPublication.SystemAsOf); err == nil || !strings.Contains(err.Error(), "both unknown") {
		t.Fatalf("missing PublishedAt should be rejected, got %v", err)
	}

	lateObservation := goldenEvidence(t)
	lateObservation.SystemObservedAt = lateObservation.SystemAsOf.Add(time.Second)
	setFingerprint(t, &lateObservation)
	if err := lateObservation.ValidateForStrictPIT(lateObservation.SystemAsOf); err != nil {
		t.Fatalf("late observation is audit metadata and must not reject historical Evidence: %v", err)
	}

	lateEvidenceCutoff := goldenEvidence(t)
	if err := lateEvidenceCutoff.ValidateForStrictPIT(lateEvidenceCutoff.SystemAsOf.Add(-time.Second)); err == nil || !strings.Contains(err.Error(), "later than Run") {
		t.Fatalf("later evidence cutoff should be rejected, got %v", err)
	}
}

func TestEvidenceJSONRoundTripKeepsNullableAndRequiredFields(t *testing.T) {
	want := goldenEvidence(t)
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("Unmarshal raw fields: %v", err)
	}
	for _, name := range []string{"source_version", "source_locator", "claim_ref", "published_at", "valid_time_start", "valid_time_end", "confidence", "confidence_method", "confidence_method_version"} {
		if string(fields[name]) == "" {
			t.Fatalf("required nullable field %q was omitted", name)
		}
	}
	var got Evidence
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("round-tripped Evidence is invalid: %v", err)
	}
}

func TestFingerprintExcludesIdentityButTracksSemantics(t *testing.T) {
	value := goldenEvidence(t)
	baseline, err := value.ComputeContentFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	value.EvidenceID = "evidence:research:0002"
	unchanged, err := value.ComputeContentFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if unchanged != baseline {
		t.Fatal("identity must not affect content fingerprint")
	}
	value.Stance = StanceContradicts
	changed, err := value.ComputeContentFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if changed == baseline {
		t.Fatal("semantic changes must change content fingerprint")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Evidence)
	}{
		{"discovery provider", func(e *Evidence) { value := "brave"; e.DiscoveryProvider = &value }},
		{"publisher name", func(e *Evidence) { value := "示例发布者"; e.PublisherName = &value }},
		{"publisher domain", func(e *Evidence) { value := "publisher.example"; e.PublisherDomain = &value }},
	} {
		candidate := goldenEvidence(t)
		tc.mutate(&candidate)
		fingerprint, fingerprintErr := candidate.ComputeContentFingerprint()
		if fingerprintErr != nil {
			t.Fatalf("%s fingerprint: %v", tc.name, fingerprintErr)
		}
		if fingerprint == goldenFingerprint {
			t.Errorf("%s must affect the Evidence content fingerprint", tc.name)
		}
	}
}

func TestCanonicalNumberUsesECMAScriptThresholds(t *testing.T) {
	cases := map[float64]string{
		0:     "0",
		1e-6:  "0.000001",
		1e-7:  "1e-7",
		1e6:   "1000000",
		1e21:  "1e+21",
		0.125: "0.125",
	}
	for input, expected := range cases {
		if got := canonicalNumber(input); got != expected {
			t.Errorf("canonicalNumber(%g) = %q, want %q", input, got, expected)
		}
	}
	negativeZero := math.Copysign(0, -1)
	if got := canonicalNumber(negativeZero); got != "0" {
		t.Errorf("canonicalNumber(-0) = %q, want 0", got)
	}
}

func TestCanonicalNumberMatchesRFC8785SerializationVectors(t *testing.T) {
	cases := []struct {
		input float64
		want  string
	}{
		{333333333.33333329, "333333333.3333333"},
		{1e30, "1e+30"},
		{4.50, "4.5"},
		{2e-3, "0.002"},
		{1e-27, "1e-27"},
		{1e-6, "0.000001"},
		{1e-7, "1e-7"},
		{1e20, "100000000000000000000"},
		{1e21, "1e+21"},
	}
	for _, tt := range cases {
		if got := canonicalNumber(tt.input); got != tt.want {
			t.Errorf("canonicalNumber(%.17g) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestCanonicalStringUsesJCSRequiredEscaping(t *testing.T) {
	input := "quote:\" slash:/ line:\n tab:\t separators:\u2028\u2029"
	got, err := canonicalString(input)
	if err != nil {
		t.Fatalf("canonicalString() error = %v", err)
	}
	want := "\"quote:\\\" slash:/ line:\\n tab:\\t separators:\u2028\u2029\""
	if got != want {
		t.Fatalf("canonical string = %q, want %q", got, want)
	}
}

func TestCanonicalObjectSupportsNestedJCSValues(t *testing.T) {
	value := map[string]any{
		"evaluated_policies": []any{
			map[string]any{
				"policy_type":  "research_evidence_access",
				"policy_ref":   "research-evidence-access",
				"payload_hash": "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
			},
		},
		"allowed":    true,
		"conditions": []string{},
	}
	canonical, err := canonicalObject(value)
	if err != nil {
		t.Fatalf("canonicalObject() error = %v", err)
	}
	expected := `{"allowed":true,"conditions":[],"evaluated_policies":[{"payload_hash":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","policy_ref":"research-evidence-access","policy_type":"research_evidence_access"}]}`
	if canonical != expected {
		t.Fatalf("canonical JSON = %s, want %s", canonical, expected)
	}
}

func TestCanonicalObjectUsesUTF16PropertyOrdering(t *testing.T) {
	canonical, err := canonicalObject(map[string]any{
		"𐀀": "astral",
		"": "bmp",
	})
	if err != nil {
		t.Fatalf("canonicalObject() error = %v", err)
	}
	expected := `{"𐀀":"astral","":"bmp"}`
	if canonical != expected {
		t.Fatalf("canonical JSON = %q, want %q", canonical, expected)
	}
}

func TestCanonicalValueRejectsNonFiniteNumbers(t *testing.T) {
	if _, err := canonicalValue(math.NaN()); err == nil {
		t.Fatal("NaN must be rejected by JCS")
	}
	if _, err := canonicalValue(math.Inf(1)); err == nil {
		t.Fatal("Infinity must be rejected by JCS")
	}
}

func TestEvidenceAcceptsZeroOffsetNonUTCLocations(t *testing.T) {
	fixedZero := time.FixedZone("UTC+0", 0)
	value := goldenEvidence(t)
	value.SystemObservedAt = value.SystemObservedAt.In(fixedZero)
	value.SystemAsOf = value.SystemAsOf.In(fixedZero)
	published := value.PublishedAt.In(fixedZero)
	value.PublishedAt = &published
	start := time.Date(2026, 11, 5, 7, 0, 0, 0, fixedZero)
	end := time.Date(2026, 11, 5, 9, 0, 0, 0, fixedZero)
	value.ValidTimeStart = &start
	value.ValidTimeEnd = &end
	setFingerprint(t, &value)
	if err := value.Validate(); err != nil {
		t.Fatalf("zero-offset timestamps must be accepted regardless of Go Location identity: %v", err)
	}
}

func TestEvidenceJSONSerializationPreservesUTCNanosecondsAndExplicitNulls(t *testing.T) {
	value := goldenEvidence(t)
	value.SystemObservedAt = time.Date(2026, 11, 5, 8, 1, 2, 123456789, time.UTC)
	value.SystemAsOf = time.Date(2026, 11, 6, 5, 0, 3, 987654321, time.UTC)
	value.SubjectRefs = []string{}
	value.Limitations = []string{}
	value.SourceVersion = nil
	value.SourceLocator = nil
	value.ClaimRef = nil
	value.PublishedAt = nil
	value.ValidTimeStart = nil
	value.ValidTimeEnd = nil
	value.Confidence = nil
	value.ConfidenceMethod = nil
	value.ConfidenceMethodVersion = nil
	setFingerprint(t, &value)

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("Unmarshal raw fields: %v", err)
	}
	want := map[string]string{
		"system_observed_at":        "\"2026-11-05T08:01:02.123456789Z\"",
		"system_as_of":              "\"2026-11-06T05:00:03.987654321Z\"",
		"subject_refs":              "[]",
		"limitations":               "[]",
		"source_version":            "null",
		"source_locator":            "null",
		"claim_ref":                 "null",
		"published_at":              "null",
		"valid_time_start":          "null",
		"valid_time_end":            "null",
		"confidence":                "null",
		"confidence_method":         "null",
		"confidence_method_version": "null",
	}
	for name, expected := range want {
		if got := string(fields[name]); got != expected {
			t.Errorf("%s = %s, want %s", name, got, expected)
		}
	}
}

func TestEvidenceStrictPITAcceptsDateOnlyAfterShanghaiDayEnds(t *testing.T) {
	value := goldenEvidence(t)
	value.PublishedAt = nil
	value.PublishedDate = "2026-11-05"
	setFingerprint(t, &value)
	if err := value.ValidateForStrictPIT(value.SystemAsOf); err != nil {
		t.Fatalf("date-only news should be visible after its Shanghai day ended: %v", err)
	}

	sameDayCutoff := mustTime(t, "2026-11-05T15:59:59Z")
	value.SystemAsOf = sameDayCutoff
	setFingerprint(t, &value)
	if err := value.ValidateForStrictPIT(sameDayCutoff); err == nil || !strings.Contains(err.Error(), "not fully elapsed") {
		t.Fatalf("date-only news must remain hidden during its Shanghai calendar day, got %v", err)
	}
}

// TestEvidenceSchemaAcceptsExactlyOneNewsPublicationPrecision 验证 Research Evidence Schema
// 与 Go 严格 PIT 规则一致：新闻必须是精确时刻或日期级时间，不能两者都填或都缺失。
func TestEvidenceSchemaAcceptsExactlyOneNewsPublicationPrecision(t *testing.T) {
	document, err := os.ReadFile(filepath.Join("..", "..", "..", "doc/整体任务规划/schema/RSC-CTR-001-evidence.schema.json"))
	if err != nil {
		t.Fatalf("read Research Evidence schema: %v", err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	compiler.AssertFormat = true
	const schemaURL = "https://research.invalid/RSC-CTR-001-evidence.schema.json"
	if err := compiler.AddResource(schemaURL, bytes.NewReader(document)); err != nil {
		t.Fatalf("add Research Evidence schema: %v", err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		t.Fatalf("compile Research Evidence schema: %v", err)
	}

	value := goldenEvidence(t)
	value.PublishedAt = nil
	value.PublishedDate = "2026-11-05"
	setFingerprint(t, &value)
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal date-only Evidence: %v", err)
	}
	var dateOnly any
	if err := json.Unmarshal(encoded, &dateOnly); err != nil {
		t.Fatalf("decode date-only Evidence: %v", err)
	}
	if err := compiled.Validate(dateOnly); err != nil {
		t.Fatalf("date-only Evidence does not match schema: %v", err)
	}

	value.PublishedAt = ptrTime(mustTime(t, "2026-11-05T08:00:00Z"))
	value.PublishedDate = ""
	setFingerprint(t, &value)
	encoded, err = json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal exact-time Evidence: %v", err)
	}
	var exact any
	if err := json.Unmarshal(encoded, &exact); err != nil {
		t.Fatalf("decode exact-time Evidence: %v", err)
	}
	if err := compiled.Validate(exact); err != nil {
		t.Fatalf("exact-time Evidence does not match schema: %v", err)
	}

	value.PublishedDate = "2026-11-05"
	setFingerprint(t, &value)
	encoded, err = json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal Evidence with conflicting publication precision: %v", err)
	}
	var conflicting any
	if err := json.Unmarshal(encoded, &conflicting); err != nil {
		t.Fatalf("decode conflicting Evidence: %v", err)
	}
	if err := compiled.Validate(conflicting); err == nil {
		t.Fatal("schema accepted both published_at and published_date")
	}

	value.PublishedAt = nil
	value.PublishedDate = ""
	setFingerprint(t, &value)
	encoded, err = json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal Evidence without publication time: %v", err)
	}
	var missing any
	if err := json.Unmarshal(encoded, &missing); err != nil {
		t.Fatalf("decode Evidence without publication time: %v", err)
	}
	if err := compiled.Validate(missing); err == nil {
		t.Fatal("schema accepted News Evidence without published_at or published_date")
	}
}

func ptrTime(value time.Time) *time.Time {
	return &value
}
