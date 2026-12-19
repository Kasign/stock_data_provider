package resultvalidation

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

// ErrRunResultNotPersistable is returned when a composed result lacks the
// minimum facts, provenance and non-authoritative explanation required for the
// Researchflow-owned RunResult resource.
var ErrRunResultNotPersistable = errors.New("Researchflow RunResult is not persistable")

// RunResultPayloadSchemaVersion is the immutable schema version of the
// persisted RunResult payload. It is separate from Run Schema versions and
// from the Quant/Research source resource versions.
const RunResultPayloadSchemaVersion = "2.4.0"

// PersistedLLMFailure contains safe, structured diagnostics for a failed model explanation.
type PersistedLLMFailure struct {
	ReasonCode        string `json:"reason_code"`
	SafeMessage       string `json:"safe_message"`
	ProviderID        string `json:"provider_id,omitempty"`
	ModelID           string `json:"model_id,omitempty"`
	RequestID         string `json:"request_id,omitempty"`
	GatewayRequestID  string `json:"gateway_request_id,omitempty"`
	UpstreamRequestID string `json:"upstream_request_id,omitempty"`
	ResponseStatus    string `json:"response_status,omitempty"`
	ErrorKind         string `json:"error_kind,omitempty"`
	ErrorCode         string `json:"error_code,omitempty"`
	HTTPStatus        *int   `json:"http_status,omitempty"`
	Retryable         *bool  `json:"retryable,omitempty"`
	RetryAfterSeconds *int64 `json:"retry_after_seconds,omitempty"`
	ContextStatus     string `json:"context_status,omitempty"`
	DurationMS        int64  `json:"duration_ms"`
	TimeoutBudgetMS   int64  `json:"timeout_budget_ms"`
}

// PersistedLLMExplanation keeps the model explanation explicitly
// non-authoritative and records which response produced it.
type PersistedLLMExplanation struct {
	Text           string `json:"text"`
	ProviderID     string `json:"provider_id"`
	ModelRequested string `json:"model_requested"`
	ModelActual    string `json:"model_actual"`
	ModelVersion   string `json:"model_version"`
	ResponseID     string `json:"response_id"`
	Authority      string `json:"authority"`
}

// RunResultSourceRefs carries identities of source resources. Displayable, Run-bound
// Quant payloads, Research Claims and authorized News excerpts are projected separately.
type RunResultSourceRefs struct {
	ContextID           string   `json:"context_id"`
	ContextVersion      int64    `json:"context_version"`
	ContextSourceRefs   []string `json:"context_source_refs"`
	ContextEvidenceRefs []string `json:"context_evidence_refs"`
	QuantResultRefs     []string `json:"quant_result_refs"`
	QuantSnapshotRefs   []string `json:"quant_snapshot_refs"`
	EvidenceRefs        []string `json:"evidence_refs"`
	ClaimRefs           []string `json:"claim_refs"`
}

// PersistedConclusion is the deterministic Research-owned report conclusion.
// It is required and never derived from LLM output.
type PersistedConclusion struct {
	Text               string   `json:"text"`
	Actionability      string   `json:"actionability"`
	DataStatus         string   `json:"data_status"`
	DegradeReasons     []string `json:"degrade_reasons"`
	NewsConclusionRefs []string `json:"news_conclusion_refs"`
	GeneratorVersion   string   `json:"generator_version"`
}

// PersistedNewsItem is the authorized News metadata and optional source excerpt shown in the report.
type PersistedNewsItem struct {
	EvidenceID         string     `json:"evidence_id"`
	NewsID             string     `json:"news_id"`
	SourceRef          string     `json:"source_ref"`
	CanonicalURL       string     `json:"canonical_url,omitempty"`
	Title              string     `json:"title"`
	PublisherName      string     `json:"publisher_name"`
	PublisherDomain    string     `json:"publisher_domain"`
	PublishedAt        *time.Time `json:"published_at"`
	AvailableAt        *time.Time `json:"available_at"`
	ContentLevel       string     `json:"content_level"`
	ContentExcerpt     string     `json:"content_excerpt"`
	QualityStatus      string     `json:"quality_status"`
	AvailabilityStatus string     `json:"availability_status"`
	Limitations        []string   `json:"limitations"`
}

// PersistedNewsClaim is the Research-owned rule conclusion tied to Evidence.
type PersistedNewsClaim struct {
	ClaimID                   string   `json:"claim_id"`
	Statement                 string   `json:"statement"`
	EpistemicType             string   `json:"epistemic_type"`
	SupportingEvidenceRefs    []string `json:"supporting_evidence_refs"`
	ContradictingEvidenceRefs []string `json:"contradicting_evidence_refs"`
	Limitations               []string `json:"limitations"`
}

// PersistedQuantDetail carries the validated Run-associated Quant payload for display.
type PersistedQuantDetail struct {
	ResultID          string          `json:"result_id"`
	ResultType        string          `json:"result_type"`
	SecurityID        string          `json:"security_id"`
	TradeDate         string          `json:"trade_date"`
	Period            string          `json:"period"`
	QualityStatus     string          `json:"quality_status"`
	ResultStatus      string          `json:"result_status"`
	Payload           json.RawMessage `json:"payload"`
	InputSnapshotRefs []string        `json:"input_snapshot_refs"`
}

// RunResultPayload is the only persistable projection of a complete report.
// RiskDecision is an authoritative projection from the Quant risk Envelope,
// not a copied Quant resource.
type RunResultPayload struct {
	SchemaVersion      string                   `json:"schema_version"`
	RunRef             string                   `json:"run_ref"`
	SystemAsOf         string                   `json:"system_as_of"`
	Sources            RunResultSourceRefs      `json:"sources"`
	Conclusion         PersistedConclusion      `json:"conclusion"`
	Explanation        *PersistedLLMExplanation `json:"explanation,omitempty"`
	ExplanationStatus  string                   `json:"explanation_status"`
	ExplanationFailure *PersistedLLMFailure     `json:"explanation_failure,omitempty"`
	RiskDecision       *RiskDecision            `json:"risk_decision,omitempty"`
	NewsItems          []PersistedNewsItem      `json:"news_items"`
	NewsClaims         []PersistedNewsClaim     `json:"news_claims"`
	QuantDetails       []PersistedQuantDetail   `json:"quant_details"`
	Limitations        []string                 `json:"limitations"`
}

// RunResultFromComposed requires Quant results and an authoritative Risk
// decision; news Evidence/Claims may be empty and are then represented by
// degraded Context/Conclusion metadata. trustedRunRef comes from finalization.
func RunResultFromComposed(composed ComposedResearchResult, trustedRunRef string) (RunResultPayload, error) {
	if strings.TrimSpace(trustedRunRef) == "" || trustedRunRef != strings.TrimSpace(trustedRunRef) ||
		strings.TrimSpace(composed.RunID) == "" || trustedRunRef != composed.RunID {
		return RunResultPayload{}, fmt.Errorf("%w: run_ref is missing or does not match the composed Run", ErrRunResultNotPersistable)
	}
	if composed.SystemAsOf.IsZero() || !isUTC(composed.SystemAsOf) {
		return RunResultPayload{}, fmt.Errorf("%w: system_as_of must be UTC", ErrRunResultNotPersistable)
	}
	if strings.TrimSpace(composed.Context.ContextID) == "" ||
		composed.Context.ContextID != strings.TrimSpace(composed.Context.ContextID) ||
		composed.Context.ContextVersion <= 0 {
		return RunResultPayload{}, fmt.Errorf("%w: Research Context identity is missing", ErrRunResultNotPersistable)
	}
	if len(composed.QuantResults) == 0 {
		return RunResultPayload{}, fmt.Errorf("%w: complete report needs Quant results", ErrRunResultNotPersistable)
	}
	riskDecision, err := authoritativeRunResultRiskDecision(composed)
	if err != nil {
		return RunResultPayload{}, err
	}
	explanation, err := persistableExplanation(composed.Explanation, composed.ExplanationStatus)
	if err != nil {
		return RunResultPayload{}, err
	}
	explanationFailure, err := persistableExplanationFailure(composed.ExplanationFailure, composed.ExplanationStatus)
	if err != nil {
		return RunResultPayload{}, err
	}
	conclusion, err := persistableConclusion(composed.Conclusion)
	if err != nil {
		return RunResultPayload{}, err
	}
	if conclusion.Actionability == "actionable" && riskDecision.Status != "pass" {
		return RunResultPayload{}, fmt.Errorf("%w: actionable conclusion requires a pass risk decision", ErrRunResultNotPersistable)
	}

	contextSourceRefs := make([]string, 0)
	contextEvidenceRefs := make([]string, 0)
	for _, section := range composed.Context.SectionRefs {
		if !section.Included {
			continue
		}
		for _, ref := range section.SourceRefs {
			if err := validateRunResultRef(ref); err != nil {
				return RunResultPayload{}, err
			}
			contextSourceRefs = append(contextSourceRefs, ref)
		}
		for _, ref := range section.EvidenceRefs {
			if err := validateRunResultRef(ref); err != nil {
				return RunResultPayload{}, err
			}
			contextEvidenceRefs = append(contextEvidenceRefs, ref)
		}
	}

	quantResultRefs := make([]string, 0, len(composed.QuantResults))
	quantSnapshotRefs := make([]string, 0)
	hasUsableQuant := false
	for _, quantResult := range composed.QuantResults {
		if err := validateRunResultRef(quantResult.Result.ResultID); err != nil {
			return RunResultPayload{}, err
		}
		quantResultRefs = append(quantResultRefs, quantResult.Result.ResultID)
		for _, snapshotRef := range quantResult.Result.InputSnapshotRefs {
			if err := validateRunResultRef(snapshotRef); err != nil {
				return RunResultPayload{}, err
			}
			quantSnapshotRefs = append(quantSnapshotRefs, snapshotRef)
		}
		if quantResult.Usable {
			hasUsableQuant = true
		}
	}
	// A valid authoritative RiskDecision is itself a reportable Quant result,
	// including reject/unknown outcomes.
	if riskDecision.DecisionID != "" {
		hasUsableQuant = true
	}
	if !hasUsableQuant {
		return RunResultPayload{}, fmt.Errorf("%w: complete report needs at least one usable Quant result", ErrRunResultNotPersistable)
	}

	evidenceRefs := make([]string, 0, len(composed.Evidence))
	for _, evidence := range composed.Evidence {
		if err := validateRunResultRef(evidence.EvidenceID); err != nil {
			return RunResultPayload{}, err
		}
		evidenceRefs = append(evidenceRefs, evidence.EvidenceID)
	}
	claimRefs := make([]string, 0, len(composed.Claims))
	for _, claim := range composed.Claims {
		if err := validateRunResultRef(claim.ClaimID); err != nil {
			return RunResultPayload{}, err
		}
		claimRefs = append(claimRefs, claim.ClaimID)
	}
	limitations, err := cloneJSON(composed.Limitations)
	if err != nil {
		return RunResultPayload{}, fmt.Errorf("%w: copy limitations: %v", ErrRunResultNotPersistable, err)
	}
	riskDecision, err = cloneJSON(riskDecision)
	if err != nil {
		return RunResultPayload{}, fmt.Errorf("%w: copy risk decision: %v", ErrRunResultNotPersistable, err)
	}

	payload := RunResultPayload{
		SchemaVersion: RunResultPayloadSchemaVersion,
		RunRef:        trustedRunRef,
		SystemAsOf:    composed.SystemAsOf.UTC().Format(time.RFC3339Nano),
		Sources: RunResultSourceRefs{
			ContextID:           composed.Context.ContextID,
			ContextVersion:      composed.Context.ContextVersion,
			ContextSourceRefs:   sortedUniqueRunResultRefs(contextSourceRefs),
			ContextEvidenceRefs: sortedUniqueRunResultRefs(contextEvidenceRefs),
			QuantResultRefs:     sortedUniqueRunResultRefs(quantResultRefs),
			QuantSnapshotRefs:   sortedUniqueRunResultRefs(quantSnapshotRefs),
			EvidenceRefs:        sortedUniqueRunResultRefs(evidenceRefs),
			ClaimRefs:           sortedUniqueRunResultRefs(claimRefs),
		},
		Conclusion:         conclusion,
		Explanation:        explanation,
		ExplanationStatus:  composed.ExplanationStatus,
		ExplanationFailure: explanationFailure,
		RiskDecision:       &riskDecision,
		NewsItems:          []PersistedNewsItem{},
		NewsClaims:         []PersistedNewsClaim{},
		QuantDetails:       []PersistedQuantDetail{},
		Limitations:        limitations,
	}
	isolated, err := cloneJSON(payload)
	if err != nil {
		return RunResultPayload{}, fmt.Errorf("%w: copy RunResult payload: %v", ErrRunResultNotPersistable, err)
	}
	return isolated, nil
}

// authoritativeRunResultRiskDecision independently revalidates the Quant-owned
// risk Envelope and verifies that the composed view is exactly its projection.
func authoritativeRunResultRiskDecision(composed ComposedResearchResult) (RiskDecision, error) {
	if composed.RiskDecision == nil {
		return RiskDecision{}, fmt.Errorf("%w: complete report needs a Quant risk Envelope projection", ErrRunResultNotPersistable)
	}
	var source *QuantValidation
	for index := range composed.QuantResults {
		candidate := &composed.QuantResults[index]
		if candidate.Result.ResultType != "risk" {
			continue
		}
		if source != nil {
			return RiskDecision{}, fmt.Errorf("%w: multiple Quant risk Envelopes", ErrRunResultNotPersistable)
		}
		source = candidate
	}
	if source == nil {
		return RiskDecision{}, fmt.Errorf("%w: complete report needs one authoritative Quant risk Envelope", ErrRunResultNotPersistable)
	}
	registry, err := NewQuantOwnerPayloadRegistry()
	if err != nil {
		return RiskDecision{}, fmt.Errorf("%w: initialize Quant validator: %v", ErrRunResultNotPersistable, err)
	}
	validated, err := registry.Validate(source.Result, ValidationPolicy{
		ExpectedSystemAsOf: composed.SystemAsOf,
		// 与 Projector 的首次校验保持一致：仅允许明确拒绝的 Risk 没有快照引用。
		// 最终持久化复核不能意外推翻前一阶段已经确认的 Risk reject。
		AllowEmptyRejectedRiskInputs: true,
		AllowDegraded:                true,
	})
	if err != nil {
		return RiskDecision{}, fmt.Errorf("%w: Quant risk Envelope is invalid: %v", ErrRunResultNotPersistable, err)
	}
	projected, err := RiskDecisionFromQuantEnvelope(validated.Result)
	if err != nil {
		return RiskDecision{}, fmt.Errorf("%w: Quant risk projection: %v", ErrRunResultNotPersistable, err)
	}
	// A rejected Risk result is a valid terminal decision. A failed result remains
	// non-usable and is reportable only as an authoritative unknown decision.
	switch source.Result.ResultStatus {
	case "completed":
		if projected.Status != "pass" || !validated.Usable {
			return RiskDecision{}, fmt.Errorf("%w: completed risk result is not a usable pass decision", ErrRunResultNotPersistable)
		}
	case "rejected":
		if projected.Status != "reject" || !validated.Usable || len(validated.ReasonCodes) != 0 {
			return RiskDecision{}, fmt.Errorf("%w: rejected risk result is not a valid reject decision", ErrRunResultNotPersistable)
		}
	case "failed":
		if projected.Status != "unknown" || len(validated.ReasonCodes) != 1 || validated.ReasonCodes[0] != "result_not_completed" {
			return RiskDecision{}, fmt.Errorf("%w: failed risk result is not a valid unknown decision", ErrRunResultNotPersistable)
		}
	default:
		return RiskDecision{}, fmt.Errorf("%w: unsupported risk result status %q", ErrRunResultNotPersistable, source.Result.ResultStatus)
	}
	if !reflect.DeepEqual(projected, *composed.RiskDecision) {
		return RiskDecision{}, fmt.Errorf("%w: composed RiskDecision differs from the Quant-owned projection", ErrRunResultNotPersistable)
	}
	return projected, nil
}

func persistableConclusion(value ReportConclusion) (PersistedConclusion, error) {
	if err := validateRunResultNamedRef("conclusion.text", value.Text); err != nil {
		return PersistedConclusion{}, err
	}
	if err := validateRunResultNamedRef("conclusion.generator_version", value.GeneratorVersion); err != nil {
		return PersistedConclusion{}, err
	}
	switch value.Actionability {
	case "actionable", "research_only":
	default:
		return PersistedConclusion{}, fmt.Errorf("%w: conclusion.actionability is invalid", ErrRunResultNotPersistable)
	}
	switch value.DataStatus {
	case "complete", "degraded":
	default:
		return PersistedConclusion{}, fmt.Errorf("%w: conclusion.data_status is invalid", ErrRunResultNotPersistable)
	}
	if value.DegradeReasons == nil || value.NewsConclusionRefs == nil {
		return PersistedConclusion{}, fmt.Errorf("%w: conclusion arrays must be non-null", ErrRunResultNotPersistable)
	}
	for _, ref := range value.DegradeReasons {
		if err := validateRunResultRef(ref); err != nil {
			return PersistedConclusion{}, err
		}
	}
	for _, ref := range value.NewsConclusionRefs {
		if err := validateRunResultRef(ref); err != nil {
			return PersistedConclusion{}, err
		}
	}
	if value.Actionability == "actionable" && value.DataStatus != "complete" {
		return PersistedConclusion{}, fmt.Errorf("%w: actionable conclusion must be complete", ErrRunResultNotPersistable)
	}
	if value.DataStatus == "complete" && len(value.DegradeReasons) > 0 {
		return PersistedConclusion{}, fmt.Errorf("%w: complete conclusion must not carry degrade reasons", ErrRunResultNotPersistable)
	}
	if value.DataStatus == "degraded" && len(value.DegradeReasons) == 0 {
		return PersistedConclusion{}, fmt.Errorf("%w: degraded conclusion requires degrade reasons", ErrRunResultNotPersistable)
	}
	return PersistedConclusion{
		Text: value.Text, Actionability: value.Actionability, DataStatus: value.DataStatus,
		DegradeReasons:     sortedUniqueRunResultRefs(value.DegradeReasons),
		NewsConclusionRefs: sortedUniqueRunResultRefs(value.NewsConclusionRefs),
		GeneratorVersion:   value.GeneratorVersion,
	}, nil
}

func persistableExplanationFailure(value *PersistedLLMFailure, status string) (*PersistedLLMFailure, error) {
	if status != "failed" {
		if value != nil {
			return nil, fmt.Errorf("%w: explanation failure details require explanation_status=failed", ErrRunResultNotPersistable)
		}
		return nil, nil
	}
	if value == nil {
		value = &PersistedLLMFailure{ReasonCode: "explanation_failed", SafeMessage: "模型解释生成失败；可结合请求标识查看服务端日志"}
	}
	if strings.TrimSpace(value.ReasonCode) == "" || strings.TrimSpace(value.SafeMessage) == "" || value.DurationMS < 0 || value.TimeoutBudgetMS < 0 {
		return nil, fmt.Errorf("%w: explanation failure diagnostics are invalid", ErrRunResultNotPersistable)
	}
	if value.HTTPStatus != nil && (*value.HTTPStatus < 100 || *value.HTTPStatus > 599) {
		return nil, fmt.Errorf("%w: explanation failure HTTP status is invalid", ErrRunResultNotPersistable)
	}
	if value.RetryAfterSeconds != nil && *value.RetryAfterSeconds < 0 {
		return nil, fmt.Errorf("%w: explanation failure retry-after is invalid", ErrRunResultNotPersistable)
	}
	copy := *value
	if value.HTTPStatus != nil {
		status := *value.HTTPStatus
		copy.HTTPStatus = &status
	}
	if value.Retryable != nil {
		retryable := *value.Retryable
		copy.Retryable = &retryable
	}
	if value.RetryAfterSeconds != nil {
		seconds := *value.RetryAfterSeconds
		copy.RetryAfterSeconds = &seconds
	}
	return &copy, nil
}

func persistableExplanation(value *LLMExplanation, status string) (*PersistedLLMExplanation, error) {
	if value == nil {
		if status == "complete" {
			return nil, fmt.Errorf("%w: explanation_status=complete requires an explanation", ErrRunResultNotPersistable)
		}
		switch status {
		case "absent", "failed", "unconfigured":
			return nil, nil
		default:
			return nil, fmt.Errorf("%w: explanation_status is invalid", ErrRunResultNotPersistable)
		}
	}
	if status != "complete" {
		return nil, fmt.Errorf("%w: an explanation requires explanation_status=complete", ErrRunResultNotPersistable)
	}
	if strings.TrimSpace(value.Text) == "" ||
		value.Authority != LLMExplanationAuthority {
		return nil, fmt.Errorf("%w: non-authoritative explanation is invalid", ErrRunResultNotPersistable)
	}
	for name, field := range map[string]string{
		"provider_id":     value.ProviderID,
		"model_requested": value.ModelRequested,
		"model_actual":    value.ModelActual,
		"model_version":   value.ModelVersion,
		"response_id":     value.ResponseID,
	} {
		if err := validateRunResultNamedRef(name, field); err != nil {
			return nil, err
		}
	}
	return &PersistedLLMExplanation{
		Text:           value.Text,
		ProviderID:     value.ProviderID,
		ModelRequested: value.ModelRequested,
		ModelActual:    value.ModelActual,
		ModelVersion:   value.ModelVersion,
		ResponseID:     value.ResponseID,
		Authority:      value.Authority,
	}, nil
}

func validateRunResultRef(value string) error {
	if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
		return fmt.Errorf("%w: source ref is invalid", ErrRunResultNotPersistable)
	}
	return nil
}

func validateRunResultNamedRef(name, value string) error {
	if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
		return fmt.Errorf("%w: %s is invalid", ErrRunResultNotPersistable, name)
	}
	return nil
}

func sortedUniqueRunResultRefs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
