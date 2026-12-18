package application

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	researchevidence "example.com/stock-analysis-flow/internal/research/evidence"
)

func newsConclusionService(t *testing.T, now time.Time, evidence *evidenceRepoFake) (*Service, *claimRepoFake, *authorizerFake) {
	t.Helper()
	claimRepo := &claimRepoFake{}
	authorizer := &authorizerFake{}
	service, err := NewServiceWithClaims(&contextRepoFake{}, evidence, claimRepo, authorizer, func() time.Time { return now }, &fixedIDs{})
	if err != nil {
		t.Fatal(err)
	}
	return service, claimRepo, authorizer
}

func TestBuildNewsConclusionAcceptsNeutralEvidenceAsSupportingBasis(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	evidence := &evidenceRepoFake{values: map[string]researchevidence.Evidence{
		"ev_news_1": evidenceFixtureWithStance(t, "ev_news_1", now, researchevidence.StanceNeutral),
	}}
	service, claimRepo, authorizer := newsConclusionService(t, now, evidence)

	command := BuildNewsConclusionCommand{
		RunRef: "run-1", EvidenceRef: "ev_news_1", SystemAsOf: now, CallerRef: "researchflow:worker",
		ContentTitle: "经营情况公告", ContentExcerpt: "公司营业收入同比增长。", ContentLevel: "summary",
		IdempotencyKey: "reportprojector:news-conclusion:run-1:ev_news_1",
	}
	got, err := service.BuildNewsConclusion(context.Background(), command)
	if err != nil {
		t.Fatalf("BuildNewsConclusion() error = %v", err)
	}
	if !claimRepo.appended {
		t.Fatal("news conclusion must persist a Claim")
	}
	if got.Claim.ClaimID != deterministicResearchID(ClaimIDPrefix, command.IdempotencyKey) || got.Claim.ClaimVersion != 1 {
		t.Fatalf("unexpected idempotent Claim identity: %+v", got.Claim)
	}
	replayed, err := service.BuildNewsConclusion(context.Background(), command)
	if err != nil {
		t.Fatalf("BuildNewsConclusion() replay error = %v", err)
	}
	if replayed.Claim.ClaimID != got.Claim.ClaimID || claimRepo.storedVersions != 1 {
		t.Fatalf("news conclusion replay created a duplicate Claim: first=%+v replay=%+v appends=%d", got.Claim, replayed.Claim, claimRepo.appendCalls)
	}
	if !slices.Equal(got.Claim.SupportingEvidenceRefs, []string{"ev_news_1"}) {
		t.Fatalf("Claim must reference the exact Evidence, got %+v", got.Claim.SupportingEvidenceRefs)
	}
	if !slices.Contains(got.Claim.ScopeRefs, "run-1") {
		t.Fatalf("Claim scope must bind the Run, got %+v", got.Claim.ScopeRefs)
	}
	if !slices.Contains(got.Claim.Limitations, newsConclusionDerivedFrom) {
		t.Fatalf("Claim must record the derived limitation, got %+v", got.Claim.Limitations)
	}
	if !strings.Contains(got.Text, "data:ev_news_1") || !strings.Contains(got.Text, "公司营业收入同比增长") || !strings.HasPrefix(got.Text, "来源公告《经营情况公告》") {
		t.Fatalf("unexpected deterministic text: %q", got.Text)
	}
	if len(got.DegradeReasons) != 0 {
		t.Fatalf("available Evidence must not degrade, got %+v", got.DegradeReasons)
	}
	if authorizer.calls != 2 {
		t.Fatalf("Evidence authorization must run on every replay, got %d", authorizer.calls)
	}
}

func evidenceWithoutAvailableAt(t *testing.T, id string, now time.Time) researchevidence.Evidence {
	t.Helper()
	value := evidenceFixture(t, id, now)
	value.AvailableAt = nil
	fingerprint, err := value.ComputeContentFingerprint()
	if err != nil {
		t.Fatalf("ComputeContentFingerprint() error = %v", err)
	}
	value.ContentFingerprint = fingerprint
	return value
}

func TestBuildNewsConclusionStrictRejectsUnknownAvailableAt(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	value := evidenceWithoutAvailableAt(t, "ev_news_2", now)
	if err := value.ValidateForDegradedPIT(now); err != nil {
		t.Fatalf("fixture must be degraded-PIT valid: %v", err)
	}
	evidence := &evidenceRepoFake{values: map[string]researchevidence.Evidence{"ev_news_2": value}}
	service, claimRepo, _ := newsConclusionService(t, now, evidence)

	_, err := service.BuildNewsConclusion(context.Background(), BuildNewsConclusionCommand{
		RunRef: "run-1", EvidenceRef: "ev_news_2", SystemAsOf: now, CallerRef: "researchflow:worker",
		PITMode: ReportPITModeStrict,
	})
	if err == nil {
		t.Fatal("strict news conclusion must reject unknown available_at")
	}
	if claimRepo.appended {
		t.Fatal("rejected news conclusion must not persist a Claim")
	}
}

func TestBuildNewsConclusionDegradedRecordsUnverifiedAvailability(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	value := evidenceWithoutAvailableAt(t, "ev_news_3", now)
	evidence := &evidenceRepoFake{values: map[string]researchevidence.Evidence{"ev_news_3": value}}
	service, claimRepo, _ := newsConclusionService(t, now, evidence)

	got, err := service.BuildNewsConclusion(context.Background(), BuildNewsConclusionCommand{
		RunRef: "run-1", EvidenceRef: "ev_news_3", SystemAsOf: now, CallerRef: "researchflow:worker",
		ContentTitle: "经营情况公告", ContentExcerpt: "公司营业收入同比增长。", ContentLevel: "summary",
		PITMode: ReportPITModeDegraded,
	})
	if err != nil {
		t.Fatalf("degraded news conclusion error = %v", err)
	}
	if !claimRepo.appended {
		t.Fatal("degraded news conclusion must persist a Claim")
	}
	if !slices.Contains(got.Claim.Limitations, availableAtUnverifiedCode) {
		t.Fatalf("Claim must record unverified availability, got %+v", got.Claim.Limitations)
	}
	if !slices.Contains(got.DegradeReasons, availableAtUnverifiedCode) {
		t.Fatalf("degradation must be reported, got %+v", got.DegradeReasons)
	}
	if !strings.Contains(got.Text, "公开可见时间：公开可见时间未证实") || !strings.Contains(got.Text, "公司营业收入同比增长") {
		t.Fatalf("text must state unverified availability, got %q", got.Text)
	}
}

func TestBuildNewsConclusionRejectsMissingEvidenceAndUntrustedCaller(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, claimRepo, authorizer := newsConclusionService(t, now, &evidenceRepoFake{})

	if _, err := service.BuildNewsConclusion(context.Background(), BuildNewsConclusionCommand{
		RunRef: "run-1", EvidenceRef: "ev_missing", SystemAsOf: now, CallerRef: "researchflow:worker",
	}); err == nil {
		t.Fatal("missing Evidence must be rejected")
	}
	if _, err := service.BuildNewsConclusion(context.Background(), BuildNewsConclusionCommand{
		RunRef: "run-1", EvidenceRef: "ev_missing", SystemAsOf: now,
	}); err == nil {
		t.Fatal("missing trusted caller must be rejected")
	}
	if authorizer.calls != 0 {
		t.Fatalf("untrusted caller must not reach authorization, got %d calls", authorizer.calls)
	}
	if claimRepo.appended {
		t.Fatal("rejected commands must not persist a Claim")
	}
}

func TestBuildNewsConclusionDoesNotCreateClaimWithoutAuthorizedExcerpt(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	evidence := &evidenceRepoFake{values: map[string]researchevidence.Evidence{
		"ev_news_no_body": evidenceFixtureWithStance(t, "ev_news_no_body", now, researchevidence.StanceNeutral),
	}}
	service, claimRepo, _ := newsConclusionService(t, now, evidence)
	got, err := service.BuildNewsConclusion(context.Background(), BuildNewsConclusionCommand{
		RunRef: "run-1", EvidenceRef: "ev_news_no_body", SystemAsOf: now, CallerRef: "researchflow:worker",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Claim.ClaimID != "" || claimRepo.appended {
		t.Fatalf("metadata-only Evidence must not persist a Claim: %+v", got)
	}
	if !slices.Contains(got.DegradeReasons, "news_evidence_content_unavailable") {
		t.Fatalf("missing source excerpt must be explicit: %+v", got.DegradeReasons)
	}
}

func TestBuildReportConclusionIncludesSecurityQuantHighlightsAndRiskDetails(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, _, _ := newsConclusionService(t, now, &evidenceRepoFake{})
	got, err := service.BuildReportConclusion(context.Background(), BuildReportConclusionCommand{
		RunRef: "run-1", SystemAsOf: now, NewsConclusionRefs: []string{"claim-1"},
		QuantSteps: []QuantStepSummary{
			{StageCode: "quant.trend", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03", Highlights: []string{"趋势偏弱（20d）", "20日动量 -15.11%"}},
			{StageCode: "quant.risk", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"},
		},
		Risk: RiskSummary{Present: true, Status: "reject", Details: []string{"缺少可交易性事实"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"研究标的：600519.SH", "量化交易日：2026-12-03", "趋势偏弱（20d）", "20日动量 -15.11%", "缺少可交易性事实", "仅供研究参考"} {
		if !strings.Contains(got.Text, want) {
			t.Fatalf("report conclusion missing %q: %s", want, got.Text)
		}
	}
	if got.Actionability != "research_only" {
		t.Fatalf("Risk reject must remain non-actionable: %+v", got)
	}
}
func TestBuildReportConclusionActionableOnlyWhenCompleteAndPass(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, _, _ := newsConclusionService(t, now, &evidenceRepoFake{})

	got, err := service.BuildReportConclusion(context.Background(), BuildReportConclusionCommand{
		RunRef: "run-1", SystemAsOf: now,
		NewsConclusionRefs: []string{"clm-1", "clm-2"},
		QuantSteps: []QuantStepSummary{
			{StageCode: "quant.sma20", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"},
			{StageCode: "quant.factor", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"},
			{StageCode: "quant.trend", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"},
			{StageCode: "quant.risk", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"},
		},
		Risk: RiskSummary{Present: true, Status: "pass"},
	})
	if err != nil {
		t.Fatalf("BuildReportConclusion() error = %v", err)
	}
	if got.DataStatus != "complete" || got.Actionability != "actionable" {
		t.Fatalf("unexpected complete conclusion: %+v", got)
	}
	if len(got.DegradeReasons) != 0 {
		t.Fatalf("complete report must not carry degrade reasons: %+v", got.DegradeReasons)
	}
	if !strings.Contains(got.Text, "4 个量化步骤") || !strings.Contains(got.Text, "可用于决策") {
		t.Fatalf("unexpected text: %q", got.Text)
	}
}

func TestBuildReportConclusionDegradesForUnusableStep(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, _, _ := newsConclusionService(t, now, &evidenceRepoFake{})

	got, err := service.BuildReportConclusion(context.Background(), BuildReportConclusionCommand{
		RunRef: "run-1", SystemAsOf: now,
		NewsConclusionRefs: []string{"clm-1"},
		QuantSteps: []QuantStepSummary{
			{StageCode: "quant.sma20", Status: "degraded", Usable: false, ReasonCodes: []string{"quant_sma20_insufficient_data"}},
			{StageCode: "quant.risk", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"},
		},
		Risk:           RiskSummary{Present: true, Status: "pass"},
		DegradeReasons: []string{availableAtUnverifiedCode},
	})
	if err != nil {
		t.Fatalf("BuildReportConclusion() error = %v", err)
	}
	if got.DataStatus != "degraded" || got.Actionability != "research_only" {
		t.Fatalf("degraded step must not be actionable: %+v", got)
	}
	for _, want := range []string{"quant_step_not_succeeded:quant.sma20", "quant_sma20_insufficient_data", availableAtUnverifiedCode} {
		if !slices.Contains(got.DegradeReasons, want) {
			t.Fatalf("degrade reasons missing %q: %+v", want, got.DegradeReasons)
		}
	}
	if !strings.Contains(got.Text, "仅供研究参考") {
		t.Fatalf("degraded text must warn against trading use: %q", got.Text)
	}
}

func TestBuildReportConclusionCountsUsableDegradedQuantStepInCoverage(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, _, _ := newsConclusionService(t, now, &evidenceRepoFake{})

	got, err := service.BuildReportConclusion(context.Background(), BuildReportConclusionCommand{
		RunRef: "run-1", SystemAsOf: now, NewsConclusionRefs: []string{"clm-1"},
		QuantSteps: []QuantStepSummary{
			{StageCode: "quant.sma20", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"},
			{StageCode: "quant.factor", Status: "degraded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03", ReasonCodes: []string{"source_quality_degraded"}},
			{StageCode: "quant.trend", Status: "failed", Usable: true, ReasonCodes: []string{"stage_output_unavailable"}},
		},
		Risk: RiskSummary{Present: true, Status: "pass"},
	})
	if err != nil {
		t.Fatalf("BuildReportConclusion() error = %v", err)
	}
	if got.DataStatus != "degraded" || got.Actionability != "research_only" {
		t.Fatalf("partial Quant results must remain degraded and non-actionable: %+v", got)
	}
	if !strings.Contains(got.Text, "覆盖 3 个量化步骤，其中 2 个可用") {
		t.Fatalf("coverage must count usable degraded results without treating them as successful: %q", got.Text)
	}
	if !slices.Contains(got.DegradeReasons, "quant_step_not_succeeded:quant.factor") ||
		!slices.Contains(got.DegradeReasons, "quant_step_not_succeeded:quant.trend") {
		t.Fatalf("degraded and failed stages must both remain visible as degradation reasons: %+v", got.DegradeReasons)
	}
}

func TestBuildReportConclusionNormalizesNewsRefsAndRejectsInvalidQuantSteps(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, _, _ := newsConclusionService(t, now, &evidenceRepoFake{})
	base := BuildReportConclusionCommand{
		RunRef: "run-1", SystemAsOf: now,
		NewsConclusionRefs: []string{"clm-1", "clm-1", " "},
		QuantSteps:         []QuantStepSummary{{StageCode: "quant.risk", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"}},
		Risk:               RiskSummary{Present: true, Status: "pass"},
	}
	got, err := service.BuildReportConclusion(context.Background(), base)
	if err != nil {
		t.Fatalf("BuildReportConclusion() error = %v", err)
	}
	if len(got.NewsConclusionRefs) != 1 || got.NewsConclusionRefs[0] != "clm-1" ||
		!strings.Contains(got.Text, "生成 1 条有授权内容摘录依据的新闻事实记录") {
		t.Fatalf("news conclusion count must match unique persisted refs: %+v text=%q", got, got.Text)
	}

	missingNews := base
	missingNews.NewsConclusionRefs = []string{"", " "}
	got, err = service.BuildReportConclusion(context.Background(), missingNews)
	if err != nil {
		t.Fatalf("empty news refs should produce a degraded report, not a false complete report: %v", err)
	}
	if got.DataStatus != "degraded" || got.Actionability != "research_only" ||
		len(got.NewsConclusionRefs) != 0 || !slices.Contains(got.DegradeReasons, newsConclusionsMissingCode) {
		t.Fatalf("empty news refs must be treated as missing: %+v", got)
	}

	duplicateStage := base
	duplicateStage.QuantSteps = append(append([]QuantStepSummary{}, base.QuantSteps...), base.QuantSteps[0])
	if _, err := service.BuildReportConclusion(context.Background(), duplicateStage); err == nil {
		t.Fatal("duplicate Quant Stage codes must be rejected to prevent inflated coverage")
	}

	invalidStageStatus := base
	invalidStageStatus.QuantSteps = []QuantStepSummary{{StageCode: "quant.risk", Status: "running", Usable: true}}
	if _, err := service.BuildReportConclusion(context.Background(), invalidStageStatus); err == nil {
		t.Fatal("non-terminal Quant Stage status must be rejected")
	}
}

func TestBuildReportConclusionSeparatesRiskRejectFromExecutionFailure(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, _, _ := newsConclusionService(t, now, &evidenceRepoFake{})

	got, err := service.BuildReportConclusion(context.Background(), BuildReportConclusionCommand{
		RunRef: "run-1", SystemAsOf: now, NewsConclusionRefs: []string{"clm-1"},
		QuantSteps: []QuantStepSummary{{
			StageCode: "risk", Status: "degraded", Usable: true,
			ReasonCodes: []string{},
			SecurityID:  "600519.SH", TradeDate: "2026-12-03",
		}},
		Risk: RiskSummary{
			Present: true, Status: "reject",
			ReasonCodes: []string{"tradability_unverified"},
			Details:     []string{"缺少停牌状态和可成交量"},
		},
	})
	if err != nil {
		t.Fatalf("BuildReportConclusion() error = %v", err)
	}
	if got.DataStatus != "degraded" || got.Actionability != "research_only" {
		t.Fatalf("degraded Risk reject must remain non-actionable: %+v", got)
	}
	if !slices.Contains(got.DegradeReasons, "risk_decision_rejected") ||
		!slices.Contains(got.DegradeReasons, "tradability_unverified") {
		t.Fatalf("Risk reject and its blocking reason must remain explicit: %+v", got.DegradeReasons)
	}
	if slices.Contains(got.DegradeReasons, "quant_step_not_succeeded:risk") {
		t.Fatalf("a valid Risk rejection must not be described as a failed Stage: %+v", got.DegradeReasons)
	}
}

func TestBuildReportConclusionRejectIsNotActionable(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, _, _ := newsConclusionService(t, now, &evidenceRepoFake{})

	got, err := service.BuildReportConclusion(context.Background(), BuildReportConclusionCommand{
		RunRef: "run-1", SystemAsOf: now, NewsConclusionRefs: []string{"clm-1"},
		QuantSteps: []QuantStepSummary{{StageCode: "quant.risk", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"}},
		Risk:       RiskSummary{Present: true, Status: "reject"},
	})
	if err != nil {
		t.Fatalf("BuildReportConclusion() error = %v", err)
	}
	if got.DataStatus != "complete" {
		t.Fatalf("risk reject is a valid conclusion, not degraded data: %+v", got)
	}
	if got.Actionability != "research_only" {
		t.Fatalf("risk reject must not be actionable: %+v", got)
	}
}

func TestBuildReportConclusionFailsClosedWithoutRiskOrQuant(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	service, _, _ := newsConclusionService(t, now, &evidenceRepoFake{})

	base := BuildReportConclusionCommand{
		RunRef: "run-1", SystemAsOf: now, NewsConclusionRefs: []string{"clm-1"},
		QuantSteps: []QuantStepSummary{{StageCode: "quant.risk", Status: "succeeded", Usable: true, SecurityID: "600519.SH", TradeDate: "2026-12-03"}},
		Risk:       RiskSummary{Present: true, Status: "pass"},
	}
	missingRisk := base
	missingRisk.Risk = RiskSummary{}
	if _, err := service.BuildReportConclusion(context.Background(), missingRisk); err == nil {
		t.Fatal("report conclusion without risk must fail closed")
	}
	missingQuant := base
	missingQuant.QuantSteps = nil
	if _, err := service.BuildReportConclusion(context.Background(), missingQuant); err == nil {
		t.Fatal("report conclusion without Quant results must fail closed")
	}
	invalidStatus := base
	invalidStatus.Risk = RiskSummary{Present: true, Status: "maybe"}
	if _, err := service.BuildReportConclusion(context.Background(), invalidStatus); err == nil {
		t.Fatal("unknown risk status must fail closed")
	}
}
