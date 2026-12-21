package bootstrap

import (
	"encoding/json"
	"testing"
	"time"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

func TestQuantStageBlockedPersistsRequestAndInputQualityDiagnostics(t *testing.T) {
	systemAsOf := time.Date(2026, 12, 9, 5, 0, 40, 0, time.UTC)
	parameters := json.RawMessage(`{"symbol":"000158.SZ","start_date":"2026-10-10","end_date":"2026-12-08","limit":20}`)
	inputQuality := &quantapplication.InputQualityFacts{
		PITEvidenceAvailable: false,
		SnapshotQuality:      "unknown",
		CalendarQuality:      "valid",
		CoverageSufficient:   false,
		ObservedBars:         0,
		MinimumRequiredBars:  20,
		Symbol:               "000158.SZ",
		StartDate:            "2026-10-10",
		EndDate:              "2026-12-08",
		SystemAsOf:           systemAsOf.Format(time.RFC3339Nano),
	}
	cause := &quantapplication.InputNotApplicableError{
		ReasonCode: "quant_sma20_input_pit_unavailable",
		Details:    inputQuality,
	}
	request := stageport.StageExecutionRequest{
		RunRef:        "run_diagnostic_test",
		StageRef:      "stage_sma20_diagnostic_test",
		StageCode:     "quant.sma20",
		AttemptRef:    "attempt_sma20_diagnostic_test",
		Parameters:    parameters,
		SystemAsOf:    systemAsOf,
		CorrelationID: "correlation_diagnostic_test",
	}

	result := quantStageBlocked(request, cause.ReasonCode, cause)
	if result.StageStatus != stageport.StageBlocked || result.AttemptStatus != stageport.AttemptFailed {
		t.Fatalf("blocked result status = %s/%s, want blocked/failed", result.StageStatus, result.AttemptStatus)
	}
	if len(result.DiagnosticRefs) != 1 {
		t.Fatalf("diagnostic refs = %d, want 1: %v", len(result.DiagnosticRefs), result.DiagnosticRefs)
	}

	var diagnostic stageBlockDiagnostic
	if err := json.Unmarshal([]byte(result.DiagnosticRefs[0]), &diagnostic); err != nil {
		t.Fatalf("decode persisted Stage diagnostic: %v", err)
	}
	if diagnostic.ReasonCode != cause.ReasonCode {
		t.Fatalf("diagnostic reason_code = %q, want %q", diagnostic.ReasonCode, cause.ReasonCode)
	}
	if diagnostic.SystemAsOf != systemAsOf.Format(time.RFC3339Nano) {
		t.Fatalf("diagnostic system_as_of = %q, want %q", diagnostic.SystemAsOf, systemAsOf.Format(time.RFC3339Nano))
	}
	if string(diagnostic.Parameters) != string(parameters) {
		t.Fatalf("diagnostic parameters = %s, want %s", diagnostic.Parameters, parameters)
	}
	if diagnostic.InputQuality == nil ||
		diagnostic.InputQuality.Symbol != "000158.SZ" ||
		diagnostic.InputQuality.ObservedBars != 0 ||
		diagnostic.InputQuality.MinimumRequiredBars != 20 ||
		diagnostic.InputQuality.PITEvidenceAvailable {
		t.Fatalf("diagnostic input_quality lost PIT facts: %+v", diagnostic.InputQuality)
	}
}
