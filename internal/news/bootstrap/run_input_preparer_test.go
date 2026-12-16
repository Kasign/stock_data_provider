package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
)

func TestResearchNewsWindowDerivesFromSelectedTradeDate(t *testing.T) {
	from, to, err := researchNewsWindow("2026-12-14")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := from.Format(time.RFC3339), "2026-12-10T16:00:00Z"; got != want {
		t.Fatalf("window start = %s, want %s", got, want)
	}
	if got, want := to.Format(time.RFC3339Nano), "2026-12-14T15:59:59Z"; got != want {
		t.Fatalf("window end = %s, want %s", got, want)
	}
	if _, _, err := researchNewsWindow("2026-02-30"); err == nil {
		t.Fatal("invalid TradeDate was accepted")
	}
}

func TestResolveReportResearchTargetChecksAllQuantSymbols(t *testing.T) {
	stages := map[string]json.RawMessage{
		"quant.sma20":  json.RawMessage(`{"symbol":"000001.SZ"}`),
		"quant.factor": json.RawMessage(`{"symbol":"000001.SZ"}`),
		"quant.trend":  json.RawMessage(`{"symbol":"000001.SZ"}`),
		"quant.risk":   json.RawMessage(`{"symbol":"000001.SZ","trade_date":"2026-12-14"}`),
	}
	target, diagnostics := resolveReportResearchTarget(stages)
	if target.Symbol != "000001.SZ" || target.TradeDate != "2026-12-14" || len(diagnostics) != 0 {
		t.Fatalf("target=%+v diagnostics=%v", target, diagnostics)
	}
	stages["quant.factor"] = json.RawMessage(`{"symbol":"600000.SH"}`)
	_, diagnostics = resolveReportResearchTarget(stages)
	if !containsDiagnostic(diagnostics, "news_quant_target_symbol_mismatch") {
		t.Fatalf("symbol mismatch was not diagnosed: %v", diagnostics)
	}
}

func TestPrepareCreateRunParametersFreezesSearchDiagnosticsBeforeRun(t *testing.T) {
	capabilities := &ResearchflowCapabilities{}
	input := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"000001.SZ"},
		"quant.factor":{"symbol":"000001.SZ"},
		"quant.trend":{"symbol":"000001.SZ"},
		"quant.risk":{"symbol":"000001.SZ","trade_date":"2026-12-14"}
	}}`)
	prepared, err := capabilities.PrepareCreateRunParameters(
		context.Background(), reportResearchTemplateRef, "1.1.0", input,
	)
	if err != nil {
		t.Fatal(err)
	}
	var envelope reportResearchInputEnvelope
	if err := json.Unmarshal(prepared, &envelope); err != nil {
		t.Fatal(err)
	}
	raw := envelope.Stages[newsstage.PrepareEvidenceStageCode]
	value, err := newsstage.DecodePreparedEvidenceParameters(raw)
	if err != nil {
		t.Fatal(err)
	}
	if value.Status != "empty" || value.SearchStatus != string(newsdomain.SearchSkipped) ||
		value.SearchFailureCode != "" || len(value.NewsIDs) != 0 ||
		!containsDiagnostic(value.Diagnostics, "news_online_search_skipped") {
		t.Fatalf("prepared News inputs = %+v", value)
	}
	unchanged, err := capabilities.PrepareCreateRunParameters(context.Background(), "news.search_candidates", "2.1.0", input)
	if err != nil {
		t.Fatal(err)
	}
	if string(unchanged) != string(input) {
		t.Fatalf("non-report workflow parameters changed: %s", unchanged)
	}
}

func TestFilterCandidatesToTradeDateAndRecordUnknownPublicationTime(t *testing.T) {
	from, to, err := researchNewsWindow("2026-12-14")
	if err != nil {
		t.Fatal(err)
	}
	inside := from.Add(time.Hour)
	outside := from.Add(-time.Hour)
	candidates := []newsdomain.Candidate{
		{Title: "inside", PublishedAt: &inside},
		{Title: "outside", PublishedAt: &outside},
		{Title: "unknown"},
	}
	diagnostics := []string{}
	filtered := filterCandidatesToTradeDate(candidates, from, to, &diagnostics)
	if len(filtered) != 2 || filtered[0].Title != "inside" || filtered[1].Title != "unknown" {
		t.Fatalf("filtered candidates = %+v", filtered)
	}
	if !containsDiagnostic(diagnostics, "news_search_publication_time_unknown") {
		t.Fatalf("unknown publication time was not diagnosed: %v", diagnostics)
	}
}

func TestFilterCandidatesRelatedToTargetDropsUnrelatedSearchResults(t *testing.T) {
	candidates := []newsdomain.Candidate{
		{Title: "华电辽能发布公告", ProviderSummary: "证券代码600396.SH"},
		{Title: "电力行业设备招标", SubjectRefs: []string{"600396.SH"}},
		{Title: "Riot Blockchain stock price", ProviderSummary: "Bitcoin mining company"},
		{Title: "*ST亿晶重整进展", ProviderSummary: "600537.SH"},
		{Title: "其他公司公告", SubjectRefs: []string{"600537.SH"}},
	}
	diagnostics := []string{}
	got := filterCandidatesRelatedToTarget(candidates, "600396.SH", "华电辽能", &diagnostics)
	if len(got) != 2 {
		t.Fatalf("related candidates = %+v, want only direct target references", got)
	}
	for _, candidate := range got {
		found := false
		for _, ref := range candidate.SubjectRefs {
			if ref == "600396.SH" {
				found = true
			}
		}
		if !found {
			t.Fatalf("candidate without target relation survived: %+v", candidate)
		}
	}
	if !containsDiagnostic(diagnostics, "news_search_unrelated_candidates_filtered") {
		t.Fatalf("unrelated candidate filtering was not diagnosed: %v", diagnostics)
	}
	if hasNewsPreparationDegradeDiagnostics(diagnostics) {
		t.Fatalf("normal relevance filtering must not degrade the News stage: %v", diagnostics)
	}
	if hasNewsPreparationDegradeDiagnostics([]string{"news_online_search_skipped", "news_online_search_disabled_for_historical_pit"}) {
		t.Fatal("policy-required historical Search skipping must not degrade News evidence")
	}
	if !hasNewsPreparationDegradeDiagnostics([]string{"news_feed_evidence_limit_exceeded"}) {
		t.Fatal("truncated historical Feed evidence must remain visible as degradation")
	}
	if !hasNewsPreparationDegradeDiagnostics([]string{"news_online_search_degraded"}) {
		t.Fatal("actual News search degradation must remain visible")
	}
}

func TestContainsSearchSecurityReferenceRequiresExplicitTickerMention(t *testing.T) {
	for _, value := range []struct {
		symbol, text string
		want         bool
	}{
		{"000001.SZ", "平安银行（000001.SZ）发布公告", true},
		{"000001.SZ", "代码000001出现", true},
		{"000001.SZ", "1000001不是目标代码", false},
		{"600000.SH", "浦发银行经营情况", false},
	} {
		if got := containsSearchSecurityReference(value.symbol, value.text); got != value.want {
			t.Fatalf("containsSearchSecurityReference(%q, %q) = %t, want %t", value.symbol, value.text, got, value.want)
		}
	}
}

func TestPrepareCreateRunParametersSkipsSearchWhenQuantSymbolsDisagree(t *testing.T) {
	capabilities := &ResearchflowCapabilities{}
	input := json.RawMessage(`{"stages":{
		"quant.sma20":{"symbol":"000001.SZ"},
		"quant.factor":{"symbol":"600000.SH"},
		"quant.trend":{"symbol":"000001.SZ"},
		"quant.risk":{"symbol":"000001.SZ","trade_date":"2026-12-14"}
	}}`)
	prepared, err := capabilities.PrepareCreateRunParameters(context.Background(), reportResearchTemplateRef, "1.1.0", input)
	if err != nil {
		t.Fatal(err)
	}
	var envelope reportResearchInputEnvelope
	if err := json.Unmarshal(prepared, &envelope); err != nil {
		t.Fatal(err)
	}
	value, err := newsstage.DecodePreparedEvidenceParameters(envelope.Stages[newsstage.PrepareEvidenceStageCode])
	if err != nil {
		t.Fatal(err)
	}
	if value.Status != "skipped" || !containsDiagnostic(value.Diagnostics, "news_quant_target_symbol_mismatch") {
		t.Fatalf("mismatched quant target should skip active News search: %+v", value)
	}
}

func TestBuildResearchNewsQueryIncludesSymbolCompanyNameAndTradeDateWindow(t *testing.T) {
	from := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 15, 15, 59, 59, 0, time.UTC)
	query := buildResearchNewsQuery("600519.SH", "贵州茅台", from, to)
	for _, expected := range []string{"600519.SH", "贵州茅台", "A股新闻", "2026-12-10", "2026-12-15"} {
		if !strings.Contains(query, expected) {
			t.Fatalf("news query %q does not include %q", query, expected)
		}
	}
}

func TestContainsSearchCompanyNameReferenceRequiresFullCompanyName(t *testing.T) {
	if !containsSearchCompanyNameReference("贵州茅台", "贵州茅台发布年度报告") {
		t.Fatal("exact company-name mention was not recognized")
	}
	if containsSearchCompanyNameReference("贵州茅台", "茅台行业市场变化") {
		t.Fatal("partial company-name mention was accepted")
	}
}

func TestAssociateSearchCandidateUsesExplicitTickerOrFullCompanyName(t *testing.T) {
	base := newsdomain.Candidate{Title: "贵州茅台发布年度报告", ProviderSummary: "公司公告"}
	byName := associateSearchCandidate(base, "600519.SH", "贵州茅台")
	if len(byName.SubjectRefs) != 1 || byName.SubjectRefs[0] != "600519.SH" {
		t.Fatalf("full company-name match did not associate target: %+v", byName.SubjectRefs)
	}
	partialName := associateSearchCandidate(
		newsdomain.Candidate{Title: "茅台行业市场变化"}, "600519.SH", "贵州茅台",
	)
	if len(partialName.SubjectRefs) != 0 {
		t.Fatalf("partial company-name match was associated: %+v", partialName.SubjectRefs)
	}
	byTicker := associateSearchCandidate(
		newsdomain.Candidate{Title: "证券代码 600519.SH"}, "600519.SH", "贵州茅台",
	)
	if len(byTicker.SubjectRefs) != 1 || byTicker.SubjectRefs[0] != "600519.SH" {
		t.Fatalf("explicit ticker match did not associate target: %+v", byTicker.SubjectRefs)
	}
}

func TestSearchCandidateIngestRunKeyIsStableAcrossRetries(t *testing.T) {
	parameters := json.RawMessage(`{"stages":{"quant.risk":{"symbol":"600000.SH","trade_date":"2026-12-14"}}}`)
	first := searchCandidateIngestRunKey("create-run-idem-1", reportResearchTemplateRef, "1.1.0", parameters)
	retry := searchCandidateIngestRunKey("create-run-idem-1", reportResearchTemplateRef, "1.1.0", parameters)
	otherRequest := searchCandidateIngestRunKey("create-run-idem-2", reportResearchTemplateRef, "1.1.0", parameters)
	if first == "" || first != retry || first == otherRequest {
		t.Fatalf("CreateRun ingest key is not stable/scoped: first=%q retry=%q other=%q", first, retry, otherRequest)
	}
	fallbackFirst := searchCandidateIngestRunKey("", reportResearchTemplateRef, "1.1.0", parameters)
	fallbackRetry := searchCandidateIngestRunKey("", reportResearchTemplateRef, "1.1.0", parameters)
	if fallbackFirst != fallbackRetry {
		t.Fatalf("fallback ingest key depends on preparation time: %q != %q", fallbackFirst, fallbackRetry)
	}
}
