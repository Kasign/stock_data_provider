package app

import "testing"

func TestCrossSectionalResearchPayloadRejectsIncompleteEvidenceWithoutReasons(t *testing.T) {
	payload := validCrossSectionalResearchPayload()
	payload.Securities[0].OutcomeBars = nil
	if err := payload.Validate(); err == nil {
		t.Fatal("incomplete outcome bars without a missing reason were accepted")
	}
}

func TestCrossSectionalResearchPayloadRejectsBarsWithoutCloseEvidence(t *testing.T) {
	payload := validCrossSectionalResearchPayload()
	payload.Securities[0].FeatureBars[0].Close = nil
	if err := payload.Validate(); err == nil {
		t.Fatal("a daily bar without an exact close was accepted")
	}
}

func TestCrossSectionalResearchPayloadRejectsUnsupportedUniverseAndMissingIdentity(t *testing.T) {
	payload := CrossSectionalResearchPayload{
		SchemaVersion:       CrossSectionalResearchPayloadSchemaVersion,
		PayloadKind:         CrossSectionalResearchPayloadKind,
		UniverseKind:        "all_a_shares",
		UniverseComplete:    true,
		ExpectedMemberCount: 1,
		Securities:          []CrossSectionalResearchSecurity{{Membership: CrossSectionalResearchMembership{Symbol: "600000"}}},
	}
	if err := payload.Validate(); err == nil {
		t.Fatal("unsupported all-A universe and incomplete identity must be rejected")
	}
}

func TestCrossSectionalResearchPayloadFingerprintRequiresValidPayload(t *testing.T) {
	if _, err := FingerprintCrossSectionalResearchPayload(CrossSectionalResearchPayload{}); err == nil {
		t.Fatal("invalid payload must not receive a content fingerprint")
	}
}

func validCrossSectionalResearchPayload() CrossSectionalResearchPayload {
	closeValue := "10.25"
	baseCloseValue := "10.20"
	outcomeCloseValue := "10.30"
	return CrossSectionalResearchPayload{
		SchemaVersion:                     CrossSectionalResearchPayloadSchemaVersion,
		PayloadKind:                       CrossSectionalResearchPayloadKind,
		DecisionDate:                      "2026-12-24",
		DecisionAsOf:                      "2026-12-24T08:00:00Z",
		ResearchSystemAsOf:                "2026-12-27T08:00:00Z",
		HistoryStartDate:                  "2026-12-24",
		OutcomeEndDate:                    "2026-12-25",
		FeatureAdjustmentBasis:            AdjustmentNone,
		FeatureAdjustmentReferenceDate:    "2026-12-24",
		FeatureAdjustmentAlgorithmVersion: "none",
		OutcomeAdjustmentBasis:            AdjustmentNone,
		OutcomeAdjustmentReferenceDate:    "2026-12-25",
		OutcomeAdjustmentAlgorithmVersion: "none",
		TradingCalendarRef:                "calendar:2026-12",
		FeatureTradingDates:               []string{"2026-12-24"},
		OutcomeTradingDates:               []string{"2026-12-25"},
		UniverseKind:                      "explicit_symbols",
		UniverseComplete:                  true,
		ExpectedMemberCount:               1,
		QualityStatus:                     QualityValid,
		Securities: []CrossSectionalResearchSecurity{{
			Membership: CrossSectionalResearchMembership{
				SecurityID:        "CN_SECURITY_SYMBOL:600000",
				IdentifierKind:    "normalized_symbol",
				Symbol:            "600000",
				StatusOnDecision:  "listing_date_on_or_before_decision_date",
				SourceRef:         "explicit_symbols",
				IdentitySourceRef: "security-status",
				QualityStatus:     QualityValid,
			},
			FeatureBars: []CrossSectionalResearchBar{{
				TradeDate:                  "2026-12-24",
				Close:                      &closeValue,
				CloseEvidence:              &CrossSectionalResearchDecimalEvidence{EvidenceKind: "observed_token", SourceToken: "10.25"},
				AdjustmentBasis:            AdjustmentNone,
				AdjustmentAlgorithmVersion: "none",
				TradingStatus:              "traded",
				SourceRef:                  "provider-a",
				ProviderCode:               "provider-a",
				QualityStatus:              QualityValid,
			}},
			OutcomeBaseClose:                      &baseCloseValue,
			OutcomeBaseTradeDate:                  "2026-12-24",
			OutcomeBaseAdjustmentBasis:            AdjustmentNone,
			OutcomeBaseSourceRef:                  "provider-a",
			OutcomeBaseQualityStatus:              QualityValid,
			OutcomeBaseEvidence:                   &CrossSectionalResearchDecimalEvidence{EvidenceKind: "observed_token", SourceToken: "10.20"},
			OutcomeBaseAdjustmentAlgorithmVersion: "none",
			OutcomeBars: []CrossSectionalResearchBar{{
				TradeDate:                  "2026-12-25",
				Close:                      &outcomeCloseValue,
				CloseEvidence:              &CrossSectionalResearchDecimalEvidence{EvidenceKind: "observed_token", SourceToken: "10.30"},
				AdjustmentBasis:            AdjustmentNone,
				AdjustmentAlgorithmVersion: "none",
				TradingStatus:              "traded",
				SourceRef:                  "provider-a",
				ProviderCode:               "provider-a",
				QualityStatus:              QualityValid,
			}},
			QualityStatus: QualityValid,
		}},
	}
}

func TestBuildCrossSectionalResearchSnapshotBindsManifestAndPayload(t *testing.T) {
	payload := validCrossSectionalResearchPayload()

	snapshot, err := BuildCrossSectionalResearchSnapshot(payload, []CrossSectionalResearchSource{
		{SourceRef: "explicit_symbols", SourceKind: "user_input", SourceVersion: "user-supplied-symbol-list-v1"},
		{SourceRef: "provider-a", SourceKind: "provider", ProviderInterfaceVersion: "provider-interface-v1"},
		{SourceRef: "security-status", SourceKind: "provider", ProviderInterfaceVersion: "identity-interface-v1"},
	}, "principal:service:quant", "quant_analysis")
	if err != nil {
		t.Fatalf("BuildCrossSectionalResearchSnapshot() error = %v", err)
	}
	if err := snapshot.Verify(); err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	snapshot.Payload.DecisionDate = "2026-12-23"
	if err := snapshot.Verify(); err == nil {
		t.Fatal("mutated payload must fail snapshot verification")
	}
}

func TestCrossSectionalResearchPayloadAllowsPerSecurityAdjustmentAlgorithms(t *testing.T) {
	payload := validCrossSectionalResearchPayload()
	first := payload.Securities[0]
	second := first
	second.Membership.Symbol = "600001.SH"
	second.Membership.SecurityID = "CN_SECURITY_SYMBOL:600001.SH"
	second.OutcomeBaseSourceRef = "provider-b"
	second.OutcomeBaseAdjustmentAlgorithmVersion = "adjust-v2"
	second.OutcomeBaseAdjustmentBasis = AdjustmentForward
	second.FeatureBars = append([]CrossSectionalResearchBar(nil), first.FeatureBars...)
	second.OutcomeBars = append([]CrossSectionalResearchBar(nil), first.OutcomeBars...)
	for i := range second.FeatureBars {
		second.FeatureBars[i].AdjustmentBasis = AdjustmentBackward
		second.FeatureBars[i].AdjustmentAlgorithmVersion = "feature-v2"
	}
	for i := range second.OutcomeBars {
		second.OutcomeBars[i].AdjustmentBasis = AdjustmentForward
		second.OutcomeBars[i].AdjustmentAlgorithmVersion = "adjust-v2"
		second.OutcomeBars[i].SourceRef = "provider-b"
		second.OutcomeBars[i].ProviderCode = "provider-b"
	}
	payload.Securities[0].FeatureBars[0].AdjustmentBasis = AdjustmentBackward
	payload.Securities[0].FeatureBars[0].AdjustmentAlgorithmVersion = "feature-v1"
	payload.Securities[0].OutcomeBaseAdjustmentBasis = AdjustmentForward
	payload.Securities[0].OutcomeBaseAdjustmentAlgorithmVersion = "adjust-v1"
	payload.Securities[0].OutcomeBars[0].AdjustmentBasis = AdjustmentForward
	payload.Securities[0].OutcomeBars[0].AdjustmentAlgorithmVersion = "adjust-v1"
	payload.FeatureAdjustmentBasis = AdjustmentBackward
	payload.OutcomeAdjustmentBasis = AdjustmentForward
	payload.Securities = append(payload.Securities, second)
	payload.ExpectedMemberCount = 2
	payload.FeatureAdjustmentAlgorithmVersion = ""
	payload.OutcomeAdjustmentAlgorithmVersion = ""
	if err := payload.Validate(); err != nil {
		t.Fatalf("different securities may carry their own adjustment algorithm versions: %v", err)
	}
}

func TestCrossSectionalResearchPayloadRejectsOptionalValueWithoutEvidence(t *testing.T) {
	payload := validCrossSectionalResearchPayload()
	openValue := "10.20"
	payload.Securities[0].FeatureBars[0].Open = &openValue
	if err := payload.Validate(); err == nil {
		t.Fatal("optional OHLC value without exact source evidence was accepted")
	}
}

func TestCrossSectionalResearchPayloadRejectsEvidenceWithoutOptionalValue(t *testing.T) {
	payload := validCrossSectionalResearchPayload()
	payload.Securities[0].FeatureBars[0].OpenEvidence = &CrossSectionalResearchDecimalEvidence{
		EvidenceKind: "observed_token", SourceToken: "10.20",
	}
	if err := payload.Validate(); err == nil {
		t.Fatal("orphan optional-field evidence was accepted")
	}
}

func TestCrossSectionalResearchPayloadRejectsUnknownTradingStatus(t *testing.T) {
	payload := validCrossSectionalResearchPayload()
	payload.Securities[0].FeatureBars[0].TradingStatus = "suspended"
	if err := payload.Validate(); err == nil {
		t.Fatal("a daily bar with an ungrounded trading status was accepted")
	}
}

func TestCrossSectionalResearchPayloadRejectsMixedAlgorithmsWithinOneFeatureSeries(t *testing.T) {
	payload := validCrossSectionalResearchPayload()
	payload.FeatureAdjustmentBasis = AdjustmentBackward
	payload.FeatureAdjustmentAlgorithmVersion = ""
	payload.Securities[0].FeatureBars[0].AdjustmentBasis = AdjustmentBackward
	payload.Securities[0].FeatureBars[0].AdjustmentAlgorithmVersion = "feature-v1"
	second := payload.Securities[0].FeatureBars[0]
	second.TradeDate = "2026-12-23"
	second.AdjustmentAlgorithmVersion = "feature-v2"
	payload.HistoryStartDate = "2026-12-23"
	payload.FeatureTradingDates = []string{"2026-12-23", "2026-12-24"}
	payload.Securities[0].FeatureBars = append([]CrossSectionalResearchBar{second}, payload.Securities[0].FeatureBars...)
	if err := payload.Validate(); err == nil {
		t.Fatal("one security feature series with mixed adjustment algorithms was accepted")
	}
}

func TestCrossSectionalResearchPayloadRejectsOutcomeBaseCloseFromWrongTradeDate(t *testing.T) {
	payload := validCrossSectionalResearchPayload()
	payload.Securities[0].OutcomeBaseTradeDate = "2026-12-23"
	if err := payload.Validate(); err == nil {
		t.Fatal("OutcomeBaseClose from a date other than DecisionDate was accepted")
	}
}


func TestCrossSectionalTradingDatesMustReachWindowEnd(t *testing.T) {
	if validCrossSectionalTradingDates([]string{"2026-12-24"}, "2026-12-23", "2026-12-25", true) {
		t.Fatal("feature calendar that omits DecisionDate was accepted")
	}
	if validCrossSectionalTradingDates([]string{"2026-12-24"}, "2026-12-23", "2026-12-25", false) {
		t.Fatal("outcome calendar that omits OutcomeEndDate was accepted")
	}
}

