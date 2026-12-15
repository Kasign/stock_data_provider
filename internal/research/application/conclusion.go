package application

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/platform/fault"
)

// Report conclusion rules are deterministic. The LLM never participates in
// their production; it may only add a separately stored, non-authoritative
// explanation after these conclusions exist.
const (
	ReportPITModeStrict        = "strict"
	ReportPITModeDegraded      = "degraded"
	NewsConclusionRuleSet      = "research-news-conclusion-rules/1.1.0"
	ReportConclusionRuleSet    = "research-report-conclusion-rules/1.2.0"
	newsConclusionDerivedFrom  = "derived_from_news_evidence"
	availableAtUnverifiedCode  = "available_at_unverified"
	newsConclusionsMissingCode = "news_conclusions_missing"
	quantStepNotSucceededFmt   = "quant_step_not_succeeded:%s"
)

// BuildNewsConclusionCommand derives one news conclusion from exactly one
// authorized Evidence record. It never accepts a caller-supplied statement.
type BuildNewsConclusionCommand struct {
	RunRef         string
	EvidenceRef    string
	SystemAsOf     time.Time
	CallerRef      string
	PurposeCode    string
	ContentTitle   string
	ContentExcerpt string
	ContentLevel   string
	// PITMode is strict (default) or degraded. Degraded allows an unknown
	// available_at and records the limitation on the Claim.
	PITMode string
	// IdempotencyKey 用于同一 Run/Evidence 的新闻结论重试复用 Claim。
	IdempotencyKey string
}

// NewsConclusion is the persisted Claim plus the deterministic text and the
// degradation reasons discovered while deriving it.
type NewsConclusion struct {
	Claim          Claim
	Text           string
	RuleSetVersion string
	DegradeReasons []string
}

// QuantStepSummary is a neutral view of one Quant Stage outcome. Research does
// not import Quant types.
type QuantStepSummary struct {
	StageCode   string
	Status      string
	Usable      bool
	ReasonCodes []string
	SecurityID  string
	TradeDate   string
	Highlights  []string
}

// RiskSummary is a neutral view of the authoritative risk conclusion.
type RiskSummary struct {
	Present     bool
	Status      string
	ReasonCodes []string
	Details     []string
}

// BuildReportConclusionCommand aggregates all Run-level inputs into one
// deterministic report conclusion.
type BuildReportConclusionCommand struct {
	RunRef             string
	SystemAsOf         time.Time
	NewsConclusionRefs []string
	QuantSteps         []QuantStepSummary
	Risk               RiskSummary
	DegradeReasons     []string
}

// ReportConclusion is a RunResult field, not a persisted Claim.
type ReportConclusion struct {
	Text               string
	Actionability      string
	DataStatus         string
	DegradeReasons     []string
	NewsConclusionRefs []string
	GeneratorVersion   string
}

// BuildNewsConclusion derives a reported-fact Claim from a single authorized
// Evidence record. The Evidence reference is the only authoritative link; the
// Evidence itself is not required to carry a claim_ref.
func (s *Service) BuildNewsConclusion(ctx context.Context, command BuildNewsConclusionCommand) (NewsConclusion, error) {
	if s == nil || s.claims == nil {
		return NewsConclusion{}, applicationFault(fault.ClassInternal, "research_claim_repository_not_configured", "Research Claim Repository is not configured", nil)
	}
	mode, ok := reportPITMode(command.PITMode)
	if !ok {
		return NewsConclusion{}, validationFault("invalid_news_conclusion_pit_mode", "news conclusion PIT mode must be strict or degraded", nil)
	}
	if ctx == nil || strings.TrimSpace(command.RunRef) == "" || strings.TrimSpace(command.RunRef) != command.RunRef ||
		strings.TrimSpace(command.EvidenceRef) == "" || strings.TrimSpace(command.EvidenceRef) != command.EvidenceRef ||
		strings.TrimSpace(command.CallerRef) == "" {
		return NewsConclusion{}, validationFault("invalid_news_conclusion_command", "run_ref, evidence_ref and trusted caller are required", nil)
	}
	if command.SystemAsOf.IsZero() || command.SystemAsOf.Location() != time.UTC {
		return NewsConclusion{}, validationFault("invalid_news_conclusion_system_as_of", "system_as_of must be a non-zero UTC timestamp", nil)
	}

	record, err := s.GetEvidence(ctx, EvidenceRef{
		EvidenceID: command.EvidenceRef, CallerRef: command.CallerRef, PurposeCode: command.PurposeCode,
	})
	if err != nil {
		return NewsConclusion{}, err
	}
	if record.EvidenceID != command.EvidenceRef {
		return NewsConclusion{}, applicationFault(fault.ClassInternal, "stored_evidence_identity_mismatch", "Stored Research Evidence identity does not match the requested reference", nil)
	}
	if mode == ReportPITModeStrict && record.AvailableAt == nil {
		return NewsConclusion{}, validationFault("news_conclusion_strict_pit_required", "strict news conclusion requires a source-proven available_at", nil)
	}
	// Evidence metadata is not a news conclusion. Without an authorized source
	// excerpt, keep the Evidence but do not persist a metadata-only reported_fact Claim.
	excerpt := strings.TrimSpace(command.ContentExcerpt)
	if excerpt == "" {
		return NewsConclusion{DegradeReasons: []string{"news_evidence_content_unavailable"}}, nil
	}
	if len(excerpt) > 4000 {
		return NewsConclusion{}, validationFault("news_conclusion_content_too_large", "news conclusion excerpt exceeds 4000 bytes", nil)
	}
	text := newsConclusionText(record, command.ContentTitle, excerpt)
	limitations := append([]string{}, record.Limitations...)
	limitations = append(limitations, newsConclusionDerivedFrom)
	if command.ContentLevel == "summary" {
		limitations = append(limitations, "news_source_summary_only")
	}
	degradeReasons := []string{}
	if record.AvailableAt == nil {
		limitations = append(limitations, availableAtUnverifiedCode)
		degradeReasons = append(degradeReasons, availableAtUnverifiedCode)
	}
	limitations = uniqueNonBlankSorted(limitations)
	degradeReasons = uniqueNonBlankSorted(degradeReasons)

	scopeRefs := append([]string{command.RunRef}, record.SubjectRefs...)
	claim, err := s.CreateClaim(ctx, CreateClaimCommand{
		Statement:                 text,
		EpistemicType:             "reported_fact",
		ScopeRefs:                 uniqueNonBlankSorted(scopeRefs),
		SystemAsOf:                command.SystemAsOf,
		SupportingEvidenceRefs:    []string{record.EvidenceID},
		ContradictingEvidenceRefs: []string{},
		RequiredDataRefs:          []string{},
		InvalidationConditions:    []string{},
		Status:                    "proposed",
		Limitations:               limitations,
		PITMode:                   mode,
		IdempotencyKey:            command.IdempotencyKey,
	})
	if err != nil {
		return NewsConclusion{}, err
	}
	return NewsConclusion{
		Claim: claim, Text: text, RuleSetVersion: NewsConclusionRuleSet, DegradeReasons: degradeReasons,
	}, nil
}

// BuildReportConclusion produces the deterministic Run-level conclusion. It
// fails closed without Quant results or an authoritative risk conclusion, and
// never marks a degraded report actionable.
func (s *Service) BuildReportConclusion(ctx context.Context, command BuildReportConclusionCommand) (ReportConclusion, error) {
	if ctx == nil || strings.TrimSpace(command.RunRef) == "" || strings.TrimSpace(command.RunRef) != command.RunRef {
		return ReportConclusion{}, validationFault("invalid_report_conclusion_command", "run_ref is required", nil)
	}
	if command.SystemAsOf.IsZero() || command.SystemAsOf.Location() != time.UTC {
		return ReportConclusion{}, validationFault("invalid_report_conclusion_system_as_of", "system_as_of must be a non-zero UTC timestamp", nil)
	}
	if !command.Risk.Present {
		return ReportConclusion{}, validationFault("report_conclusion_risk_required", "a complete report requires an authoritative risk conclusion", nil)
	}
	switch command.Risk.Status {
	case "pass", "reject", "unknown":
	default:
		return ReportConclusion{}, validationFault("invalid_report_conclusion_risk_status", "risk status must be pass, reject or unknown", nil)
	}
	if len(command.QuantSteps) == 0 {
		return ReportConclusion{}, validationFault("report_conclusion_quant_required", "a complete report requires at least one Quant result", nil)
	}

	reasons := append([]string{}, command.DegradeReasons...)
	newsConclusionRefs := uniqueNonBlankSorted(command.NewsConclusionRefs)
	usableCount := 0
	seenStageCodes := make(map[string]struct{}, len(command.QuantSteps))
	for _, step := range command.QuantSteps {
		if strings.TrimSpace(step.StageCode) == "" || strings.TrimSpace(step.StageCode) != step.StageCode {
			return ReportConclusion{}, validationFault("invalid_report_conclusion_quant_step", "Quant step stage_code is required and must be trimmed", nil)
		}
		if _, exists := seenStageCodes[step.StageCode]; exists {
			return ReportConclusion{}, validationFault("duplicate_report_conclusion_quant_step", "Quant step stage_code must be unique", nil)
		}
		seenStageCodes[step.StageCode] = struct{}{}
		switch step.Status {
		case "succeeded", "degraded", "failed", "blocked", "timed_out", "skipped", "cancelled", "excluded":
		default:
			return ReportConclusion{}, validationFault("invalid_report_conclusion_quant_step_status", "Quant step status must be terminal", nil)
		}
		if step.Usable && (step.Status == "succeeded" || step.Status == "degraded") {
			usableCount++
		}
		if step.Status == "succeeded" && step.Usable {
			continue
		}
		if command.Risk.Status == "reject" && step.Usable && step.Status == "degraded" &&
			(step.StageCode == "risk" || step.StageCode == "quant.risk") {
			// Risk reject is the intended business decision, not a failed Quant
			// execution. Preserve its blocking reasons without labelling the Stage failed.
			reasons = append(reasons, "risk_decision_rejected")
			reasons = append(reasons, command.Risk.ReasonCodes...)
			reasons = append(reasons, step.ReasonCodes...)
			continue
		}
		reasons = append(reasons, fmt.Sprintf(quantStepNotSucceededFmt, step.StageCode))
		reasons = append(reasons, step.ReasonCodes...)
	}
	if len(newsConclusionRefs) == 0 {
		reasons = append(reasons, newsConclusionsMissingCode)
	}
	reasons = uniqueNonBlankSorted(reasons)

	securityIDs, tradeDates, highlights := make([]string, 0), make([]string, 0), make([]string, 0)
	for _, step := range command.QuantSteps {
		if !step.Usable || (step.Status != "succeeded" && step.Status != "degraded") {
			continue
		}
		securityIDs = append(securityIDs, step.SecurityID)
		tradeDates = append(tradeDates, step.TradeDate)
		highlights = append(highlights, step.Highlights...)
	}
	securityIDs = uniqueNonBlankSorted(securityIDs)
	tradeDates = uniqueNonBlankSorted(tradeDates)
	highlights = uniqueNonBlankSorted(highlights)
	if len(securityIDs) == 0 {
		reasons = append(reasons, "quant_security_identity_missing")
	}
	reasons = uniqueNonBlankSorted(reasons)
	dataStatus := "complete"
	if len(reasons) > 0 {
		dataStatus = "degraded"
	}
	actionability := "research_only"
	if dataStatus == "complete" && command.Risk.Status == "pass" {
		actionability = "actionable"
	}
	text := fmt.Sprintf(
		"本次任务覆盖 %d 个量化步骤，其中 %d 个可用；生成 %d 条有授权内容摘录依据的新闻事实记录；风险门禁为 %s；数据状态为 %s。",
		len(command.QuantSteps), usableCount, len(newsConclusionRefs), command.Risk.Status, dataStatus,
	)
	if len(securityIDs) == 1 {
		text += "研究标的：" + securityIDs[0] + "。"
	} else if len(securityIDs) > 1 {
		text += "本次量化结果涉及多个标的：" + strings.Join(securityIDs, "、") + "。"
	} else {
		text += "量化结果未提供证券代码，标的身份无法确认。"
	}
	if len(tradeDates) == 1 {
		text += "量化交易日：" + tradeDates[0] + "。"
	}
	if len(highlights) > 0 {
		text += "量化观察：" + strings.Join(highlights, "；") + "。"
	}
	riskDetails := uniqueNonBlankSorted(command.Risk.Details)
	if len(riskDetails) > 0 {
		text += "风险门禁说明：" + strings.Join(riskDetails, "；") + "。"
	}
	if dataStatus == "degraded" {
		text += "降级原因：" + strings.Join(reasons, "、") + "。"
	}
	if actionability == "actionable" {
		text += "全部步骤严格通过且风险结论为 pass，可用于决策。"
	} else {
		text += "报告仅供研究参考，不得作为交易信号。"
	}
	return ReportConclusion{
		Text: text, Actionability: actionability, DataStatus: dataStatus,
		DegradeReasons: reasons, NewsConclusionRefs: newsConclusionRefs,
		GeneratorVersion: ReportConclusionRuleSet,
	}, nil
}

func reportPITMode(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", ReportPITModeStrict:
		return ReportPITModeStrict, true
	case ReportPITModeDegraded:
		return ReportPITModeDegraded, true
	default:
		return "", false
	}
}

// newsConclusionText is the fixed rule-generated statement. It contains only
// fields of the Evidence record and never predicts price direction.
func newsConclusionText(record EvidenceRecord, title, excerpt string) string {
	published := "发布时间未提供"
	if record.PublishedAt != nil {
		published = record.PublishedAt.UTC().Format(time.RFC3339)
	}
	available := "公开可见时间未证实"
	if record.AvailableAt != nil {
		available = record.AvailableAt.UTC().Format(time.RFC3339)
	}
	subjects := "标的未提供"
	if len(record.SubjectRefs) > 0 {
		subjects = strings.Join(uniqueNonBlankSorted(record.SubjectRefs), ",")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "未提供标题"
	}
	return fmt.Sprintf(
		"来源公告《%s》的授权内容摘录记载：%s。来源：%s（%s）；发布时间：%s；公开可见时间：%s；涉及标的：%s；证据质量：%s，内容级别：%s。",
		title, excerpt, record.SourceRef, record.SourceOwner, published, available,
		subjects, record.QualityStatus, record.ContentLevel,
	)
}

func uniqueNonBlankSorted(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out
}

// ConclusionPort is the stable Research-owned conclusion surface consumed by
// Researchflow. Both methods are deterministic rule generation; no LLM input is
// accepted and no model text can become a conclusion or a Claim.
type ConclusionPort interface {
	BuildNewsConclusion(context.Context, BuildNewsConclusionCommand) (NewsConclusion, error)
	BuildReportConclusion(context.Context, BuildReportConclusionCommand) (ReportConclusion, error)
}

var _ ConclusionPort = (*Service)(nil)
