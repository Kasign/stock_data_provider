package app

import "testing"

func TestCrossSectionalResearchBatchSnapshotBindsOrderedChildren(t *testing.T) {
	first := validCrossSectionalResearchBatchChild(t, "2026-12-24", "2026-12-25")
	second := validCrossSectionalResearchBatchChild(t, "2026-12-25", "2026-12-26")
	payload := CrossSectionalResearchBatchPayload{
		SchemaVersion: CrossSectionalResearchBatchSchemaVersion,
		PayloadKind:   CrossSectionalResearchBatchPayloadKind,
		CallerRef:     "principal:service:quant", PurposeCode: "quant_analysis",
		ResearchSystemAsOf: "2026-12-27T08:00:00Z", TradingCalendarRef: "calendar:2026-12",
		Snapshots:     []CrossSectionalResearchSnapshot{first, second},
		QualityStatus: QualityValid, Warnings: []string{},
	}
	batch, err := BuildCrossSectionalResearchBatchSnapshot(payload)
	if err != nil {
		t.Fatalf("BuildCrossSectionalResearchBatchSnapshot() error = %v", err)
	}
	if err := batch.Verify(); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	batch.Payload.Snapshots[1].Payload.DecisionDate = "2026-12-24"
	if err := batch.Verify(); err == nil {
		t.Fatal("mutated child payload must invalidate parent batch")
	}
}

func TestCrossSectionalResearchBatchRejectsMixedCalendarAndUnorderedDates(t *testing.T) {
	first := validCrossSectionalResearchBatchChild(t, "2026-12-24", "2026-12-25")
	second := validCrossSectionalResearchBatchChild(t, "2026-12-25", "2026-12-26")
	payload := CrossSectionalResearchBatchPayload{
		SchemaVersion: CrossSectionalResearchBatchSchemaVersion,
		PayloadKind:   CrossSectionalResearchBatchPayloadKind,
		CallerRef:     "principal:service:quant", PurposeCode: "quant_analysis",
		ResearchSystemAsOf: "2026-12-27T08:00:00Z", TradingCalendarRef: "calendar:2026-12",
		Snapshots:     []CrossSectionalResearchSnapshot{first, second},
		QualityStatus: QualityValid, Warnings: []string{},
	}
	payload.Snapshots[1].Payload.TradingCalendarRef = "calendar:other"
	if err := payload.Validate(); err == nil {
		t.Fatal("mixed trading calendars must be rejected")
	}
	payload.Snapshots[1] = first
	if err := payload.Validate(); err == nil {
		t.Fatal("unordered/duplicate decision dates must be rejected")
	}
}

func TestCrossSectionalResearchBatchRejectsMixedHistoryScope(t *testing.T) {
	first := validCrossSectionalResearchBatchChild(t, "2026-12-24", "2026-12-25")
	second := validCrossSectionalResearchBatchChild(t, "2026-12-25", "2026-12-26")
	secondPayload := second.Payload
	secondPayload.HistoryStartDate = "2026-12-23"
	rebuilt, err := BuildCrossSectionalResearchSnapshot(secondPayload, []CrossSectionalResearchSource{
		{SourceRef: "explicit_symbols", SourceKind: "user_input", SourceVersion: "user-supplied-symbol-list-v1"},
		{SourceRef: "provider-a", SourceKind: "provider", ProviderInterfaceVersion: "provider-interface-v1"},
		{SourceRef: "security-status", SourceKind: "provider", ProviderInterfaceVersion: "identity-interface-v1"},
	}, "principal:service:quant", "quant_analysis")
	if err != nil {
		t.Fatalf("rebuild child with changed history scope: %v", err)
	}
	payload := CrossSectionalResearchBatchPayload{
		SchemaVersion: CrossSectionalResearchBatchSchemaVersion,
		PayloadKind:        CrossSectionalResearchBatchPayloadKind,
		CallerRef:          "principal:service:quant", PurposeCode: "quant_analysis",
		ResearchSystemAsOf: "2026-12-27T08:00:00Z", TradingCalendarRef: "calendar:2026-12",
		Snapshots:          []CrossSectionalResearchSnapshot{first, rebuilt},
		QualityStatus: QualityValid, Warnings: []string{},
	}
	if err := payload.Validate(); err == nil {
		t.Fatal("batch must reject children with different history start dates")
	}
}

func validCrossSectionalResearchBatchChild(t *testing.T, decisionDate, outcomeDate string) CrossSectionalResearchSnapshot {
	t.Helper()
	payload := validCrossSectionalResearchPayload()
	payload.DecisionDate = decisionDate
	payload.DecisionAsOf = decisionDate + "T08:00:00Z"
	payload.HistoryStartDate = decisionDate
	payload.OutcomeEndDate = outcomeDate
	payload.FeatureAdjustmentReferenceDate = decisionDate
	payload.OutcomeAdjustmentReferenceDate = outcomeDate
	payload.FeatureTradingDates = []string{decisionDate}
	payload.OutcomeTradingDates = []string{outcomeDate}
	payload.Securities[0].FeatureBars[0].TradeDate = decisionDate
	payload.Securities[0].OutcomeBaseTradeDate = decisionDate
	payload.Securities[0].OutcomeBars[0].TradeDate = outcomeDate
	snapshot, err := BuildCrossSectionalResearchSnapshot(payload, []CrossSectionalResearchSource{
		{SourceRef: "explicit_symbols", SourceKind: "user_input", SourceVersion: "user-supplied-symbol-list-v1"},
		{SourceRef: "provider-a", SourceKind: "provider", ProviderInterfaceVersion: "provider-interface-v1"},
		{SourceRef: "security-status", SourceKind: "provider", ProviderInterfaceVersion: "identity-interface-v1"},
	}, "principal:service:quant", "quant_analysis")
	if err != nil {
		t.Fatalf("BuildCrossSectionalResearchSnapshot() error = %v", err)
	}
	return snapshot
}
