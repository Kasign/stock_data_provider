package event

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func eventTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func validEvent(t *testing.T) ResearchEvent {
	t.Helper()
	occurred := eventTime(t, "2026-11-05T01:00:00Z")
	observed := eventTime(t, "2026-11-05T01:02:00Z")
	asOf := eventTime(t, "2026-11-06T05:00:00Z")
	return ResearchEvent{
		EventID: "event:research:0001", EventVersion: 1, EventType: "earnings_guidance",
		Title: "Company raises annual guidance", Status: StatusDetected,
		SubjectRefs: []string{"600000.SH"}, EvidenceRefs: []string{"evidence:news:0001"},
		OccurredAt: &occurred, PublishedAt: nil, AvailableAt: nil,
		SystemObservedAt: observed, SystemAsOf: asOf,
		ImpactHypothesisRefs: []string{}, InvalidationConditions: []string{"company retracts guidance"},
		Uncertainty:                  []string{"guidance may be revised"},
		DerivedFromRefs: []ResearchEventRef{},
		SourceTimes: []EventSourceTime{{
			EvidenceRef: "evidence:news:0001", TimeType: TimeOccurredAt,
			Value: occurred, AssertedBy: "news:source:exchange_notice",
		}},
	}
}

func TestResearchEventJSONOmitsInternalTimeRuleVersion(t *testing.T) {
	value := validEvent(t)
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("Unmarshal raw fields: %v", err)
	}
	if _, exists := fields["time_normalization_rule_version"]; exists {
		t.Fatal("Research Event must not expose an internal time-rule version")
	}
	var decoded ResearchEvent
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("current unversioned Event payload should round-trip: %v", err)
	}
	fields["time_normalization_rule_version"] = json.RawMessage("\"1.0.0\"")
	legacyPayload, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(legacyPayload, &decoded); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("legacy time-rule version field should be rejected, got %v", err)
	}
}

func TestResearchEventValidate(t *testing.T) {
	value := validEvent(t)
	if err := value.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestResearchEventRejectsInvalidStructureAndTimeEvidence(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ResearchEvent)
		want   string
	}{
		{"zero version", func(e *ResearchEvent) { e.EventVersion = 0 }, "event_version"},
		{"unknown status", func(e *ResearchEvent) { e.Status = "archived" }, "unknown status"},
		{"nil evidence refs", func(e *ResearchEvent) { e.EvidenceRefs = nil }, "non-null array"},
		{"duplicate subject refs", func(e *ResearchEvent) { e.SubjectRefs = []string{"600000.SH", "600000.SH"} }, "duplicate"},
		{"system cutoff before observation", func(e *ResearchEvent) { e.SystemAsOf = e.SystemObservedAt.Add(-time.Second) }, "must not be earlier"},
		{"available time after system cutoff", func(e *ResearchEvent) {
			available := eventTime(t, "2026-11-07T05:00:00Z")
			e.AvailableAt = &available
			e.SourceTimes = append(e.SourceTimes, EventSourceTime{
				EvidenceRef: "evidence:news:0001", TimeType: TimeAvailableAt,
				Value: available, AssertedBy: "news:source:exchange_notice",
			})
		}, "available_at must not be later than system_as_of"},
		{"source time evidence missing", func(e *ResearchEvent) { e.SourceTimes[0].EvidenceRef = "evidence:missing" }, "must exist in evidence_refs"},
		{"missing asserted_by", func(e *ResearchEvent) { e.SourceTimes[0].AssertedBy = "" }, "asserted_by is required without surrounding whitespace"},
		{"padded asserted_by", func(e *ResearchEvent) { e.SourceTimes[0].AssertedBy = " news:source " }, "asserted_by is required without surrounding whitespace"},
		{"invalid time type", func(e *ResearchEvent) { e.SourceTimes[0].TimeType = "received_at" }, "time_type"},
		{"source time non UTC", func(e *ResearchEvent) {
			e.SourceTimes[0].Value = time.Date(2026, 11, 5, 9, 0, 0, 0, time.FixedZone("CST", 8*60*60))
		}, "must be UTC"},
		{"confidence without method", func(e *ResearchEvent) { confidence := 0.8; e.SourceTimes[0].Confidence = &confidence }, "confidence_method is required"},
		{"method without confidence", func(e *ResearchEvent) { method := "source_rank"; e.SourceTimes[0].ConfidenceMethod = &method }, "require a non-null confidence"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value := validEvent(t)
			tt.mutate(&value)
			if err := value.Validate(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestResearchEventNormalizedTimesNeedSourceTimeTrace(t *testing.T) {
	value := validEvent(t)
	value.SourceTimes = []EventSourceTime{}
	if err := value.Validate(); err == nil || !strings.Contains(err.Error(), "occurred_at requires a matching source_times entry") {
		t.Fatalf("normalized occurred_at without source time should fail, got %v", err)
	}
}

func TestResearchEventNormalizedTimeMustMatchAllSourceEvidence(t *testing.T) {
	t.Run("reject duplicate source and time type", func(t *testing.T) {
		value := validEvent(t)
		value.SourceTimes = append(value.SourceTimes, value.SourceTimes[0])
		if err := value.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate evidence/time_type pair") {
			t.Fatalf("duplicate source/time pair should fail, got %v", err)
		}
	})
	t.Run("reject normalized value that differs from source", func(t *testing.T) {
		value := validEvent(t)
		wrong := value.OccurredAt.Add(time.Second)
		value.OccurredAt = &wrong
		if err := value.Validate(); err == nil || !strings.Contains(err.Error(), "conflicts with source_times") {
			t.Fatalf("normalized value that differs from source should fail, got %v", err)
		}
	})
	t.Run("reject conflicting source values when normalized value is present", func(t *testing.T) {
		value := validEvent(t)
		other := value.SourceTimes[0]
		other.EvidenceRef = "evidence:news:0002"
		other.Value = other.Value.Add(time.Minute)
		value.EvidenceRefs = append(value.EvidenceRefs, other.EvidenceRef)
		value.SourceTimes = append(value.SourceTimes, other)
		if err := value.Validate(); err == nil || !strings.Contains(err.Error(), "normalized value must be null") {
			t.Fatalf("conflicting sources must reject a normalized value, got %v", err)
		}
	})
	t.Run("allow conflicting source values only when normalized value is null", func(t *testing.T) {
		value := validEvent(t)
		value.OccurredAt = nil
		other := value.SourceTimes[0]
		other.EvidenceRef = "evidence:news:0002"
		other.Value = other.Value.Add(time.Minute)
		value.EvidenceRefs = append(value.EvidenceRefs, other.EvidenceRef)
		value.SourceTimes = append(value.SourceTimes, other)
		if err := value.Validate(); err != nil {
			t.Fatalf("conflicting source values with null normalized value should pass: %v", err)
		}
	})
	t.Run("allow agreeing values from multiple sources", func(t *testing.T) {
		value := validEvent(t)
		other := value.SourceTimes[0]
		other.EvidenceRef = "evidence:news:0002"
		value.EvidenceRefs = append(value.EvidenceRefs, other.EvidenceRef)
		value.SourceTimes = append(value.SourceTimes, other)
		if err := value.Validate(); err != nil {
			t.Fatalf("agreeing source values should pass: %v", err)
		}
	})

	t.Run("require normalized value when source values agree", func(t *testing.T) {
		value := validEvent(t)
		value.OccurredAt = nil
		if err := value.Validate(); err == nil || !strings.Contains(err.Error(), "must equal the consensus source_times value") {
			t.Fatalf("consensus source time without normalized value should fail, got %v", err)
		}
	})

}

func TestResearchEventVersionMustAppendAndPreserveLifecycle(t *testing.T) {
	previous := validEvent(t)
	next := previous
	next.EventVersion = 2
	next.SystemAsOf = previous.SystemAsOf.Add(time.Minute)
	next.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: previous.EventVersion}}
	if err := next.ValidateNextVersion(previous); err != nil {
		t.Fatalf("same-status append should pass: %v", err)
	}
	next.Status = StatusConsolidating
	if err := next.ValidateNextVersion(previous); err != nil {
		t.Fatalf("valid lifecycle transition should pass: %v", err)
	}
	next.Status = StatusActive
	if err := next.ValidateNextVersion(previous); err == nil || !strings.Contains(err.Error(), "invalid event status transition") {
		t.Fatalf("skipped lifecycle state should fail, got %v", err)
	}
	next = previous
	next.EventVersion = 3
	next.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: 2}}
	if err := next.ValidateNextVersion(previous); err == nil || !strings.Contains(err.Error(), "increment by exactly one") {
		t.Fatalf("version gap should fail, got %v", err)
	}
}

func TestResearchEventRevisionRequiresImmediatePreviousVersion(t *testing.T) {
	previous := validEvent(t)
	previous.EventVersion = 2
	previous.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: 1}}
	if err := previous.Validate(); err != nil {
		t.Fatalf("valid previous Event version rejected: %v", err)
	}

	next := previous
	next.EventVersion = 3
	next.SystemAsOf = previous.SystemAsOf.Add(time.Minute)
	next.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: 1}}
	if err := next.Validate(); err == nil || !strings.Contains(err.Error(), "immediately previous Event version") {
		t.Fatalf("revision missing direct previous version should fail, got %v", err)
	}

	next.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: 2}}
	if err := next.Validate(); err != nil {
		t.Fatalf("revision with direct previous version rejected: %v", err)
	}
	next.DerivedFromRefs = append(next.DerivedFromRefs, ResearchEventRef{EventID: "event:merge-parent", EventVersion: 4})
	if err := next.Validate(); err != nil {
		t.Fatalf("revision with direct previous version and an additional merge parent rejected: %v", err)
	}
}

func TestResearchEventRejectsDuplicateDerivedReferences(t *testing.T) {
	value := validEvent(t)
	parent := ResearchEventRef{EventID: "event:parent", EventVersion: 1}
	value.DerivedFromRefs = []ResearchEventRef{parent, parent}
	if err := value.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate reference") {
		t.Fatalf("duplicate derived reference should fail, got %v", err)
	}
}

func TestResearchEventLifecycleTerminalAndInvalidationRules(t *testing.T) {
	allowed := []struct{ from, to EventStatus }{
		{StatusDetected, StatusConsolidating}, {StatusConsolidating, StatusActive},
		{StatusActive, StatusMaterializing}, {StatusMaterializing, StatusFading},
		{StatusFading, StatusClosed}, {StatusDetected, StatusInvalidated},
		{StatusConsolidating, StatusInvalidated}, {StatusActive, StatusInvalidated},
		{StatusMaterializing, StatusInvalidated}, {StatusFading, StatusInvalidated},
	}
	for _, pair := range allowed {
		if !CanTransition(pair.from, pair.to) {
			t.Errorf("CanTransition(%s, %s) = false, want true", pair.from, pair.to)
		}
	}
	for _, pair := range []struct{ from, to EventStatus }{
		{StatusDetected, StatusActive}, {StatusActive, StatusConsolidating},
		{StatusClosed, StatusActive}, {StatusInvalidated, StatusActive},
		{StatusClosed, StatusInvalidated}, {StatusInvalidated, StatusClosed},
		{StatusActive, StatusActive},
	} {
		if CanTransition(pair.from, pair.to) {
			t.Errorf("CanTransition(%s, %s) = true, want false", pair.from, pair.to)
		}
	}
}

func TestLifecycleTransitionOnlyEmitsForStatusChange(t *testing.T) {
	previous := validEvent(t)
	next := previous
	next.EventVersion = 2
	next.SystemAsOf = previous.SystemAsOf.Add(time.Minute)
	next.Status = StatusConsolidating
	next.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: previous.EventVersion}}
	changedAt := eventTime(t, "2026-11-06T05:10:00Z")
	transition, err := NewLifecycleTransition(previous, next, changedAt)
	if err != nil {
		t.Fatalf("NewLifecycleTransition() error = %v", err)
	}
	if transition == nil {
		t.Fatal("status change should produce lifecycle transition")
	}
	if err := transition.Validate(); err != nil {
		t.Fatalf("transition validation failed: %v", err)
	}
	if !transition.ChangedAt.Equal(changedAt) {
		t.Fatalf("changed_at = %s, want %s", transition.ChangedAt, changedAt)
	}

	noChange := next
	noChange.EventVersion = 3
	noChange.SystemAsOf = next.SystemAsOf.Add(time.Minute)
	noChange.DerivedFromRefs = []ResearchEventRef{{EventID: next.EventID, EventVersion: next.EventVersion}}
	noChange.Title = "修订标题但状态未变"
	noTransition, err := NewLifecycleTransition(next, noChange, changedAt)
	if err != nil {
		t.Fatalf("same-status revision should pass: %v", err)
	}
	if noTransition != nil {
		t.Fatal("same-status revision must not emit lifecycle_changed")
	}
}

func TestLifecycleTransitionRejectsNonUTCTime(t *testing.T) {
	previous := validEvent(t)
	next := previous
	next.EventVersion = 2
	next.SystemAsOf = previous.SystemAsOf.Add(time.Minute)
	next.Status = StatusConsolidating
	next.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: previous.EventVersion}}
	changedAt := time.Date(2026, 11, 6, 13, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	if _, err := NewLifecycleTransition(previous, next, changedAt); err == nil || !strings.Contains(err.Error(), "must be UTC") {
		t.Fatalf("non-UTC changed_at should fail, got %v", err)
	}
}

func TestResearchEventValidateNextVersionRejectsIntegerOverflow(t *testing.T) {
	previous := validEvent(t)
	previous.EventVersion = int(^uint(0) >> 1)
	previous.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: previous.EventVersion - 1}}
	next := previous
	next.EventVersion = 1
	next.DerivedFromRefs = []ResearchEventRef{}
	if err := next.ValidateNextVersion(previous); err == nil || !strings.Contains(err.Error(), "integer limit") {
		t.Fatalf("ValidateNextVersion() error = %v, want integer limit rejection", err)
	}
}

func TestEventSourceTimeConfidenceBoundaries(t *testing.T) {
	method := "source_rank"
	methodVersion := "source_rank.v1"

	for _, boundary := range []struct {
		name  string
		value float64
	}{
		{"zero", 0},
		{"one", 1},
	} {
		t.Run("valid boundary "+boundary.name, func(t *testing.T) {
			value := validEvent(t)
			value.SourceTimes[0].Confidence = &boundary.value
			value.SourceTimes[0].ConfidenceMethod = &method
			value.SourceTimes[0].ConfidenceMethodVersion = &methodVersion
			if err := value.Validate(); err != nil {
				t.Fatalf("Validate() error = %v, want success", err)
			}
		})
	}

	for _, confidence := range []struct {
		name  string
		value float64
	}{
		{"below zero", -0.0001},
		{"above one", 1.0001},
		{"NaN", math.NaN()},
		{"positive infinity", math.Inf(1)},
		{"negative infinity", math.Inf(-1)},
	} {
		t.Run(confidence.name, func(t *testing.T) {
			value := validEvent(t)
			value.SourceTimes[0].Confidence = &confidence.value
			value.SourceTimes[0].ConfidenceMethod = &method
			value.SourceTimes[0].ConfidenceMethodVersion = &methodVersion
			if err := value.Validate(); err == nil || !strings.Contains(err.Error(), "confidence must be within [0,1]") {
				t.Fatalf("Validate() error = %v, want confidence range rejection", err)
			}
		})
	}
}

func TestEventSourceTimeConfidenceRequiresMethodAndVersion(t *testing.T) {
	confidence := 0.5
	method := "source_rank"
	methodVersion := "source_rank.v1"
	tests := []struct {
		name string
		set  func(*EventSourceTime)
		want string
	}{
		{"missing method", func(value *EventSourceTime) { value.ConfidenceMethod = nil }, "confidence_method is required"},
		{"blank method", func(value *EventSourceTime) { blank := " "; value.ConfidenceMethod = &blank }, "confidence_method is required"},
		{"missing method version", func(value *EventSourceTime) { value.ConfidenceMethodVersion = nil }, "confidence_method_version is required"},
		{"blank method version", func(value *EventSourceTime) { blank := " "; value.ConfidenceMethodVersion = &blank }, "confidence_method_version is required"},
		{"method without confidence", func(value *EventSourceTime) { value.Confidence = nil }, "require a non-null confidence"},
		{"method version without confidence", func(value *EventSourceTime) { value.Confidence = nil; value.ConfidenceMethod = nil }, "require a non-null confidence"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value := validEvent(t)
			sourceTime := &value.SourceTimes[0]
			sourceTime.Confidence = &confidence
			sourceTime.ConfidenceMethod = &method
			sourceTime.ConfidenceMethodVersion = &methodVersion
			tt.set(sourceTime)
			if err := value.Validate(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestResearchEventRejectsZeroOffsetNonUTCLocations(t *testing.T) {
	fixedZero := time.FixedZone("non-UTC", 0)
	nonUTC := time.Date(2026, 11, 5, 8, 0, 0, 0, fixedZero)
	tests := []struct {
		name   string
		mutate func(*ResearchEvent)
	}{
		{"system_observed_at", func(e *ResearchEvent) { e.SystemObservedAt = nonUTC }},
		{"system_as_of", func(e *ResearchEvent) { e.SystemAsOf = nonUTC }},
		{"occurred_at", func(e *ResearchEvent) { e.OccurredAt = &nonUTC }},
		{"published_at", func(e *ResearchEvent) { e.PublishedAt = &nonUTC }},
		{"available_at", func(e *ResearchEvent) { e.AvailableAt = &nonUTC }},
		{"source_times.value", func(e *ResearchEvent) { e.SourceTimes[0].Value = nonUTC }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value := validEvent(t)
			tt.mutate(&value)
			if err := value.Validate(); err == nil || !strings.Contains(err.Error(), "must be UTC") {
				t.Fatalf("Validate() error = %v, want strict UTC Location rejection", err)
			}
		})
	}
}

func TestLifecycleTransitionRejectsZeroOffsetNonUTCLocation(t *testing.T) {
	previous := validEvent(t)
	next := previous
	next.EventVersion = 2
	next.Status = StatusConsolidating
	next.SystemAsOf = previous.SystemAsOf.Add(time.Minute)
	next.DerivedFromRefs = []ResearchEventRef{{EventID: previous.EventID, EventVersion: previous.EventVersion}}
	nonUTC := time.Date(2026, 11, 6, 5, 10, 0, 0, time.FixedZone("non-UTC", 0))
	if _, err := NewLifecycleTransition(previous, next, nonUTC); err == nil || !strings.Contains(err.Error(), "must be UTC") {
		t.Fatalf("NewLifecycleTransition() error = %v, want strict UTC Location rejection", err)
	}
}

func TestResearchEventFrozenGolden(t *testing.T) {
	data, err := os.ReadFile("../../../doc/整体任务规划/golden/RSC-CTR-002-research-event.golden.json")
	if err != nil {
		t.Fatalf("read frozen Event Golden: %v", err)
	}
	var value ResearchEvent
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode frozen Event Golden: %v", err)
	}
	if err := value.Validate(); err != nil {
		t.Fatalf("frozen Event Golden does not validate: %v", err)
	}
}

func TestResearchEventJSONRejectsUnknownAndMissingRequiredFields(t *testing.T) {
	valid, err := json.Marshal(validEvent(t))
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(valid, &object); err != nil {
		t.Fatal(err)
	}
	object["unexpected"] = json.RawMessage(`true`)
	encoded, _ := json.Marshal(object)
	var decoded ResearchEvent
	if err := json.Unmarshal(encoded, &decoded); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown Event field should fail: %v", err)
	}
	delete(object, "unexpected")
	object["derived_from_refs"] = json.RawMessage(`[{"event_id":"evt_parent","event_version":1,"unexpected":true}]`)
	encoded, _ = json.Marshal(object)
	if err := json.Unmarshal(encoded, &decoded); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown Event reference field should fail: %v", err)
	}
	object["derived_from_refs"] = json.RawMessage(`[]`)
	delete(object, "occurred_at")
	encoded, _ = json.Marshal(object)
	if err := json.Unmarshal(encoded, &decoded); err == nil || !strings.Contains(err.Error(), "occurred_at") {
		t.Fatalf("omitted nullable timestamp should fail: %v", err)
	}
}
