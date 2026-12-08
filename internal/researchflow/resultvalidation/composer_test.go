package resultvalidation

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	llmapp "example.com/stock-analysis-flow/internal/llm"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
)

func validCompositionInput() ResultCompositionInput {
	now := time.Date(2026, 11, 9, 8, 0, 0, 0, time.UTC)
	return ResultCompositionInput{
		RunID: "run-1", SystemAsOf: now,
		Context: researchapp.ResearchContext{
			SchemaVersion: "1.0.0", ContextID: "ctx-1", ContextVersion: 1,
			ResearchQuestion: "分析目标证券", Scope: "stock", SubjectRefs: []string{"600000.SH"},
			SystemAsOf: now,
			SectionRefs: []researchapp.ContextSectionRef{{
				SectionID: "market", SectionVersion: "1", SourceOwner: "data",
				SourceRefs: []string{"snapshot-1"}, EvidenceRefs: []string{"ev-1"},
				QualityStatus: "valid", Required: true, Included: true, AssembledAt: now, SystemAsOf: now,
			}},
			QualitySummary:   researchapp.ContextQualitySummary{Status: "valid", ReasonCodes: []string{}},
			IncludedSections: []string{"market"}, OmittedSections: []researchapp.ContextOmittedSection{},
			BuilderVersion: "builder-v1", CreatedAt: now,
		},
		Evidence: []researchapp.EvidenceRecord{{
			EvidenceDraft: researchapp.EvidenceDraft{
				EvidenceType: "fact", SourceOwner: "data", SourceRef: "snapshot-1",
				SourceVersion: nil, SourceLocator: nil, DerivedFromRefs: []string{},
				ClaimRef:    stringPointer("clm-1"),
				SubjectRefs: []string{"600000.SH"}, PublishedAt: nil, AvailableAt: timePointer(now.Add(-time.Minute)),
				SystemObservedAt: now, ValidTimeStart: nil, ValidTimeEnd: nil, SystemAsOf: now,
				Stance: "supports", QualityStatus: "valid", ContentLevel: "summary",
				AuthorizationRef: "auth-ev-1", Limitations: []string{"仅覆盖已授权的输入快照"},
			},
			EvidenceID:         "ev-1",
			ContentFingerprint: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		}},
		Claims: []researchapp.Claim{{
			ClaimID: "clm-1", ClaimVersion: 1, Statement: "成交量保持稳定",
			EpistemicType: "reported_fact", ScopeRefs: []string{"600000.SH"},
			SystemAsOf: now, SupportingEvidenceRefs: []string{"ev-1"},
			ContradictingEvidenceRefs: []string{}, RequiredDataRefs: []string{},
			InvalidationConditions: []string{}, Status: "proposed", Limitations: []string{},
		}},
		Conclusion: ReportConclusionInput{
			Text: "本次任务覆盖量化与新闻结论，报告仅供研究参考。", Actionability: "research_only",
			DataStatus: "complete", DegradeReasons: []string{}, NewsConclusionRefs: []string{"clm-1"},
			GeneratorVersion: "research-report-conclusion-rules/1.0.0",
		},
		ExplanationStatus: "complete",
		LLMResponse: &llmapp.ModelResponse{
			RequestID: "req-1", CorrelationID: "corr-1", SystemAsOf: now,
			ProviderID: "provider-a", ResponseID: "resp-1",
			Status: llmapp.ResponseCompleted, OutputItems: []llmapp.OutputItem{},
			OutputText:     "基于已提供证据，成交量变化需要结合价格结构观察。",
			ModelRequested: "model-a", ModelActual: "model-a", ModelVersion: "v1",
			StartedAt: now, FinishedAt: now, DurationMS: 1,
		},
		Limitations: []string{"仅覆盖已授权的输入快照"},
	}
}

func TestComposeResultKeepsFactsEvidenceExplanationAndRiskSeparate(t *testing.T) {
	input := validCompositionInput()
	input.QuantResults = []QuantResultEnvelope{validQuantResult(), riskEnvelopeV2(t, authoritativeRiskDecision())}
	input.Limitations = append(input.Limitations, "硬门禁已触发")
	registry, err := NewQuantOwnerPayloadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	result, err := ComposeResult(input, registry)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.QuantResults) != 2 || !result.QuantResults[0].Usable ||
		len(result.Evidence) != 1 || len(result.Claims) != 1 ||
		result.Explanation == nil || result.Explanation.Authority != LLMExplanationAuthority ||
		result.RiskDecision == nil || result.RiskDecision.Status != "reject" {
		t.Fatalf("unexpected composed result: %+v", result)
	}
	if result.QuantResults[0].Result.Payload[0] != '{' ||
		result.Explanation.Text == "" || result.RiskDecision.Status != "reject" {
		t.Fatal("composition changed or dropped source facts")
	}
	input.Evidence[0].EvidenceDraft.SubjectRefs[0] = "mutated"
	input.Claims[0].Statement = "mutated"
	if result.Evidence[0].SubjectRefs[0] != "600000.SH" || result.Claims[0].Statement == "mutated" {
		t.Fatal("composed result did not isolate mutable source slices")
	}
}

func TestComposeResultRetainsNonUsableQuantResultsWithoutPromotingThem(t *testing.T) {
	input := validCompositionInput()
	quant := validQuantResult()
	quant.QualityStatus = "unknown"
	input.QuantResults = []QuantResultEnvelope{quant}
	input.Limitations = append(input.Limitations, "quality_not_usable")
	registry, err := NewQuantOwnerPayloadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	result, err := ComposeResult(input, registry)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.QuantResults) != 1 || result.QuantResults[0].Usable ||
		len(result.QuantResults[0].ReasonCodes) != 1 || result.QuantResults[0].ReasonCodes[0] != "quality_not_usable" {
		t.Fatalf("non-usable Quant result was dropped or promoted: %+v", result.QuantResults)
	}
}

func TestComposeResultRejectsMissingEvidenceReferencesAndAsOfMismatch(t *testing.T) {
	input := validCompositionInput()
	input.Claims[0].SupportingEvidenceRefs = []string{"missing-evidence"}
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("missing evidence reference should fail, got %v", err)
	}
	input = validCompositionInput()
	input.Context.SystemAsOf = input.SystemAsOf.Add(time.Second)
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("Context as-of mismatch should fail, got %v", err)
	}
}

func TestComposeResultRejectsIncompleteOrToolCallingLLMResponse(t *testing.T) {
	input := validCompositionInput()
	input.LLMResponse.Status = llmapp.ResponseIncomplete
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidLLMExplanation) {
		t.Fatalf("incomplete LLM response should fail, got %v", err)
	}
	input = validCompositionInput()
	input.LLMResponse.ToolCalls = []llmapp.ModelToolCall{{CallID: "call-1", Name: "tool", ArgumentsJSON: "{}"}}
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidLLMExplanation) {
		t.Fatalf("tool call response should not be treated as explanation, got %v", err)
	}
}

func TestComposeResultRejectsRequiredOmittedSectionMarkedValid(t *testing.T) {
	input := validCompositionInput()
	input.Context.SectionRefs[0].Included = false
	input.Context.IncludedSections = []string{}
	input.Context.OmittedSections = []researchapp.ContextOmittedSection{{
		SectionID: "market", SourceOwner: "data", ReasonCode: "unavailable",
		Required: true, SourceRefs: []string{}, SafeMessage: "必需数据暂不可用",
	}}
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("required omitted section cannot remain valid, got %v", err)
	}

	input = validCompositionInput()
	input.Context.OmittedSections = []researchapp.ContextOmittedSection{{
		SectionID: "alpha", SourceOwner: "data", ReasonCode: "unavailable",
		Required: true, SourceRefs: []string{}, SafeMessage: "必需数据暂不可用",
	}}
	input.Context.QualitySummary.Status = "degraded"
	input.Limitations = append(input.Limitations, "必需数据暂不可用")
	if _, err := ComposeResult(input, nil); err != nil {
		t.Fatalf("degraded Context should preserve required omission, got %v", err)
	}
}

func TestComposeResultRejectsBrokenContextReferences(t *testing.T) {
	input := validCompositionInput()
	input.Context.IncludedSections = []string{"missing-section"}
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("included section without ContextSectionRef should fail, got %v", err)
	}
}
func TestComposeResultRejectsRiskPassUsingUnusableQuantResult(t *testing.T) {
	input := validCompositionInput()
	quant := validQuantResult()
	quant.QualityStatus = "unknown"
	decision := authoritativeRiskDecision()
	decision.Status = "pass"
	decision.Reasons[0].Status = "not_triggered"
	input.QuantResults = []QuantResultEnvelope{quant, riskEnvelopeV2(t, decision)}
	input.Limitations = append(input.Limitations, "quality_not_usable")
	registry, err := NewQuantOwnerPayloadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ComposeResult(input, registry); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("RiskDecision pass must not consume unusable Quant result, got %v", err)
	}
}
func TestComposeResultAcceptsRiskReferencesResolvedByContextAndQuant(t *testing.T) {
	input := validCompositionInput()
	input.QuantResults = []QuantResultEnvelope{validQuantResult(), riskEnvelopeV2(t, authoritativeRiskDecision())}
	input.Limitations = append(input.Limitations, "硬门禁已触发")
	registry, err := NewQuantOwnerPayloadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	result, err := ComposeResult(input, registry)
	if err != nil {
		t.Fatal(err)
	}
	if result.RiskDecision == nil || result.RiskDecision.Status != "reject" {
		t.Fatalf("authoritative Quant RiskDecision was not projected: %+v", result.RiskDecision)
	}

	decision := authoritativeRiskDecision()
	decision.InputRefs = []string{"quant_result:sha256:" + strings.Repeat("b", 64)}
	input.QuantResults[1] = riskEnvelopeV2(t, decision)
	if _, err := ComposeResult(input, registry); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("unknown near-match Quant result reference must fail closed, got %v", err)
	}
}
func TestComposeResultAllowsEvidenceKnowledgeCutoffEarlierThanRun(t *testing.T) {
	input := validCompositionInput()
	input.Evidence[0].EvidenceDraft.SystemAsOf = input.SystemAsOf.Add(-time.Hour)
	input.Evidence[0].EvidenceDraft.SystemObservedAt = input.SystemAsOf.Add(-2 * time.Hour)
	input.Evidence[0].EvidenceDraft.AvailableAt = timePointer(input.SystemAsOf.Add(-90 * time.Minute))
	if _, err := ComposeResult(input, nil); err != nil {
		t.Fatalf("older Evidence system_as_of should remain valid: %v", err)
	}
}

func TestComposeResultRejectsEvidenceOutsideStrictPIT(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*researchapp.EvidenceDraft, time.Time)
	}{
		{
			name: "available_at unknown",
			mutate: func(draft *researchapp.EvidenceDraft, _ time.Time) {
				draft.AvailableAt = nil
			},
		},
		{
			name: "available_at after evidence cutoff",
			mutate: func(draft *researchapp.EvidenceDraft, cutoff time.Time) {
				value := cutoff.Add(time.Second)
				draft.AvailableAt = &value
			},
		},
		{
			name: "available_at not UTC",
			mutate: func(draft *researchapp.EvidenceDraft, cutoff time.Time) {
				value := cutoff.Add(-time.Minute).In(time.FixedZone("offset", 8*60*60))
				draft.AvailableAt = &value
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validCompositionInput()
			test.mutate(&input.Evidence[0].EvidenceDraft, input.Evidence[0].EvidenceDraft.SystemAsOf)
			if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
				t.Fatalf("non-strict-PIT Evidence must be rejected, got %v", err)
			}
		})
	}
}

func TestComposeResultAllowsSourceMarkedUnknownAvailabilityOnlyInDegradedPIT(t *testing.T) {
	input := validCompositionInput()
	draft := &input.Evidence[0].EvidenceDraft
	draft.SourceOwner = "news"
	draft.AvailableAt = nil
	draft.Limitations = append(draft.Limitations, "news_available_at_unverified")
	input.EvidencePITMode = researchapp.ReportPITModeDegraded
	input.Conclusion.DataStatus = "degraded"
	input.Conclusion.Actionability = "research_only"
	input.Conclusion.DegradeReasons = []string{"available_at_unverified"}
	input.Limitations = append(input.Limitations, "news_available_at_unverified")
	result, err := ComposeResult(input, nil)
	if err != nil {
		t.Fatalf("explicitly degraded, source-marked Evidence should remain usable with its limitation: %v", err)
	}
	if result.Conclusion.DataStatus != "degraded" || result.Conclusion.Actionability != "research_only" ||
		!containsExactValue(result.Limitations, "news_available_at_unverified") {
		t.Fatalf("unverified availability was not preserved as a report limitation: %+v", result)
	}
}

func TestComposeResultRejectsUnverifiedAvailabilityWithoutDegradedModeOrSourceMarker(t *testing.T) {
	tests := []struct {
		name        string
		mode        string
		marker      bool
		sourceOwner string
	}{
		{name: "strict mode with source marker", mode: researchapp.ReportPITModeStrict, marker: true},
		{name: "degraded mode without source marker", mode: researchapp.ReportPITModeDegraded},
		{name: "non-News source with marker", mode: researchapp.ReportPITModeDegraded, marker: true, sourceOwner: "data"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validCompositionInput()
			input.Evidence[0].EvidenceDraft.AvailableAt = nil
			if test.sourceOwner != "" {
				input.Evidence[0].EvidenceDraft.SourceOwner = test.sourceOwner
			}
			input.EvidencePITMode = test.mode
			if test.marker {
				input.Evidence[0].EvidenceDraft.Limitations = append(
					input.Evidence[0].EvidenceDraft.Limitations, "news_available_at_unverified",
				)
			}
			if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
				t.Fatalf("unverified availability must fail without both explicit degraded mode and source marker, got %v", err)
			}
		})
	}
}

func timePointer(value time.Time) *time.Time {
	return &value
}

func stringPointer(value string) *string {
	return &value
}

func TestComposeResultRejectsUnknownEvidenceSourceOwner(t *testing.T) {
	input := validCompositionInput()
	input.Evidence[0].EvidenceDraft.SourceOwner = "unknown"
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("unknown Evidence source owner should fail, got %v", err)
	}

	input = validCompositionInput()
	input.Context.SectionRefs[0].SourceOwner = "unknown"
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("unknown Context section source owner should fail, got %v", err)
	}
}

func TestComposeResultRejectsCyclicEvidenceDerivation(t *testing.T) {
	input := validCompositionInput()
	second := input.Evidence[0]
	second.EvidenceID = "ev-2"
	second.ContentFingerprint = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	second.EvidenceDraft.SourceRef = "snapshot-2"
	second.EvidenceDraft.DerivedFromRefs = []string{"ev-1"}
	input.Evidence[0].EvidenceDraft.DerivedFromRefs = []string{"ev-2"}
	input.Evidence = append(input.Evidence, second)

	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("cyclic Evidence derivation should fail, got %v", err)
	}
}

func TestComposeResultRejectsInvalidUTF8AcrossNestedInputs(t *testing.T) {
	invalid := string([]byte{0xff})
	tests := []struct {
		name   string
		mutate func(*ResultCompositionInput)
	}{
		{name: "run id", mutate: func(input *ResultCompositionInput) { input.RunID = invalid }},
		{name: "context section", mutate: func(input *ResultCompositionInput) { input.Context.SectionRefs[0].SectionID = invalid }},
		{name: "evidence source", mutate: func(input *ResultCompositionInput) { input.Evidence[0].SourceRef = invalid }},
		{name: "claim statement", mutate: func(input *ResultCompositionInput) { input.Claims[0].Statement = invalid }},
		{name: "llm explanation", mutate: func(input *ResultCompositionInput) { input.LLMResponse.OutputText = invalid }},
		{name: "limitation", mutate: func(input *ResultCompositionInput) { input.Limitations[0] = invalid }},
		{name: "quant raw payload", mutate: func(input *ResultCompositionInput) {
			quant := validQuantResult()
			quant.Payload = []byte(`{"value":"` + invalid + `"}`)
			input.QuantResults = []QuantResultEnvelope{quant}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validCompositionInput()
			test.mutate(&input)
			if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
				t.Fatalf("invalid UTF-8 must be rejected before composition/JSON cloning, got %v", err)
			}
		})
	}
}

func TestComposeResultAcceptsEvidenceWithoutClaimRefCache(t *testing.T) {
	input := validCompositionInput()
	input.Evidence[0].ClaimRef = nil
	if _, err := ComposeResult(input, nil); err != nil {
		t.Fatalf("Evidence without a claim_ref cache must be accepted: %v", err)
	}
}

func TestComposeResultRejectsInconsistentClaimEvidenceLinks(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ResultCompositionInput)
	}{
		{
			name: "evidence points to unknown claim",
			mutate: func(input *ResultCompositionInput) {
				input.Evidence[0].ClaimRef = stringPointer("clm-missing")
			},
		},
		{
			name: "duplicate claim id with different version",
			mutate: func(input *ResultCompositionInput) {
				second := input.Claims[0]
				second.ClaimVersion = 2
				input.Claims = append(input.Claims, second)
			},
		},
		{
			name: "claim without any evidence basis",
			mutate: func(input *ResultCompositionInput) {
				input.Claims[0].SupportingEvidenceRefs = []string{}
				input.Claims[0].ContradictingEvidenceRefs = []string{}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validCompositionInput()
			test.mutate(&input)
			if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
				t.Fatalf("inconsistent Claim/Evidence link must fail closed, got %v", err)
			}
		})
	}
}

func TestComposeResultRejectsEvidenceOutsideIncludedContextSections(t *testing.T) {
	input := validCompositionInput()
	second := input.Evidence[0]
	second.EvidenceID = "ev-2"
	second.SourceRef = "snapshot-2"
	second.ContentFingerprint = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	second.ClaimRef = stringPointer("clm-2")
	input.Evidence = append(input.Evidence, second)
	claim := input.Claims[0]
	claim.ClaimID = "clm-2"
	claim.SupportingEvidenceRefs = []string{"ev-2"}
	input.Claims = append(input.Claims, claim)

	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("Evidence not included by Context must fail closed, got %v", err)
	}
}

func TestComposeResultRejectsFreeFormLimitations(t *testing.T) {
	input := validCompositionInput()
	input.Limitations = []string{"LLM 自行生成的限制"}
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("free-form Limitations must fail closed, got %v", err)
	}
}

func TestComposeResultEmptyLimitationsRequireAuthoritativeDecision(t *testing.T) {
	input := validCompositionInput()
	input.Evidence[0].Limitations = []string{}
	input.Limitations = []string{}
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidResultComposition) {
		t.Fatalf("empty Limitations without authoritative decision must fail, got %v", err)
	}

	input = validCompositionInput()
	input.Evidence[0].Limitations = []string{}
	input.Limitations = []string{}
	input.Context.QualitySummary.ReasonCodes = []string{"no_known_limitation"}
	composed, err := ComposeResult(input, nil)
	if err != nil {
		t.Fatalf("authoritative no_known_limitation decision should be accepted: %v", err)
	}
	if len(composed.Limitations) != 0 {
		t.Fatalf("no_known_limitation should project empty Limitations, got %v", composed.Limitations)
	}
}

func TestComposeResultRejectsIncompleteLLMResponseIdentity(t *testing.T) {
	input := validCompositionInput()
	input.LLMResponse.ModelActual = ""
	if _, err := ComposeResult(input, nil); !errors.Is(err, ErrInvalidLLMExplanation) {
		t.Fatalf("LLM response without actual model identity must fail, got %v", err)
	}
}

// TestResultCompositionInputHasNoStandaloneRiskDecision proves the composition
// API cannot accept a second, unbound risk source beside Quant risk Envelopes.
func TestResultCompositionInputHasNoStandaloneRiskDecision(t *testing.T) {
	if _, exists := reflect.TypeOf(ResultCompositionInput{}).FieldByName("RiskDecision"); exists {
		t.Fatal("ResultCompositionInput must not expose a standalone RiskDecision input")
	}
}
