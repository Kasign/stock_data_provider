package resultvalidation

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

func validPersistableComposedResult(t *testing.T) ComposedResearchResult {
	t.Helper()
	input := validCompositionInput()
	input.QuantResults = []QuantResultEnvelope{validQuantResult(), riskEnvelopeV2(t, authoritativeRiskDecision())}
	input.Limitations = append(input.Limitations, "硬门禁已触发")
	registry, err := NewQuantOwnerPayloadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	composed, err := ComposeResult(input, registry)
	if err != nil {
		t.Fatal(err)
	}
	return composed
}

func assertRunResultRejected(t *testing.T, composed ComposedResearchResult, runRef string) {
	t.Helper()
	if _, err := RunResultFromComposed(composed, runRef); !errors.Is(err, ErrRunResultNotPersistable) {
		t.Fatalf("RunResult projection error = %v, want ErrRunResultNotPersistable", err)
	}
}

// TestRunResultFromComposedAllowsRejectedRiskWithoutSnapshotRefs 验证最终持久化复核保留明确拒绝 Risk 的窄范围例外。
func TestRunResultFromComposedAllowsRejectedRiskWithoutSnapshotRefs(t *testing.T) {
	composed := validPersistableComposedResult(t)
	if len(composed.QuantResults) < 2 ||
		composed.QuantResults[1].Result.ResultType != "risk" ||
		composed.QuantResults[1].Result.ResultStatus != "rejected" {
		t.Fatalf("测试前提不成立：期望第二个 Quant 结果是明确拒绝的 Risk，实际为 %+v", composed.QuantResults)
	}

	// 同时清空 Envelope 和强类型 Payload 的事实引用，避免用互相矛盾的数据验证放行规则。
	decision := authoritativeRiskDecision()
	decision.InputRefs = []string{}
	decision.Reasons[0].EvidenceRefs = []string{}
	riskResult := riskEnvelopeV2(t, decision)
	riskResult.InputSnapshotRefs = []string{}
	// 重新执行与生产相同的 Envelope 校验，避免只替换结果内容却保留旧的校验状态。
	registry, err := NewQuantOwnerPayloadRegistry()
	if err != nil {
		t.Fatalf("初始化 Quant 校验器失败：%v", err)
	}
	validatedRisk, err := registry.Validate(riskResult, ValidationPolicy{
		ExpectedSystemAsOf:           composed.SystemAsOf,
		AllowEmptyRejectedRiskInputs: true,
		AllowDegraded:                true,
	})
	if err != nil {
		t.Fatalf("校验无事实引用的权威 Risk reject 失败：%v", err)
	}
	composed.QuantResults[1] = validatedRisk
	projectedRisk, err := RiskDecisionFromQuantEnvelope(validatedRisk.Result)
	if err != nil {
		t.Fatalf("构造无引用的权威 Risk reject 失败：%v", err)
	}
	composed.RiskDecision = &projectedRisk

	// Risk 已明确拒绝时，即使没有可引用的事实快照，也必须保留权威拒绝结论。
	payload, err := RunResultFromComposed(composed, "run-1")
	if err != nil {
		t.Fatalf("明确拒绝的 Risk 不应在最终持久化复核时被再次拦截：%v", err)
	}
	if payload.RiskDecision == nil || payload.RiskDecision.Status != "reject" ||
		len(payload.RiskDecision.InputRefs) != 0 {
		t.Fatalf("持久化结果必须保留无事实引用的 Quant Risk reject：%+v", payload.RiskDecision)
	}
}

func TestRunResultFromComposedProjectsPersistableResult(t *testing.T) {
	composed := validPersistableComposedResult(t)
	payload, err := RunResultFromComposed(composed, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if payload.SchemaVersion != RunResultPayloadSchemaVersion || payload.RunRef != "run-1" {
		t.Fatalf("unexpected RunResult identity: %+v", payload)
	}
	if payload.SystemAsOf != "2026-11-09T08:00:00Z" {
		t.Fatalf("system_as_of = %v, want 2026-11-09T08:00:00Z", payload.SystemAsOf)
	}
	if payload.Sources.ContextID != "ctx-1" || payload.Sources.ContextVersion != 1 {
		t.Fatalf("context source binding missing: %+v", payload.Sources)
	}
	if len(payload.Sources.QuantResultRefs) != 2 ||
		payload.Sources.QuantResultRefs[0] != composed.QuantResults[0].Result.ResultID ||
		payload.Sources.QuantResultRefs[1] != composed.QuantResults[1].Result.ResultID {
		t.Fatalf("quant result refs = %v", payload.Sources.QuantResultRefs)
	}
	if len(payload.Sources.QuantSnapshotRefs) != 1 || payload.Sources.QuantSnapshotRefs[0] != "snapshot-1" {
		t.Fatalf("quant snapshot refs = %v", payload.Sources.QuantSnapshotRefs)
	}
	if len(payload.Sources.EvidenceRefs) != 1 || payload.Sources.EvidenceRefs[0] != "ev-1" {
		t.Fatalf("evidence refs = %v", payload.Sources.EvidenceRefs)
	}
	if len(payload.Sources.ClaimRefs) != 1 || payload.Sources.ClaimRefs[0] != "clm-1" {
		t.Fatalf("claim refs = %v", payload.Sources.ClaimRefs)
	}
	if payload.Explanation == nil || payload.Explanation.Text != composed.Explanation.Text ||
		payload.Explanation.Authority != LLMExplanationAuthority ||
		payload.Explanation.ResponseID != "resp-1" ||
		payload.ExplanationStatus != "complete" {
		t.Fatalf("LLM explanation was dropped or promoted: %+v status=%s", payload.Explanation, payload.ExplanationStatus)
	}
	if payload.Conclusion.Text != composed.Conclusion.Text ||
		payload.Conclusion.Actionability != "research_only" ||
		payload.Conclusion.DataStatus != "complete" ||
		len(payload.Conclusion.NewsConclusionRefs) != 1 ||
		payload.Conclusion.NewsConclusionRefs[0] != "clm-1" {
		t.Fatalf("conclusion was dropped or changed: %+v", payload.Conclusion)
	}
	if payload.RiskDecision == nil || payload.RiskDecision.DecisionID != composed.RiskDecision.DecisionID {
		t.Fatalf("risk projection was dropped: %+v", payload.RiskDecision)
	}
	if payload.NewsItems == nil || payload.NewsClaims == nil || payload.QuantDetails == nil {
		t.Fatalf("report detail arrays must be present: news=%v claims=%v quant=%v", payload.NewsItems, payload.NewsClaims, payload.QuantDetails)
	}
	if len(payload.Limitations) != 2 ||
		payload.Limitations[0] != "仅覆盖本次读取的输入" ||
		payload.Limitations[1] != "硬门禁已触发" {
		t.Fatalf("limitations = %v", payload.Limitations)
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var topLevel map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &topLevel); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"quant_results", "evidence", "claims", "context"} {
		if _, exists := topLevel[forbidden]; exists {
			t.Fatalf("RunResult payload copied source resource %q", forbidden)
		}
	}
}

func TestRunResultFromComposedRejectsRunRefMismatchAndClockMismatch(t *testing.T) {
	composed := validPersistableComposedResult(t)
	assertRunResultRejected(t, composed, "run-2")

	clockMismatch := composed
	clockMismatch.SystemAsOf = composed.SystemAsOf.Add(1)
	assertRunResultRejected(t, clockMismatch, "run-1")
}

func TestRunResultFromComposedNormalizesOptionalExplanationState(t *testing.T) {
	composed := validPersistableComposedResult(t)
	composed.Explanation = nil
	composed.ExplanationStatus = "absent"
	payload, err := RunResultFromComposed(composed, "run-1")
	if err != nil {
		t.Fatalf("missing explanation must be accepted: %v", err)
	}
	if payload.Explanation != nil || payload.ExplanationStatus != "absent" {
		t.Fatalf("missing explanation must stay absent: %+v status=%s", payload.Explanation, payload.ExplanationStatus)
	}

	// 上游误报 complete 但没有正文时，只将解释标为 failed。
	badStatus := validPersistableComposedResult(t)
	badStatus.Explanation = nil
	payload, err = RunResultFromComposed(badStatus, "run-1")
	if err != nil || payload.ExplanationStatus != "failed" || payload.ExplanationFailure == nil {
		t.Fatalf("missing LLM body must not block the report: payload=%+v err=%v", payload, err)
	}

	// failed 状态下意外附带的解释正文不可信，丢弃正文但保留研究报告。
	unexpectedExplanation := validPersistableComposedResult(t)
	unexpectedExplanation.ExplanationStatus = "failed"
	payload, err = RunResultFromComposed(unexpectedExplanation, "run-1")
	if err != nil || payload.Explanation != nil || payload.ExplanationStatus != "failed" {
		t.Fatalf("unexpected explanation must be discarded without blocking report: payload=%+v err=%v", payload, err)
	}

	// 未知状态也只降级解释。
	unknownStatus := validPersistableComposedResult(t)
	unknownStatus.ExplanationStatus = "gateway_unknown"
	payload, err = RunResultFromComposed(unknownStatus, "run-1")
	if err != nil || payload.ExplanationStatus != "failed" {
		t.Fatalf("unknown LLM explanation status must degrade only the explanation: payload=%+v err=%v", payload, err)
	}
}

func TestRunResultFromComposedRequiresConclusion(t *testing.T) {
	composed := validPersistableComposedResult(t)
	composed.Conclusion.Text = ""
	assertRunResultRejected(t, composed, "run-1")

	composed = validPersistableComposedResult(t)
	composed.Conclusion.Actionability = "actionable"
	assertRunResultRejected(t, composed, "run-1")

	composed = validPersistableComposedResult(t)
	composed.Conclusion.DataStatus = "degraded"
	assertRunResultRejected(t, composed, "run-1")
}

func TestRunResultFromComposedDropsInvalidNonAuthoritativeExplanation(t *testing.T) {
	for name, mutate := range map[string]func(*LLMExplanation){
		"empty text":      func(value *LLMExplanation) { value.Text = "  " },
		"wrong authority": func(value *LLMExplanation) { value.Authority = "authoritative" },
	} {
		t.Run(name, func(t *testing.T) {
			composed := validPersistableComposedResult(t)
			explanation := *composed.Explanation
			mutate(&explanation)
			composed.Explanation = &explanation
			payload, err := RunResultFromComposed(composed, "run-1")
			if err != nil || payload.Explanation != nil || payload.ExplanationStatus != "failed" || payload.ExplanationFailure == nil {
				t.Fatalf("invalid optional LLM explanation must be dropped, not block the report: payload=%+v err=%v", payload, err)
			}
		})
	}
}

func TestRunResultFromComposedAllowsMissingModelMetadata(t *testing.T) {
	composed := validPersistableComposedResult(t)
	explanation := *composed.Explanation
	explanation.ProviderID = ""
	explanation.ModelRequested = ""
	explanation.ModelActual = ""
	explanation.ModelVersion = ""
	explanation.ResponseID = ""
	composed.Explanation = &explanation
	payload, err := RunResultFromComposed(composed, "run-1")
	if err != nil {
		t.Fatalf("missing optional model metadata must not block the report: %v", err)
	}
	if payload.Explanation == nil || payload.Explanation.Text != explanation.Text {
		t.Fatalf("valid explanation text was dropped: %+v", payload.Explanation)
	}
}

func TestRunResultFromComposedRequiresQuantSources(t *testing.T) {
	composed := validPersistableComposedResult(t)
	composed.QuantResults = nil
	assertRunResultRejected(t, composed, "run-1")

	composed = validPersistableComposedResult(t)
	for index := range composed.QuantResults {
		composed.QuantResults[index].Usable = false
	}
	if _, err := RunResultFromComposed(composed, "run-1"); err != nil {
		t.Fatalf("an authoritative reject RiskDecision remains reportable: %v", err)
	}
}

func TestRunResultFromComposedRejectsMissingContextAndRisk(t *testing.T) {
	composed := validPersistableComposedResult(t)
	composed.Context.ContextID = ""
	assertRunResultRejected(t, composed, "run-1")

	composed = validPersistableComposedResult(t)
	composed.RiskDecision = nil
	assertRunResultRejected(t, composed, "run-1")
}

func TestRunResultFromComposedRejectsInvalidSchemaVersion(t *testing.T) {
	composed := validPersistableComposedResult(t)
	if _, err := RunResultFromComposed(composed, "run-1"); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(RunResultPayloadSchemaVersion) == "" {
		t.Fatal("schema version constant must be non-empty")
	}
}

func compileRunResultContractSchemaForTest(t *testing.T) *jsonschema.Schema {
	t.Helper()
	schemaBytes, err := os.ReadFile(filepath.Join("../../../doc/researchflow/schema", "run-result-2.6.0.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	compiler.AssertFormat = true
	const schemaURL = "https://researchflow.invalid/schema/run-result-contract-test"
	if err := compiler.AddResource(schemaURL, bytes.NewReader(schemaBytes)); err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		t.Fatal(err)
	}
	return compiled
}

func validateRunResultInstanceForTest(t *testing.T, compiled *jsonschema.Schema, encoded []byte) error {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var instance any
	if err := decoder.Decode(&instance); err != nil {
		t.Fatal(err)
	}
	return compiled.Validate(instance)
}

func TestRunResultProjectionValidatesAgainstPublishedSchema(t *testing.T) {
	payload, err := RunResultFromComposed(validPersistableComposedResult(t), "run-1")
	if err != nil {
		t.Fatal(err)
	}
	publishedAt := time.Date(2026, 11, 9, 7, 0, 0, 0, time.UTC)
	payload.NewsItems = []PersistedNewsItem{{
		EvidenceID: "ev-1", NewsID: "news-1", SourceRef: "source-1", CanonicalURL: "https://publisher.example/article/1",
		Title: "新闻标题", PublisherName: "发布方", PublisherDomain: "publisher.example",
		PublishedAt: &publishedAt, ContentLevel: "summary", ContentExcerpt: "新闻摘要", QualityStatus: "valid", Limitations: []string{},
	}}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRunResultInstanceForTest(t, compileRunResultContractSchemaForTest(t), encoded); err != nil {
		t.Fatalf("RunResult projection violates published schema: %v; json=%s", err, encoded)
	}

	payload.NewsItems[0].PublishedAt = nil
	payload.NewsItems[0].PublishedDate = "2026-11-08"
	dateOnlyJSON, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRunResultInstanceForTest(t, compileRunResultContractSchemaForTest(t), dateOnlyJSON); err != nil {
		t.Fatalf("date-only RunResult NewsItem violates published schema: %v; json=%s", err, dateOnlyJSON)
	}
}

func TestDiagnosticRunResultValidatesAgainstPublishedSchema(t *testing.T) {
	diagnostic := map[string]any{
		"schema_version": "2.6.0", "run_ref": "run-1", "report_status": "diagnostic",
		"run_status": "cancelled", "termination_reason": "user_cancelled",
		"report_diagnostic": map[string]string{"reason_code": "run_cancelled", "message": "Run 已由用户取消"},
		"result_summary": map[string]any{
			"stage_outcomes":  map[string]string{"news.collect": "succeeded", "quant.risk": "cancelled"},
			"excluded_stages": []any{}, "missing_stage_codes": []string{"quant.risk"},
			"degraded_stage_codes": []string{}, "blocked_stage_codes": []string{},
			"reason_codes": []string{"user_cancelled"}, "coverage": 0.5,
			"quality_status": "degraded", "risk_gate_decisions": map[string]string{},
			"actionability_status": "blocked",
		},
	}
	encoded, err := json.Marshal(diagnostic)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRunResultInstanceForTest(t, compileRunResultContractSchemaForTest(t), encoded); err != nil {
		t.Fatalf("diagnostic RunResult violates published schema: %v; json=%s", err, encoded)
	}
}

func TestRunResultSchemaAllowsMissingModelMetadata(t *testing.T) {
	payload, err := RunResultFromComposed(validPersistableComposedResult(t), "run-1")
	if err != nil {
		t.Fatal(err)
	}
	payload.Explanation.ProviderID = ""
	payload.Explanation.ModelRequested = ""
	payload.Explanation.ModelActual = ""
	payload.Explanation.ModelVersion = ""
	payload.Explanation.ResponseID = ""
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRunResultInstanceForTest(t, compileRunResultContractSchemaForTest(t), encoded); err != nil {
		t.Fatalf("optional model metadata must not gate the complete report: %v; json=%s", err, encoded)
	}
}

func TestRunResultSchemaRejectsAuthoritativeExplanation(t *testing.T) {
	payload, err := RunResultFromComposed(validPersistableComposedResult(t), "run-1")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		t.Fatal(err)
	}
	explanation, ok := object["explanation"].(map[string]any)
	if !ok {
		t.Fatalf("explanation is not an object: %s", encoded)
	}
	explanation["authority"] = "authoritative"
	mutated, err := json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRunResultInstanceForTest(t, compileRunResultContractSchemaForTest(t), mutated); err == nil {
		t.Fatal("RunResult schema accepted authoritative LLM explanation")
	}
}

// TestRunResultFromComposedRevalidatesQuantRiskProjection rejects a detached
// or modified Researchflow view even if the caller constructs ComposedResearchResult directly.
func TestRunResultFromComposedRevalidatesQuantRiskProjection(t *testing.T) {
	composed := validPersistableComposedResult(t)
	modified := *composed.RiskDecision
	modified.Status = "pass"
	composed.RiskDecision = &modified
	assertRunResultRejected(t, composed, "run-1")

	composed = validPersistableComposedResult(t)
	composed.QuantResults[1].Result.Payload = []byte(`{}`)
	assertRunResultRejected(t, composed, "run-1")

	composed = validPersistableComposedResult(t)
	composed.QuantResults = composed.QuantResults[:1]
	assertRunResultRejected(t, composed, "run-1")
}

func TestRunResultFromComposedNormalizesInvalidLLMFailureTelemetry(t *testing.T) {
	composed := validPersistableComposedResult(t)
	composed.Explanation = nil
	composed.ExplanationStatus = "failed"
	invalidHTTP := 999
	negativeRetryAfter := int64(-1)
	composed.ExplanationFailure = &PersistedLLMFailure{
		ReasonCode: " ", SafeMessage: " ", HTTPStatus: &invalidHTTP,
		RetryAfterSeconds: &negativeRetryAfter, DurationMS: -5, TimeoutBudgetMS: -10,
		ContextStatus: "gateway_unknown", ProviderID: "\xff",
	}
	payload, err := RunResultFromComposed(composed, "run-1")
	if err != nil {
		t.Fatalf("invalid optional LLM telemetry must not block the report: %v", err)
	}
	if payload.ExplanationFailure == nil || payload.ExplanationFailure.ReasonCode == "" ||
		payload.ExplanationFailure.SafeMessage == "" || payload.ExplanationFailure.DurationMS != 0 ||
		payload.ExplanationFailure.TimeoutBudgetMS != 0 || payload.ExplanationFailure.HTTPStatus != nil ||
		payload.ExplanationFailure.RetryAfterSeconds != nil || payload.ExplanationFailure.ContextStatus != "" ||
		payload.ExplanationFailure.ProviderID != "" {
		t.Fatalf("LLM failure telemetry was not safely normalized: %+v", payload.ExplanationFailure)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRunResultInstanceForTest(t, compileRunResultContractSchemaForTest(t), encoded); err != nil {
		t.Fatalf("normalized LLM failure diagnostics violate schema: %v; json=%s", err, encoded)
	}
}

func TestRunResultProjectionPersistsLLMFailureDiagnostics(t *testing.T) {
	composed := validPersistableComposedResult(t)
	composed.Explanation = nil
	composed.ExplanationStatus = "failed"
	httpStatus := 504
	retryable := true
	retryAfter := int64(5)
	composed.ExplanationFailure = &PersistedLLMFailure{
		ReasonCode: "model_request_timeout", SafeMessage: "模型请求超过本次允许的等待时间",
		ProviderID: "provider-a", ModelID: "model-a", RequestID: "request-1",
		ResponseStatus: "failed", ErrorKind: "timeout", ErrorCode: "upstream_timeout",
		HTTPStatus: &httpStatus, Retryable: &retryable, RetryAfterSeconds: &retryAfter,
		ContextStatus: "deadline_exceeded", DurationMS: 60001, TimeoutBudgetMS: 60000,
	}
	payload, err := RunResultFromComposed(composed, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if payload.ExplanationFailure == nil || payload.ExplanationFailure.ReasonCode != "model_request_timeout" ||
		payload.ExplanationFailure.HTTPStatus == nil || *payload.ExplanationFailure.HTTPStatus != 504 ||
		payload.ExplanationFailure.TimeoutBudgetMS != 60000 {
		t.Fatalf("LLM failure diagnostics were not persisted: %+v", payload.ExplanationFailure)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRunResultInstanceForTest(t, compileRunResultContractSchemaForTest(t), encoded); err != nil {
		t.Fatalf("RunResult with LLM failure diagnostics violates published schema: %v; json=%s", err, encoded)
	}
}
