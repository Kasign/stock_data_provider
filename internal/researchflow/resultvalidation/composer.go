package resultvalidation

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	llmapp "example.com/stock-analysis-flow/internal/llm"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
)

var (
	ErrInvalidResultComposition = errors.New("invalid Researchflow result composition")
	ErrInvalidLLMExplanation    = errors.New("invalid non-authoritative LLM explanation")
)

const LLMExplanationAuthority = "non_authoritative"

// ResultCompositionInput keeps facts, evidence, risk and model explanation in
// separate typed inputs. No LLM field can replace a Quant or Research field.
type ResultCompositionInput struct {
	RunID        string
	SystemAsOf   time.Time
	Context      researchapp.ResearchContext
	QuantResults []QuantResultEnvelope
	Evidence     []researchapp.EvidenceRecord
	Claims       []researchapp.Claim
	// Conclusion is the deterministic Research-owned Run-level conclusion.
	// The LLM never produces or modifies it.
	Conclusion ReportConclusionInput
	// ExplanationStatus is complete, absent, failed or unconfigured.
	ExplanationStatus string
	LLMResponse       *llmapp.ModelResponse
	Limitations       []string
	QuantPolicy       ValidationPolicy
}

// ReportConclusionInput is the caller-supplied rule-generated conclusion.
type ReportConclusionInput struct {
	Text               string
	Actionability      string
	DataStatus         string
	DegradeReasons     []string
	NewsConclusionRefs []string
	GeneratorVersion   string
}

// ReportConclusion is the validated conclusion kept in the composed result.
type ReportConclusion struct {
	Text               string
	Actionability      string
	DataStatus         string
	DegradeReasons     []string
	NewsConclusionRefs []string
	GeneratorVersion   string
}

// LLMExplanation is explicitly non-authoritative and never carries Quant
// values, Research evidence state or RiskDecision fields.
type LLMExplanation struct {
	Text           string
	ProviderID     string
	ModelRequested string
	ModelActual    string
	ModelVersion   string
	ResponseID     string
	Authority      string
}

// ComposedResearchResult preserves source facts in independent fields. It
// deliberately does not calculate a score or aggregate an actionable status.
type ComposedResearchResult struct {
	RunID              string
	SystemAsOf         time.Time
	Context            researchapp.ResearchContext
	QuantResults       []QuantValidation
	Evidence           []researchapp.EvidenceRecord
	Claims             []researchapp.Claim
	Conclusion         ReportConclusion
	Explanation        *LLMExplanation
	ExplanationStatus  string
	ExplanationFailure *PersistedLLMFailure
	RiskDecision       *RiskDecision
	Limitations        []string
}

// ComposeResult validates each source layer and returns a separated result.
// The caller must fetch Research/Quant data through their public Facades and
// complete current Owner authorization before passing protected content.
// ComposeResult 是报告内容进入最终组合前的最后一道确定性校验。
// 它分别检查 Research Context、Evidence、Claim、Quant Envelope、Risk 和 LLM 解释，
// 然后把它们放在不同字段中。它不会把这些内容混成一个总分，也不允许 LLM 修改事实或风险结论。
func ComposeResult(input ResultCompositionInput, quantRegistry *Registry) (ComposedResearchResult, error) {
	// 模型返回内容属于可选解释层；即使编码异常，也只能丢弃解释，不能阻断确定性报告。
	// 其余输入仍必须严格检查 UTF-8，避免权威数据在 JSON 编码时被静默替换。
	utf8Input := input
	utf8Input.LLMResponse = nil
	if err := validateUTF8Value(utf8Input); err != nil {
		return ComposedResearchResult{}, fmt.Errorf("%w: invalid UTF-8 in composition input: %v", ErrInvalidResultComposition, err)
	}
	if strings.TrimSpace(input.RunID) == "" || input.SystemAsOf.IsZero() || !isUTC(input.SystemAsOf) {
		return ComposedResearchResult{}, ErrInvalidResultComposition
	}
	if err := validateResearchContext(input.Context, input.SystemAsOf); err != nil {
		return ComposedResearchResult{}, err
	}
	// 历史研究中的 News Evidence 必须具有截止点前的精确时刻或已完整结束的上海自然日；采集时间不参与准入。
	evidenceIDs, err := validateResearchEvidence(input.Evidence, input.SystemAsOf)
	if err != nil {
		return ComposedResearchResult{}, err
	}
	contextSourceRefs, _, err := validateContextReferences(input.Context, evidenceIDs)
	if err != nil {
		return ComposedResearchResult{}, err
	}
	claimIDs, err := validateResearchClaims(input.Claims, evidenceIDs, input.SystemAsOf)
	if err != nil {
		return ComposedResearchResult{}, err
	}
	// The Claim is the authoritative side of the Claim↔Evidence link. Evidence
	// may optionally cache a claim_ref, but a missing cache is not a defect.
	if err := validateClaimEvidenceLinkage(input.Evidence, claimIDs); err != nil {
		return ComposedResearchResult{}, err
	}

	// Quant 结果逐条通过 Quant 自己的 Schema/业务规则验证，并核对 SystemAsOf。
	// 不能因为某条结果已经存在数据库中，就默认它的格式、时间和质量都正确。
	quantResults := make([]QuantValidation, 0, len(input.QuantResults))
	seenQuant := make(map[string]struct{}, len(input.QuantResults))
	for _, quantResult := range input.QuantResults {
		if quantRegistry == nil {
			return ComposedResearchResult{}, ErrPayloadValidatorUnavailable
		}
		validationPolicy := input.QuantPolicy
		validationPolicy.ExpectedSystemAsOf = input.SystemAsOf
		validated, err := quantRegistry.Validate(quantResult, validationPolicy)
		if err != nil {
			return ComposedResearchResult{}, fmt.Errorf("%w: Quant result: %v", ErrInvalidResultComposition, err)
		}
		if _, exists := seenQuant[validated.Result.ResultID]; exists {
			return ComposedResearchResult{}, fmt.Errorf("%w: duplicate Quant result %q", ErrInvalidResultComposition, validated.Result.ResultID)
		}
		seenQuant[validated.Result.ResultID] = struct{}{}
		quantResults = append(quantResults, validated)
	}

	// LLM 解释是可选内容，任何模型元数据或输出形态异常都只能让解释降级，不能阻断权威报告。
	// 研究时点、事实、结论和 Risk 已由上面的确定性输入独立校验，不使用模型回传值作为依据。
	var explanation *LLMExplanation
	explanationStatus := strings.ToLower(strings.TrimSpace(input.ExplanationStatus))
	if input.LLMResponse != nil {
		value, explanationErr := validateLLMExplanation(*input.LLMResponse)
		if explanationErr == nil {
			explanation = &value
			explanationStatus = "complete"
		} else {
			explanationStatus = "failed"
		}
	} else if explanationStatus == "complete" {
		// 上游声称解释成功却没有正文时，按解释失败记录，不影响报告本身。
		explanationStatus = "failed"
	}
	if explanationStatus == "" {
		explanationStatus = "absent"
	}
	if explanationStatus != "complete" && explanationStatus != "absent" &&
		explanationStatus != "failed" && explanationStatus != "unconfigured" {
		explanationStatus = "failed"
		explanation = nil
	}

	// RiskDecision 只能从已验证的 Quant risk Envelope 计算出来。
	// 不能由调用方单独传一个“通过”结果，也不能由 LLM 生成或修改。
	// 风险结论只从已通过 Quant Envelope 校验的 risk 结果投影，不接受独立输入。
	quantResultRefs := make(map[string]struct{}, len(quantResults))
	quantSnapshotRefs := make(map[string]struct{})
	unusableQuantRefs := make(map[string]struct{})
	for _, quantResult := range quantResults {
		resultID := quantResult.Result.ResultID
		quantResultRefs[resultID] = struct{}{}
		for _, snapshotRef := range quantResult.Result.InputSnapshotRefs {
			quantSnapshotRefs[snapshotRef] = struct{}{}
		}
		if !quantResult.Usable {
			unusableQuantRefs[resultID] = struct{}{}
		}
	}
	var riskDecision *RiskDecision
	for _, quantResult := range quantResults {
		if quantResult.Result.ResultType != "risk" {
			continue
		}
		if riskDecision != nil {
			return ComposedResearchResult{}, fmt.Errorf("%w: multiple Quant risk Envelopes", ErrInvalidResultComposition)
		}
		projected, err := RiskDecisionFromQuantEnvelope(quantResult.Result)
		if err != nil {
			return ComposedResearchResult{}, fmt.Errorf("%w: %v", ErrInvalidResultComposition, err)
		}
		if err := validateRiskReferences(projected, quantResultRefs, quantSnapshotRefs, unusableQuantRefs, contextSourceRefs, evidenceIDs); err != nil {
			return ComposedResearchResult{}, err
		}
		copyValue, err := cloneJSON(projected)
		if err != nil {
			return ComposedResearchResult{}, fmt.Errorf("%w: copy RiskDecision: %v", ErrInvalidResultComposition, err)
		}
		riskDecision = &copyValue
	}

	// 最后校验 Research 规则生成的结论是否与 Claims、Quant 结果和 RiskDecision 一致。
	// 例如结论声称 actionable，就必须满足 Risk pass 等确定性条件；自然语言解释不能绕过这些规则。
	conclusion, err := validateReportConclusion(input.Conclusion, claimIDs, riskDecision, quantResults)
	if err != nil {
		return ComposedResearchResult{}, err
	}

	contextCopy, err := cloneJSON(input.Context)
	if err != nil {
		return ComposedResearchResult{}, fmt.Errorf("%w: copy Research Context: %v", ErrInvalidResultComposition, err)
	}
	evidenceCopy, err := cloneJSON(input.Evidence)
	if err != nil {
		return ComposedResearchResult{}, fmt.Errorf("%w: copy Research Evidence: %v", ErrInvalidResultComposition, err)
	}
	claimsCopy, err := cloneJSON(input.Claims)
	if err != nil {
		return ComposedResearchResult{}, fmt.Errorf("%w: copy Research Claims: %v", ErrInvalidResultComposition, err)
	}
	limitations, err := authoritativeLimitations(input, quantResults, riskDecision)
	if err != nil {
		return ComposedResearchResult{}, err
	}
	// nil means the caller delegates Limitations to this authoritative projection.
	// A non-nil claim must still match it exactly.
	if input.Limitations != nil {
		providedLimitations := sortedUniqueRunResultRefs(input.Limitations)
		if !equalStringSlices(limitations, providedLimitations) {
			return ComposedResearchResult{}, fmt.Errorf("%w: Limitations must be the exact authoritative projection", ErrInvalidResultComposition)
		}
	}
	return ComposedResearchResult{
		RunID: input.RunID, SystemAsOf: input.SystemAsOf,
		Context: contextCopy, QuantResults: quantResults,
		Evidence: evidenceCopy, Claims: claimsCopy, Conclusion: conclusion,
		Explanation: explanation, ExplanationStatus: explanationStatus, RiskDecision: riskDecision,
		Limitations: limitations,
	}, nil
}

func validateContextReferences(value researchapp.ResearchContext, evidenceIDs map[string]struct{}) (map[string]struct{}, map[string]struct{}, error) {
	included := make(map[string]struct{}, len(value.IncludedSections))
	omitted := make(map[string]struct{}, len(value.OmittedSections))
	sourceRefs := make(map[string]struct{})
	includedEvidenceRefs := make(map[string]struct{})
	sectionIDs := make(map[string]struct{}, len(value.SectionRefs))
	for _, sectionID := range value.IncludedSections {
		if strings.TrimSpace(sectionID) == "" || sectionID != strings.TrimSpace(sectionID) {
			return nil, nil, fmt.Errorf("%w: invalid included section id", ErrInvalidResultComposition)
		}
		if _, exists := included[sectionID]; exists {
			return nil, nil, fmt.Errorf("%w: duplicate included section %q", ErrInvalidResultComposition, sectionID)
		}
		included[sectionID] = struct{}{}
	}
	for _, section := range value.SectionRefs {
		if _, exists := sectionIDs[section.SectionID]; exists {
			return nil, nil, fmt.Errorf("%w: duplicate Context section %q", ErrInvalidResultComposition, section.SectionID)
		}
		sectionIDs[section.SectionID] = struct{}{}
		if section.Included {
			if _, exists := included[section.SectionID]; !exists {
				return nil, nil, fmt.Errorf("%w: included section %q missing from included_sections", ErrInvalidResultComposition, section.SectionID)
			}
		} else if _, exists := included[section.SectionID]; exists {
			return nil, nil, fmt.Errorf("%w: excluded section %q listed as included", ErrInvalidResultComposition, section.SectionID)
		}
		if section.Included {
			for _, ref := range section.SourceRefs {
				if _, exists := sourceRefs[ref]; exists {
					// A source may legitimately support more than one section.
					continue
				}
				sourceRefs[ref] = struct{}{}
			}
			for _, ref := range section.EvidenceRefs {
				includedEvidenceRefs[ref] = struct{}{}
			}
		}
		for _, ref := range section.EvidenceRefs {
			if _, exists := evidenceIDs[ref]; !exists {
				return nil, nil, fmt.Errorf("%w: Context section %q references missing Evidence %q", ErrInvalidResultComposition, section.SectionID, ref)
			}
		}
	}
	for sectionID := range included {
		if _, exists := sectionIDs[sectionID]; !exists {
			return nil, nil, fmt.Errorf("%w: included section %q has no section reference", ErrInvalidResultComposition, sectionID)
		}
	}
	for evidenceID := range evidenceIDs {
		if _, exists := includedEvidenceRefs[evidenceID]; !exists {
			return nil, nil, fmt.Errorf("%w: Evidence %q is not included by Research Context", ErrInvalidResultComposition, evidenceID)
		}
	}
	for _, section := range value.OmittedSections {
		if strings.TrimSpace(section.SectionID) == "" || !validSourceOwner(section.SourceOwner) ||
			strings.TrimSpace(section.SafeMessage) == "" || section.SourceRefs == nil ||
			hasDuplicateOrInvalidRefs(section.SourceRefs) {
			return nil, nil, fmt.Errorf("%w: invalid omitted section %q", ErrInvalidResultComposition, section.SectionID)
		}
		switch section.ReasonCode {
		case "not_requested", "budget_exceeded", "unavailable", "unauthorized", "quality_rejected", "failed", "duplicate":
		default:
			return nil, nil, fmt.Errorf("%w: unsupported omitted-section reason %q", ErrInvalidResultComposition, section.ReasonCode)
		}
		if _, exists := omitted[section.SectionID]; exists {
			return nil, nil, fmt.Errorf("%w: duplicate omitted section %q", ErrInvalidResultComposition, section.SectionID)
		}
		if _, exists := included[section.SectionID]; exists {
			return nil, nil, fmt.Errorf("%w: section %q is both included and omitted", ErrInvalidResultComposition, section.SectionID)
		}
		omitted[section.SectionID] = struct{}{}
		if section.Required && value.QualitySummary.Status == "valid" {
			return nil, nil, fmt.Errorf("%w: required section %q omitted from a valid Context", ErrInvalidResultComposition, section.SectionID)
		}
	}
	return sourceRefs, includedEvidenceRefs, nil
}

// validateClaimEvidenceLinkage keeps an optional Evidence.claim_ref consistent
// without requiring it. Research Claims are the authoritative side of the link:
// validateResearchClaims already proves every referenced Evidence exists and is
// PIT-eligible, so a missing reverse cache is not a defect.
func validateClaimEvidenceLinkage(evidence []researchapp.EvidenceRecord, claimIDs map[string]struct{}) error {
	for _, record := range evidence {
		if record.ClaimRef == nil {
			continue
		}
		ref := strings.TrimSpace(*record.ClaimRef)
		if ref == "" || ref != *record.ClaimRef {
			return fmt.Errorf("%w: Evidence %q has an invalid claim_ref", ErrInvalidResultComposition, record.EvidenceID)
		}
		if _, exists := claimIDs[ref]; !exists {
			return fmt.Errorf("%w: Evidence %q references missing Claim %q", ErrInvalidResultComposition, record.EvidenceID, ref)
		}
	}
	return nil
}

// validateReportConclusion enforces the rule-generated report conclusion. It is
// the only allowed producer of actionable status: no LLM text can reach it.
func validateReportConclusion(
	input ReportConclusionInput,
	claimIDs map[string]struct{},
	risk *RiskDecision,
	quantResults []QuantValidation,
) (ReportConclusion, error) {
	if strings.TrimSpace(input.Text) == "" || strings.TrimSpace(input.Text) != input.Text {
		return ReportConclusion{}, fmt.Errorf("%w: conclusion.text is required without surrounding whitespace", ErrInvalidResultComposition)
	}
	switch input.Actionability {
	case "actionable", "research_only":
	default:
		return ReportConclusion{}, fmt.Errorf("%w: conclusion.actionability is invalid", ErrInvalidResultComposition)
	}
	switch input.DataStatus {
	case "complete", "degraded":
	default:
		return ReportConclusion{}, fmt.Errorf("%w: conclusion.data_status is invalid", ErrInvalidResultComposition)
	}
	if strings.TrimSpace(input.GeneratorVersion) == "" || strings.TrimSpace(input.GeneratorVersion) != input.GeneratorVersion {
		return ReportConclusion{}, fmt.Errorf("%w: conclusion.generator_version is required", ErrInvalidResultComposition)
	}
	for _, ref := range input.DegradeReasons {
		if strings.TrimSpace(ref) == "" || strings.TrimSpace(ref) != ref {
			return ReportConclusion{}, fmt.Errorf("%w: conclusion.degrade_reasons contains an invalid code", ErrInvalidResultComposition)
		}
	}
	for _, ref := range input.NewsConclusionRefs {
		if strings.TrimSpace(ref) == "" || strings.TrimSpace(ref) != ref {
			return ReportConclusion{}, fmt.Errorf("%w: conclusion.news_conclusion_refs contains an invalid ref", ErrInvalidResultComposition)
		}
		if _, exists := claimIDs[ref]; !exists {
			return ReportConclusion{}, fmt.Errorf("%w: conclusion references unknown news conclusion %q", ErrInvalidResultComposition, ref)
		}
	}
	degradeReasons := sortedUniqueRunResultRefs(input.DegradeReasons)
	if input.DataStatus == "complete" && len(degradeReasons) > 0 {
		return ReportConclusion{}, fmt.Errorf("%w: complete conclusion must not carry degrade reasons", ErrInvalidResultComposition)
	}
	if input.DataStatus == "degraded" && len(degradeReasons) == 0 {
		return ReportConclusion{}, fmt.Errorf("%w: degraded conclusion requires degrade reasons", ErrInvalidResultComposition)
	}
	if input.Actionability == "actionable" {
		if input.DataStatus != "complete" {
			return ReportConclusion{}, fmt.Errorf("%w: actionable conclusion requires complete data", ErrInvalidResultComposition)
		}
		if risk == nil || risk.Status != "pass" {
			return ReportConclusion{}, fmt.Errorf("%w: actionable conclusion requires a pass risk decision", ErrInvalidResultComposition)
		}
		for _, quantResult := range quantResults {
			if !quantResult.Usable {
				return ReportConclusion{}, fmt.Errorf("%w: actionable conclusion requires every Quant result to be usable", ErrInvalidResultComposition)
			}
		}
	}
	return ReportConclusion{
		Text: input.Text, Actionability: input.Actionability, DataStatus: input.DataStatus,
		DegradeReasons: degradeReasons, NewsConclusionRefs: sortedUniqueRunResultRefs(input.NewsConclusionRefs),
		GeneratorVersion: input.GeneratorVersion,
	}, nil
}

func validateExplanationStatus(value string, explanation *LLMExplanation) (string, error) {
	status := strings.ToLower(strings.TrimSpace(value))
	switch status {
	case "complete":
		if explanation == nil {
			return "", fmt.Errorf("%w: explanation_status=complete requires an explanation", ErrInvalidResultComposition)
		}
	case "absent", "failed", "unconfigured":
		if explanation != nil {
			return "", fmt.Errorf("%w: explanation_status=%s must not carry an explanation", ErrInvalidResultComposition, status)
		}
	case "":
		return "", fmt.Errorf("%w: explanation_status is required", ErrInvalidResultComposition)
	default:
		return "", fmt.Errorf("%w: explanation_status is invalid", ErrInvalidResultComposition)
	}
	return status, nil
}

// authoritativeLimitations derives Limitations only from Research/Quant/Risk
// authoritative sources. no_known_limitation is the explicit Research-side
// decision that permits an empty limitation set.
func authoritativeLimitations(input ResultCompositionInput, quantResults []QuantValidation, risk *RiskDecision) ([]string, error) {
	values := make([]string, 0)
	noKnownLimitation := false
	for _, code := range input.Context.QualitySummary.ReasonCodes {
		if code == "no_known_limitation" {
			noKnownLimitation = true
			continue
		}
		values = append(values, code)
	}
	for _, section := range input.Context.OmittedSections {
		values = append(values, section.SafeMessage)
	}
	for _, record := range input.Evidence {
		values = append(values, record.Limitations...)
	}
	for _, claim := range input.Claims {
		values = append(values, claim.Limitations...)
	}
	for _, quantResult := range quantResults {
		if quantResult.Usable {
			continue
		}
		// A rejected/failed risk envelope is a valid decision outcome, not a
		// generic execution-quality limitation. Its authoritative SafeMessage
		// values are projected from RiskDecision below.
		isRiskDecisionOutcome := quantResult.Result.ResultType == "risk" &&
			(quantResult.Result.ResultStatus == "rejected" || quantResult.Result.ResultStatus == "failed")
		if !isRiskDecisionOutcome {
			values = append(values, quantResult.ReasonCodes...)
		}
	}
	if risk != nil {
		for _, reason := range risk.Reasons {
			if reason.Status != "not_triggered" {
				values = append(values, reason.SafeMessage)
			}
		}
	}
	canonical := sortedUniqueRunResultRefs(values)
	if noKnownLimitation {
		if len(canonical) != 0 {
			return nil, fmt.Errorf("%w: no_known_limitation conflicts with authoritative limitation sources", ErrInvalidResultComposition)
		}
		return []string{}, nil
	}
	if len(canonical) == 0 {
		return nil, fmt.Errorf("%w: empty Limitations requires authoritative no_known_limitation decision", ErrInvalidResultComposition)
	}
	return canonical, nil
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func validDataAuthorizationInputRef(value string) bool {
	const prefix = "data_authorization:"
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	ref := strings.TrimPrefix(value, prefix)
	return ref != "" && len(ref) <= 256 && strings.TrimSpace(ref) == ref &&
		!strings.ContainsAny(ref, "\r\n\t")
}

func validateRiskReferences(value RiskDecision, quantResultRefs, quantSnapshotRefs, unusableQuantRefs, sourceRefs, evidenceIDs map[string]struct{}) error {
	for _, ref := range value.InputRefs {
		if _, unusable := unusableQuantRefs[ref]; unusable && value.Status == "pass" {
			return fmt.Errorf("%w: RiskDecision pass references unusable Quant result %q", ErrInvalidResultComposition, ref)
		}
		if _, quantResultExists := quantResultRefs[ref]; quantResultExists {
			continue
		}
		if _, quantSnapshotExists := quantSnapshotRefs[ref]; quantSnapshotExists {
			continue
		}
		if _, sourceExists := sourceRefs[ref]; sourceExists {
			continue
		}
		// Quant RiskDecision may carry Data-owned access-audit references.
		// They are accepted only in this exact typed form because the RiskDecision
		// itself comes from a validated Quant Envelope, not from the LLM or caller.
		if validDataAuthorizationInputRef(ref) {
			continue
		}
		return fmt.Errorf("%w: RiskDecision references unknown input %q", ErrInvalidResultComposition, ref)
	}
	for _, reason := range value.Reasons {
		for _, ref := range reason.EvidenceRefs {
			if _, exists := evidenceIDs[ref]; exists {
				continue
			}
			if _, exists := quantSnapshotRefs[ref]; exists {
				continue
			}
			if _, exists := sourceRefs[ref]; exists {
				continue
			}
			if validDataAuthorizationInputRef(ref) {
				continue
			}
			return fmt.Errorf("%w: RiskDecision reason %q references missing Evidence or input %q", ErrInvalidResultComposition, reason.Code, ref)
		}
	}
	return nil
}

func validateResearchContext(value researchapp.ResearchContext, expectedSystemAsOf time.Time) error {
	if strings.TrimSpace(value.ContextID) == "" || value.ContextVersion <= 0 ||
		strings.TrimSpace(value.ResearchQuestion) == "" || strings.TrimSpace(value.BuilderVersion) == "" ||
		!isUTC(value.SystemAsOf) || !value.SystemAsOf.Equal(expectedSystemAsOf) ||
		value.SectionRefs == nil || value.IncludedSections == nil || value.OmittedSections == nil ||
		value.QualitySummary.ReasonCodes == nil || strings.TrimSpace(value.QualitySummary.Status) == "" ||
		value.QualitySummary.MissingRequiredCount < 0 || value.QualitySummary.MissingOptionalCount < 0 ||
		value.QualitySummary.ConflictCount < 0 || value.QualitySummary.StaleCount < 0 {
		return fmt.Errorf("%w: Research Context is invalid or belongs to another system_as_of", ErrInvalidResultComposition)
	}
	if !isUTC(value.CreatedAt) {
		return fmt.Errorf("%w: Research Context created_at must be UTC", ErrInvalidResultComposition)
	}
	for _, section := range value.SectionRefs {
		if strings.TrimSpace(section.SectionID) == "" || strings.TrimSpace(section.SectionVersion) == "" ||
			!validSourceOwner(section.SourceOwner) || section.SourceRefs == nil || section.EvidenceRefs == nil ||
			strings.TrimSpace(section.QualityStatus) == "" || !isUTC(section.AssembledAt) ||
			!isUTC(section.SystemAsOf) || !section.SystemAsOf.Equal(expectedSystemAsOf) {
			return fmt.Errorf("%w: invalid Research Context section %q", ErrInvalidResultComposition, section.SectionID)
		}
	}
	return nil
}

func researchEvidencePublicationPITSafe(publishedAt *time.Time, publishedDate string, systemAsOf time.Time) bool {
	if publishedAt != nil {
		return publishedDate == "" && !publishedAt.IsZero() && isUTC(*publishedAt) && !publishedAt.After(systemAsOf)
	}
	if publishedDate == "" {
		return false
	}
	parsed, err := time.Parse("2006-01-02", publishedDate)
	if err != nil || parsed.Format("2006-01-02") != publishedDate {
		return false
	}
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		location = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return publishedDate < systemAsOf.In(location).Format("2006-01-02")
}

func validateResearchEvidence(values []researchapp.EvidenceRecord, expectedSystemAsOf time.Time) (map[string]struct{}, error) {
	ids := make(map[string]struct{}, len(values))
	for _, value := range values {
		draft := value.EvidenceDraft
		if strings.TrimSpace(value.EvidenceID) == "" || strings.TrimSpace(value.ContentFingerprint) == "" ||
			strings.TrimSpace(draft.SourceRef) == "" || draft.SourceRef != strings.TrimSpace(draft.SourceRef) ||
			!validSourceOwner(draft.SourceOwner) ||
			draft.DerivedFromRefs == nil || draft.SubjectRefs == nil || draft.Limitations == nil ||
			!isUTC(draft.SystemObservedAt) || !isUTC(draft.SystemAsOf) ||
			draft.SystemAsOf.After(expectedSystemAsOf) ||
			hasDuplicateOrInvalidRefs(draft.DerivedFromRefs) || hasDuplicateOrInvalidRefs(draft.SubjectRefs) ||
			hasDuplicateOrInvalidRefs(draft.Limitations) ||
			(draft.ClaimRef != nil && (strings.TrimSpace(*draft.ClaimRef) == "" || *draft.ClaimRef != strings.TrimSpace(*draft.ClaimRef))) {
			return nil, fmt.Errorf("%w: invalid Research Evidence %q", ErrInvalidResultComposition, value.EvidenceID)
		}
		// SystemObservedAt 是采集审计时间；只有 News 的 PublishedAt 决定新闻业务 PIT。
		if draft.SourceOwner == "news" && !researchEvidencePublicationPITSafe(draft.PublishedAt, draft.PublishedDate, draft.SystemAsOf) {
			return nil, fmt.Errorf("%w: News Evidence %q has an invalid published_at for its system_as_of",
				ErrInvalidResultComposition, value.EvidenceID)
		}
		if _, exists := ids[value.EvidenceID]; exists {
			return nil, fmt.Errorf("%w: duplicate Research Evidence %q", ErrInvalidResultComposition, value.EvidenceID)
		}
		ids[value.EvidenceID] = struct{}{}
	}
	for _, value := range values {
		for _, ref := range value.DerivedFromRefs {
			if _, exists := ids[ref]; !exists || ref == value.EvidenceID {
				return nil, fmt.Errorf("%w: Evidence %q references missing or self Evidence %q", ErrInvalidResultComposition, value.EvidenceID, ref)
			}
		}
	}
	if evidenceGraphHasCycle(values) {
		return nil, fmt.Errorf("%w: Research Evidence derivation contains a cycle", ErrInvalidResultComposition)
	}
	return ids, nil
}

func containsExactValue(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func validateResearchClaims(values []researchapp.Claim, evidenceIDs map[string]struct{}, expectedSystemAsOf time.Time) (map[string]struct{}, error) {
	seen := make(map[string]struct{}, len(values))
	claimIDs := make(map[string]struct{}, len(values))
	claimVersions := make(map[string]int, len(values))
	for _, value := range values {
		if strings.TrimSpace(value.ClaimID) == "" || value.ClaimVersion <= 0 ||
			strings.TrimSpace(value.Statement) == "" ||
			!isUTC(value.SystemAsOf) || !value.SystemAsOf.Equal(expectedSystemAsOf) ||
			value.ScopeRefs == nil || value.SupportingEvidenceRefs == nil ||
			value.ContradictingEvidenceRefs == nil || value.RequiredDataRefs == nil ||
			value.Limitations == nil ||
			hasDuplicateOrInvalidRefs(value.ScopeRefs) || hasDuplicateOrInvalidRefs(value.SupportingEvidenceRefs) ||
			hasDuplicateOrInvalidRefs(value.ContradictingEvidenceRefs) || hasDuplicateOrInvalidRefs(value.RequiredDataRefs) ||
			hasDuplicateOrInvalidRefs(value.Limitations) {
			return nil, fmt.Errorf("%w: invalid Research Claim %q", ErrInvalidResultComposition, value.ClaimID)
		}
		key := fmt.Sprintf("%s/%d", value.ClaimID, value.ClaimVersion)
		if _, exists := seen[key]; exists {
			return nil, fmt.Errorf("%w: duplicate Research Claim %q", ErrInvalidResultComposition, key)
		}
		seen[key] = struct{}{}
		if previous, exists := claimVersions[value.ClaimID]; exists && previous != value.ClaimVersion {
			return nil, fmt.Errorf("%w: Claim %q has conflicting versions", ErrInvalidResultComposition, value.ClaimID)
		}
		claimVersions[value.ClaimID] = value.ClaimVersion
		claimIDs[value.ClaimID] = struct{}{}
		if len(value.SupportingEvidenceRefs)+len(value.ContradictingEvidenceRefs) == 0 {
			return nil, fmt.Errorf("%w: Claim %q has no Evidence basis", ErrInvalidResultComposition, key)
		}
		referenced := make(map[string]struct{}, len(value.SupportingEvidenceRefs)+len(value.ContradictingEvidenceRefs))
		for _, ref := range value.SupportingEvidenceRefs {
			if _, exists := evidenceIDs[ref]; !exists || ref == "" {
				return nil, fmt.Errorf("%w: Claim %q references missing supporting Evidence %q", ErrInvalidResultComposition, key, ref)
			}
			referenced[ref] = struct{}{}
		}
		for _, ref := range value.ContradictingEvidenceRefs {
			if _, exists := evidenceIDs[ref]; !exists || ref == "" {
				return nil, fmt.Errorf("%w: Claim %q references missing contradicting Evidence %q", ErrInvalidResultComposition, key, ref)
			}
			if _, overlaps := referenced[ref]; overlaps {
				return nil, fmt.Errorf("%w: Claim %q uses one Evidence as both support and contradiction", ErrInvalidResultComposition, key)
			}
		}
		if value.EpistemicType == "hypothesis" &&
			(value.InvalidationConditions == nil || strings.TrimSpace(pointerValue(value.ValidationMethod)) == "" ||
				strings.TrimSpace(pointerValue(value.ExpectedObservation)) == "" ||
				len(value.InvalidationConditions) == 0) {
			return nil, fmt.Errorf("%w: Hypothesis %q lacks validation or invalidation fields", ErrInvalidResultComposition, key)
		}
	}
	return claimIDs, nil
}

func validateLLMExplanation(value llmapp.ModelResponse) (LLMExplanation, error) {
	// 只有“模型确实完成且返回了正文”决定解释能否展示。
	// Provider、模型版本、响应 ID、模型回传时间、工具调用元数据都不是研究事实，
	// 缺失或不匹配时不能连带阻断已经生成的确定性报告。
	if value.Status != llmapp.ResponseCompleted || strings.TrimSpace(value.OutputText) == "" ||
		!utf8.ValidString(value.OutputText) || value.Error != nil {
		return LLMExplanation{}, ErrInvalidLLMExplanation
	}
	return LLMExplanation{
		Text: value.OutputText, ProviderID: optionalLLMMetadata(value.ProviderID),
		ModelRequested: optionalLLMMetadata(value.ModelRequested), ModelActual: optionalLLMMetadata(value.ModelActual),
		ModelVersion: optionalLLMMetadata(value.ModelVersion), ResponseID: optionalLLMMetadata(value.ResponseID),
		Authority: LLMExplanationAuthority,
	}, nil
}

// optionalLLMMetadata 只保留可安全编码的模型追踪字段；缺失值不影响解释正文。
func optionalLLMMetadata(value string) string {
	if !utf8.ValidString(value) {
		return ""
	}
	return strings.TrimSpace(value)
}

func pointerValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func cloneJSON[T any](value T) (T, error) {
	var cloned T
	encoded, err := json.Marshal(value)
	if err != nil {
		return cloned, err
	}
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return cloned, err
	}
	return cloned, nil
}

// validSourceOwner 校验 Research 契约定义的证据来源归属模块。
func validSourceOwner(value string) bool {
	switch value {
	case "data", "news", "quant", "research":
		return true
	default:
		return false
	}
}

// evidenceGraphHasCycle 检查本次结果中的 Evidence 派生引用是否形成环。
func evidenceGraphHasCycle(values []researchapp.EvidenceRecord) bool {
	graph := make(map[string][]string, len(values))
	for _, value := range values {
		graph[value.EvidenceID] = value.DerivedFromRefs
	}

	// 0 表示未访问，1 表示递归栈中，2 表示已完成。
	state := make(map[string]uint8, len(graph))
	var visit func(string) bool
	visit = func(id string) bool {
		state[id] = 1
		for _, parentID := range graph[id] {
			switch state[parentID] {
			case 1:
				return true
			case 0:
				if visit(parentID) {
					return true
				}
			}
		}
		state[id] = 2
		return false
	}

	for id := range graph {
		if state[id] == 0 && visit(id) {
			return true
		}
	}
	return false
}
