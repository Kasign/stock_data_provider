package registry

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func validEntry(code string) Entry {
	return Entry{
		Code:      code,
		ValueType: ValueTypeNumber,
		Unit:      "ratio",
		Precision: Precision{
			MaxIntegerDigits:  8,
			MaxFractionDigits: 6,
			RoundingMode:      "half_even",
			Tolerance:         json.RawMessage("0.000001"),
		},
		Range: NumericRange{
			Minimum: json.RawMessage("-1"),
			Maximum: json.RawMessage("1"),
		},
		InputRequirements: []InputRequirement{{
			Fields:           []string{"close"},
			Interval:         "1d",
			Adjustment:       "forward_adjusted",
			PIT:              true,
			Quality:          []string{"valid"},
			RequiresSnapshot: true,
		}},
		ParametersSchema: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false}`),
		QualityPolicy: QualityPolicy{
			MinimumCoverage:       1,
			MissingHandling:       "reject",
			QualityStates:         []string{"valid"},
			UnavailableConditions: []string{"missing_input"},
		},
		SampleCount: SampleCountPolicy{
			RequiredInMetric: false,
			Unit:             "bar",
			CountingRule:     "Count valid bar observations actually included by the calculation; test fixture only.",
		},
		SupportsInterval: false,
	}
}

func TestEntryValidateAcceptsTypedMetadata(t *testing.T) {
	if err := validEntry("momentum_20d").Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestEntryValidateRequiresExplicitSampleCountSemantics(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Entry)
	}{
		{"empty unit", func(e *Entry) { e.SampleCount.Unit = "" }},
		{"whitespace unit", func(e *Entry) { e.SampleCount.Unit = " " }},
		{"leading whitespace in unit", func(e *Entry) { e.SampleCount.Unit = " bar" }},
		{"empty counting rule", func(e *Entry) { e.SampleCount.CountingRule = "" }},
		{"whitespace counting rule", func(e *Entry) { e.SampleCount.CountingRule = " " }},
		{"trailing whitespace in counting rule", func(e *Entry) { e.SampleCount.CountingRule += " " }},
		{"invalid UTF-8 unit", func(e *Entry) { e.SampleCount.Unit = string([]byte{0xff}) }},
		{"invalid UTF-8 counting rule", func(e *Entry) { e.SampleCount.CountingRule = string([]byte{0xff}) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entry := validEntry("sample_metric")
			tc.mutate(&entry)
			if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
				t.Fatalf("Validate() error = %v, want ErrInvalidEntry", err)
			}
		})
	}
}

func TestEntryValidateAcceptsBothSampleCountRequirednessModes(t *testing.T) {
	entry := validEntry("sample_metric")
	entry.SampleCount.RequiredInMetric = true
	if err := entry.Validate(); err != nil {
		t.Fatalf("required sample_count metadata rejected: %v", err)
	}
	entry.SampleCount.RequiredInMetric = false
	if err := entry.Validate(); err != nil {
		t.Fatalf("optional sample_count metadata rejected: %v", err)
	}
}

func TestEntryValidateRejectsMismatchedNumericTypes(t *testing.T) {
	entry := validEntry("momentum_20d")
	entry.ValueType = ValueTypeDecimalString
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected ErrInvalidEntry for number tolerance on decimal_string, got %v", err)
	}
}

func TestEntryValidateEnforcesDeclaredPrecision(t *testing.T) {
	entry := validEntry("momentum_20d")
	entry.Precision.MaxFractionDigits = 5
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected fractional precision overflow to fail, got %v", err)
	}

	entry = validEntry("momentum_20d")
	entry.Range.Maximum = json.RawMessage("100000000")
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected integer digit overflow to fail, got %v", err)
	}
}

func TestEntryValidateRejectsTrailingJSONInNumericMetadata(t *testing.T) {
	entry := validEntry("momentum_20d")
	entry.Precision.Tolerance = json.RawMessage("0.000001 0.000002")
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected trailing JSON to fail, got %v", err)
	}
}

func TestEntryValidateAcceptsMathematicallyIntegralJSONNumber(t *testing.T) {
	entry := validEntry("trade_count")
	entry.ValueType = ValueTypeInteger
	entry.Precision.MaxFractionDigits = 0
	entry.Precision.Tolerance = json.RawMessage("1.0")
	entry.Range = NumericRange{
		Minimum: json.RawMessage("0"),
		Maximum: json.RawMessage("1e3"),
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("expected mathematically integral JSON number to pass, got %v", err)
	}
}

func TestEntryValidateNormalizesLeadingZerosAfterExponentExpansion(t *testing.T) {
	entry := validEntry("ratio_metric")
	entry.Precision.MaxIntegerDigits = 1
	entry.Precision.Tolerance = json.RawMessage("0")
	entry.Range = NumericRange{
		Minimum: json.RawMessage("0"),
		Maximum: json.RawMessage("0.001e3"),
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("expected 0.001e3 to normalize to integer 1, got %v", err)
	}
}

func TestEntryValidateCountsExponentExpandedDigits(t *testing.T) {
	entry := validEntry("ratio_metric")
	entry.Precision.MaxIntegerDigits = 3
	entry.Range = NumericRange{
		Minimum: json.RawMessage("0"),
		Maximum: json.RawMessage("1e4"),
	}
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected exponent-expanded integer digits to exceed precision, got %v", err)
	}
}

func TestEntryValidatePreservesExactJSONNumberPrecision(t *testing.T) {
	entry := validEntry("ratio_metric")
	entry.Precision.MaxFractionDigits = 18
	entry.Precision.Tolerance = json.RawMessage("0.000000000000000001")
	entry.Range = NumericRange{
		Minimum: json.RawMessage("0"),
		Maximum: json.RawMessage("0.1234567890123456789"),
	}
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected exact 19-digit fraction to exceed precision 18, got %v", err)
	}
}

func TestEntryValidateRejectsQuotedJSONNumber(t *testing.T) {
	entry := validEntry("momentum_20d")
	entry.Precision.Tolerance = json.RawMessage("\"0.000001\"")
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected quoted JSON number to fail, got %v", err)
	}
}

func TestEntryValidateRequiresIntegerScaleZero(t *testing.T) {
	entry := validEntry("trade_count")
	entry.ValueType = ValueTypeInteger
	entry.Precision.MaxFractionDigits = 1
	entry.Precision.Tolerance = json.RawMessage("0")
	entry.Range = NumericRange{
		Minimum: json.RawMessage("0"),
		Maximum: json.RawMessage("100"),
	}
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected integer scale != 0 to fail, got %v", err)
	}
}

func TestEntryValidateRequiresExplicitRange(t *testing.T) {
	entry := validEntry("momentum_20d")
	entry.Range = NumericRange{}
	if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
		t.Fatalf("expected ErrInvalidEntry for implicit range, got %v", err)
	}
	entry.Range = NumericRange{Unbounded: true}
	if err := entry.Validate(); err != nil {
		t.Fatalf("explicit unbounded range should pass, got %v", err)
	}
}

func TestRegistryRejectsDuplicateCodeAndUnknownLookup(t *testing.T) {
	r := New()
	entry := validEntry("sma")
	if err := r.Register(entry); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(entry); !errors.Is(err, ErrDuplicateEntry) {
		t.Fatalf("expected ErrDuplicateVersion, got %v", err)
	}
	if _, err := r.Lookup("unknown"); !errors.Is(err, ErrUnknownEntry) {
		t.Fatalf("expected ErrUnknownEntry, got %v", err)
	}
	if _, err := r.Lookup("unknown"); !errors.Is(err, ErrUnknownEntry) {
		t.Fatalf("expected ErrNoActiveVersion, got %v", err)
	}
}

func TestRegistryFreezeAndStableSnapshot(t *testing.T) {
	r := New()
	for _, entry := range []Entry{
		validEntry("z_metric"),
		validEntry("a_metric"),
	} {
		if err := r.Register(entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Freeze(); err != nil {
		t.Fatalf("Freeze() error = %v", err)
	}
	if !r.IsFrozen() {
		t.Fatal("registry should be frozen")
	}
	if err := r.Register(validEntry("later")); !errors.Is(err, ErrRegistryFrozen) {
		t.Fatalf("expected ErrRegistryFrozen, got %v", err)
	}
	entries := r.Entries()
	if len(entries) != 2 || entries[0].Code != "a_metric" || entries[1].Code != "z_metric" {
		t.Fatalf("Entries() is not stable sorted: %#v", entries)
	}
	entries[0].InputRequirements[0].Fields[0] = "mutated"
	entries[0].ParametersSchema[0] = 'x'
	again, err := r.Lookup("a_metric")
	if err != nil {
		t.Fatal(err)
	}
	if again.InputRequirements[0].Fields[0] != "close" || string(again.ParametersSchema) == string(entries[0].ParametersSchema) {
		t.Fatal("registry exposed mutable internal state")
	}
}

func TestRegistryDeepCopiesEntryOnRegisterAndLookup(t *testing.T) {
	registry := New()
	source := validEntry("copy_metric")
	if err := registry.Register(source); err != nil {
		t.Fatal(err)
	}

	// 注册后修改调用方持有的所有嵌套可变字段，不得影响 Registry。
	source.Precision.Tolerance[0] = '9'
	source.Range.Minimum[0] = '9'
	source.Range.Maximum[0] = '9'
	source.InputRequirements[0].Fields[0] = "mutated_field"
	source.InputRequirements[0].Quality[0] = "mutated_quality"
	source.ParametersSchema[0] = 'x'
	source.QualityPolicy.QualityStates[0] = "mutated_state"
	source.QualityPolicy.UnavailableConditions[0] = "mutated_condition"

	got, err := registry.Lookup("copy_metric")
	if err != nil {
		t.Fatal(err)
	}
	assertOriginalEntryNestedValues(t, got)

	// Lookup 返回值同样必须与 Registry 内部状态隔离。
	got.Precision.Tolerance[0] = '8'
	got.Range.Minimum[0] = '8'
	got.Range.Maximum[0] = '8'
	got.InputRequirements[0].Fields[0] = "lookup_field"
	got.InputRequirements[0].Quality[0] = "lookup_quality"
	got.ParametersSchema[0] = 'y'
	got.QualityPolicy.QualityStates[0] = "lookup_state"
	got.QualityPolicy.UnavailableConditions[0] = "lookup_condition"

	again, err := registry.Lookup("copy_metric")
	if err != nil {
		t.Fatal(err)
	}
	assertOriginalEntryNestedValues(t, again)
}

func assertOriginalEntryNestedValues(t *testing.T, entry Entry) {
	t.Helper()
	if string(entry.Precision.Tolerance) != "0.000001" {
		t.Errorf("Precision.Tolerance = %s, want 0.000001", entry.Precision.Tolerance)
	}
	if string(entry.Range.Minimum) != "-1" || string(entry.Range.Maximum) != "1" {
		t.Errorf("Range = (%s, %s), want (-1, 1)", entry.Range.Minimum, entry.Range.Maximum)
	}
	if entry.InputRequirements[0].Fields[0] != "close" {
		t.Errorf("InputRequirements.Fields = %v, want [close]", entry.InputRequirements[0].Fields)
	}
	if entry.InputRequirements[0].Quality[0] != "valid" {
		t.Errorf("InputRequirements.Quality = %v, want [valid]", entry.InputRequirements[0].Quality)
	}
	if string(entry.ParametersSchema) != `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false}` {
		t.Errorf("ParametersSchema was mutated: %s", entry.ParametersSchema)
	}
	if entry.QualityPolicy.QualityStates[0] != "valid" {
		t.Errorf("QualityPolicy.QualityStates = %v, want [valid]", entry.QualityPolicy.QualityStates)
	}
	if entry.QualityPolicy.UnavailableConditions[0] != "missing_input" {
		t.Errorf("QualityPolicy.UnavailableConditions = %v, want [missing_input]", entry.QualityPolicy.UnavailableConditions)
	}
}

func TestRegistryValidateMetricUsesCurrentCodeDefinition(t *testing.T) {
	registry := New()
	entry := validEntry("sample_metric")
	entry.Precision.MaxFractionDigits = 4
	entry.Precision.Tolerance = json.RawMessage("0.0001")
	entry.Range = NumericRange{Minimum: json.RawMessage("-0.5"), Maximum: json.RawMessage("0.5")}
	entry.QualityPolicy.QualityStates = []string{"valid", "degraded"}
	if err := registry.Register(entry); err != nil {
		t.Fatal(err)
	}

	valid := json.RawMessage(`{"metric_code":"sample_metric","value":0.25,"unit":"ratio","period":"20d","system_as_of":"2026-11-09T01:00:00Z","quality_status":"valid","metric_status":"available","calculation_version":"1.0.0","lower_bound":null,"upper_bound":null}`)
	if err := registry.ValidateMetric("sample_metric", valid); err != nil {
		t.Fatalf("valid metric rejected: %v", err)
	}
	badCases := []json.RawMessage{
		json.RawMessage(`{"metric_code":"sample_metric","value":0.25,"unit":"wrong","period":"20d","system_as_of":"2026-11-09T01:00:00Z","quality_status":"valid","metric_status":"available","calculation_version":"1.0.0","lower_bound":null,"upper_bound":null}`),
		json.RawMessage(`{"metric_code":"sample_metric","value":0.123456,"unit":"ratio","period":"20d","system_as_of":"2026-11-09T01:00:00Z","quality_status":"valid","metric_status":"available","calculation_version":"1.0.0","lower_bound":null,"upper_bound":null}`),
		json.RawMessage(`{"metric_code":"sample_metric","value":0.75,"unit":"ratio","period":"20d","system_as_of":"2026-11-09T01:00:00Z","quality_status":"valid","metric_status":"available","calculation_version":"1.0.0","lower_bound":null,"upper_bound":null}`),
		json.RawMessage(`{"metric_code":"sample_metric","value":0.25,"unit":"ratio","period":"20d","system_as_of":"2026-11-09T01:00:00Z","quality_status":"unknown","metric_status":"available","calculation_version":"1.0.0","lower_bound":null,"upper_bound":null}`),
		json.RawMessage(`{"metric_code":"sample_metric","value":0.25,"unit":"ratio","period":"20d","system_as_of":"2026-11-09T01:00:00Z","quality_status":"valid","metric_status":"available","calculation_version":"1.0.0","lower_bound":0.3,"upper_bound":0.4}`),
	}
	for i, raw := range badCases {
		if err := registry.ValidateMetric("sample_metric", raw); err == nil {
			t.Errorf("invalid metric case %d accepted", i)
		}
	}
	if err := registry.ValidateMetric("unknown", valid); !errors.Is(err, ErrUnknownEntry) {
		t.Fatalf("unknown metric code should fail lookup, got %v", err)
	}
}

func TestEntryValidateRejectsInvalidUTF8Metadata(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Entry)
	}{
		{"unit", func(e *Entry) { e.Unit = string([]byte{0xff}) }},
		{"rounding mode", func(e *Entry) { e.Precision.RoundingMode = string([]byte{0xff}) }},
		{"input field", func(e *Entry) { e.InputRequirements[0].Fields[0] = string([]byte{0xff}) }},
		{"interval", func(e *Entry) { e.InputRequirements[0].Interval = string([]byte{0xff}) }},
		{"adjustment", func(e *Entry) { e.InputRequirements[0].Adjustment = string([]byte{0xff}) }},
		{"input quality", func(e *Entry) { e.InputRequirements[0].Quality[0] = string([]byte{0xff}) }},
		{"missing handling", func(e *Entry) { e.QualityPolicy.MissingHandling = string([]byte{0xff}) }},
		{"quality state", func(e *Entry) { e.QualityPolicy.QualityStates[0] = string([]byte{0xff}) }},
		{"unavailable condition", func(e *Entry) { e.QualityPolicy.UnavailableConditions[0] = string([]byte{0xff}) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entry := validEntry("sample_metric")
			tc.mutate(&entry)
			if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
				t.Fatalf("Validate() error = %v, want ErrInvalidEntry", err)
			}
		})
	}
}

func TestEntryValidateRejectsNonCanonicalMetadataWhitespace(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Entry)
	}{
		{"unit trailing whitespace", func(e *Entry) { e.Unit = "ratio " }},
		{"rounding mode whitespace only", func(e *Entry) { e.Precision.RoundingMode = "   " }},
		{"input field leading whitespace", func(e *Entry) { e.InputRequirements[0].Fields[0] = " close" }},
		{"interval trailing whitespace", func(e *Entry) { e.InputRequirements[0].Interval = "1d " }},
		{"adjustment whitespace only", func(e *Entry) { e.InputRequirements[0].Adjustment = " " }},
		{"input quality trailing whitespace", func(e *Entry) { e.InputRequirements[0].Quality[0] = "valid " }},
		{"missing handling leading whitespace", func(e *Entry) { e.QualityPolicy.MissingHandling = " reject" }},
		{"quality state whitespace only", func(e *Entry) { e.QualityPolicy.QualityStates[0] = " " }},
		{"unavailable condition trailing whitespace", func(e *Entry) { e.QualityPolicy.UnavailableConditions[0] = "missing_input " }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entry := validEntry("sample_metric")
			tc.mutate(&entry)
			if err := entry.Validate(); !errors.Is(err, ErrInvalidEntry) {
				t.Fatalf("Validate() error = %v, want ErrInvalidEntry", err)
			}
		})
	}
}

func TestParseNumericDecimalStringLexicalContract(t *testing.T) {
	precision := Precision{MaxIntegerDigits: 4, MaxFractionDigits: 4}
	valid := []string{`"0"`, `"-0"`, `"12"`, `"-12.3400"`, `"0.0001"`}
	for _, raw := range valid {
		t.Run("valid_"+strings.Trim(raw, "\\\""), func(t *testing.T) {
			if _, err := parseNumeric(json.RawMessage(raw), ValueTypeDecimalString, precision); err != nil {
				t.Fatalf("parseNumeric(%s) error = %v", raw, err)
			}
		})
	}
	invalid := []string{
		`"1e2"`, `"1E-2"`, `"+1"`, `"01"`, `"-01.2"`,
		`".5"`, `"1."`, `" 1"`, `"1 "`, `""`, `"NaN"`,
		`"Infinity"`, `1.25`, `null`,
	}
	for _, raw := range invalid {
		t.Run("invalid_"+strings.Trim(raw, "\\\""), func(t *testing.T) {
			if _, err := parseNumeric(json.RawMessage(raw), ValueTypeDecimalString, precision); err == nil {
				t.Fatalf("parseNumeric(%s) unexpectedly succeeded", raw)
			}
		})
	}
	if _, err := parseNumeric(json.RawMessage(`"12345.0"`), ValueTypeDecimalString, precision); err == nil {
		t.Fatal("decimal string exceeding integer precision unexpectedly succeeded")
	}
	if _, err := parseNumeric(json.RawMessage(`"1.00001"`), ValueTypeDecimalString, precision); err == nil {
		t.Fatal("decimal string exceeding fractional precision unexpectedly succeeded")
	}
}

func TestRegistryValidateParametersEnforcesSafeAnnualizationFactor(t *testing.T) {
	registry := New()
	entry := validEntry("volatility")
	entry.ParametersSchema = json.RawMessage(`{
		"$schema":"https://json-schema.org/draft/2020-12/schema",
		"type":"object",
		"additionalProperties":false,
		"required":["annualization_factor"],
		"properties":{"annualization_factor":{"type":"integer","minimum":1}}
	}`)
	if err := registry.Register(entry); err != nil {
		t.Fatal(err)
	}
	maxSafe := json.RawMessage(`{"annualization_factor":9007199254740991}`)
	if err := registry.ValidateParameters("volatility", maxSafe); err != nil {
		t.Fatalf("maximum safe annualization_factor rejected: %v", err)
	}
	unsafe := json.RawMessage(`{"annualization_factor":9007199254740992}`)
	if err := registry.ValidateParameters("volatility", unsafe); !errors.Is(err, ErrInvalidParameters) {
		t.Fatalf("expected unsafe annualization_factor rejection, got %v", err)
	}
}

func TestRegistryRegistersOneCurrentDefinitionPerCode(t *testing.T) {
	registry := New()
	entry := validEntry("momentum_20d")
	if err := registry.Register(entry); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	updated := validEntry("momentum_20d")
	updated.Unit = "percent"
	if err := registry.Register(updated); !errors.Is(err, ErrDuplicateEntry) {
		t.Fatalf("duplicate Code should be rejected, got %v", err)
	}
	got, err := registry.Lookup("momentum_20d")
	if err != nil {
		t.Fatal(err)
	}
	if got.Unit != "ratio" {
		t.Fatalf("duplicate registration replaced current definition: unit = %q", got.Unit)
	}
}
