package stockqa

import (
	"testing"
	"time"
)

func validPlan() QuestionPlan {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	return QuestionPlan{
		Domains: []DataDomain{DomainDailyBars}, Security: &SecurityRef{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH", Source: "provider"}, DailyBarsLimit: 120,
		AnalysisTime: AnalysisTime{SystemAsOf: now, AsOf: now, Mode: AnalysisTimeCurrent},
	}
}

func TestValidateQuestionPlanAcceptsSupportedBoundedPlan(t *testing.T) {
	if err := ValidateQuestionPlan(validPlan()); err != nil {
		t.Fatalf("ValidateQuestionPlan() error = %v", err)
	}
}

func TestValidateQuestionPlanRejectsUnresolvedOrUnboundedPlan(t *testing.T) {
	cases := []struct {
		name string
		edit func(*QuestionPlan)
	}{
		{"empty domains", func(p *QuestionPlan) { p.Domains = nil }},
		{"missing security", func(p *QuestionPlan) { p.Security = nil }},
		{"incomplete security", func(p *QuestionPlan) { p.Security = &SecurityRef{Symbol: "600519.SH"} }},
		{"unbounded daily bars", func(p *QuestionPlan) { p.DailyBarsLimit = 2001 }},
		{"limit without daily bars", func(p *QuestionPlan) { p.Domains = []DataDomain{DomainQuote} }},
		{"duplicate domain", func(p *QuestionPlan) { p.Domains = []DataDomain{DomainQuote, DomainQuote} }},
		{"general mixed with data", func(p *QuestionPlan) { p.Domains = []DataDomain{DomainGeneral, DomainQuote} }},
		{"news before SQA-003", func(p *QuestionPlan) { p.Domains = []DataDomain{DomainNews} }},
		{"research before SQA-005", func(p *QuestionPlan) { p.Domains = []DataDomain{DomainResearch} }},
		{"unknown domain", func(p *QuestionPlan) { p.Domains = []DataDomain{"http://example.com"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := validPlan()
			tc.edit(&plan)
			if err := ValidateQuestionPlan(plan); err == nil {
				t.Fatal("invalid plan unexpectedly accepted")
			}
		})
	}
}

func TestValidateQuestionPlanRejectsHistoricalCurrentQuote(t *testing.T) {
	plan := validPlan()
	plan.Domains = []DataDomain{DomainQuote}
	plan.DailyBarsLimit = 0
	plan.AnalysisTime.AsOf = plan.AnalysisTime.SystemAsOf.Add(-24 * time.Hour)
	plan.AnalysisTime.Mode = AnalysisTimeDate
	if err := ValidateQuestionPlan(plan); err == nil {
		t.Fatal("historical current Quote plan unexpectedly accepted")
	}
}

func TestValidateQuestionPlanAllowsGeneralKnowledgeWithoutMarketTime(t *testing.T) {
	plan := QuestionPlan{Domains: []DataDomain{DomainGeneral}}
	if err := ValidateQuestionPlan(plan); err != nil {
		t.Fatalf("general-only plan error = %v", err)
	}
}

func TestValidateQuestionPlanRejectsMultipleDomainsAndGeneralContext(t *testing.T) {
	multiple := validPlan()
	multiple.Domains = []DataDomain{DomainQuote, DomainDailyBars}
	if err := ValidateQuestionPlan(multiple); err == nil {
		t.Fatal("multi-domain plan unexpectedly accepted")
	}

	withSecurity := QuestionPlan{
		Domains:  []DataDomain{DomainGeneral},
		Security: &SecurityRef{Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH", Source: "provider"},
	}
	if err := ValidateQuestionPlan(withSecurity); err == nil {
		t.Fatal("general plan with security unexpectedly accepted")
	}

	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	withTime := QuestionPlan{
		Domains:      []DataDomain{DomainGeneral},
		AnalysisTime: AnalysisTime{SystemAsOf: now, AsOf: now, Mode: AnalysisTimeCurrent},
	}
	if err := ValidateQuestionPlan(withTime); err == nil {
		t.Fatal("general plan with market time unexpectedly accepted")
	}
}

func TestValidateQuestionPlanRejectsDomainsWithoutAReadImplementation(t *testing.T) {
	for _, domain := range []DataDomain{"fundamentals", "valuations"} {
		err := ValidateQuestionPlan(QuestionPlan{Domains: []DataDomain{domain}})
		if err == nil {
			t.Fatalf("domain %q was accepted without a read implementation", domain)
		}
	}
}
