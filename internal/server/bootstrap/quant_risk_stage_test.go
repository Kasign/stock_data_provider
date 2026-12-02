package bootstrap

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	"example.com/stock-analysis-flow/internal/quant/risk"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	researchflowexecution "example.com/stock-analysis-flow/internal/researchflow/execution"
	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

const quantRiskTestResultID = "quant_result:sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"

var (
	quantRiskTestSnapshotRef          = "data_snapshot:sha256:" + strings.Repeat("c", 64)
	quantRiskTestAuthRef              = "data_authorization:opaque-token"
	quantRiskTestLimitPoolSnapshotRef = "data_snapshot:sha256:" + strings.Repeat("e", 64)
	quantRiskTestLimitPoolAuthRef     = "data_authorization:limit-pool-opaque"
	quantRiskTestOrderBookSnapshotRef = "data_snapshot:sha256:" + strings.Repeat("d", 64)
	quantRiskTestOrderBookAuthRef     = "data_authorization:order-book-opaque-token"
	quantRiskTestRefs                 = []string{
		quantRiskTestSnapshotRef, quantRiskTestAuthRef,
		quantRiskTestOrderBookSnapshotRef, quantRiskTestOrderBookAuthRef,
		quantRiskTestLimitPoolSnapshotRef, quantRiskTestLimitPoolAuthRef,
	}
)

type quantRiskContractAdapterStub struct {
	output  quantstage.RiskOutput
	quality quantstage.RiskQualitySummary
}

func (stub *quantRiskContractAdapterStub) Execute(_ context.Context, _ quantstage.RiskRequest) (quantstage.RiskOutput, quantstage.RiskQualitySummary, error) {
	return stub.output, stub.quality, nil
}

func validQuantRiskStageAdapterStub() *quantRiskContractAdapterStub {
	return &quantRiskContractAdapterStub{
		output: quantstage.RiskOutput{
			SchemaVersion: quantstage.RiskSchemaVersion, ResultID: quantRiskTestResultID,
			ResultStatus: "rejected", MissingFacts: []string{"price_limit"}, BlockingFacts: []string{},
			Decision: risk.Decision{
				DecisionID: "risk_decision_1", Status: risk.DecisionReject,
				RuleSetVersion: risk.TradabilityRuleSetVersion,
				EvaluatedAt:    "2026-11-25T15:00:00Z", SystemAsOf: "2026-11-25T15:00:00Z",
				Reasons: []risk.Reason{{
					Code: risk.TradabilityGateCode, Severity: risk.SeverityBlock, Status: risk.ReasonTriggered,
					SafeMessage:  "可交易性事实不完整，缺失：涨跌停状态；无法确认可交易性",
					EvidenceRefs: append([]string{}, quantRiskTestRefs...),
				}},
				InputRefs: append([]string{}, quantRiskTestRefs...),
			},
		},
		quality: quantstage.RiskQualitySummary{
			SchemaVersion: quantstage.RiskQualitySchemaVersion, RuleSetVersion: risk.TradabilityRuleSetVersion,
			QualityStatus: "valid", DecisionStatus: "reject", ResultStatus: "rejected",
			MissingFacts: []string{"price_limit"}, BlockingFacts: []string{},
		},
	}
}

func validQuantRiskStageParameters() json.RawMessage {
	return json.RawMessage(`{"symbol":"600519.SH","trade_date":"2026-11-25"}`)
}

func TestBuildQuantRiskWorkflowTemplateFreezesParametersRegistryAndPropagation(t *testing.T) {
	stage := &quantRiskStageComposition{
		registry:         mustQuantRiskOutputRegistry(t),
		parameterSchemas: mustResearchflowParameterValidator(t),
		applicability:    quantRiskApplicabilityEvaluator{},
	}
	policies, err := resourcepolicy.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	value, err := buildQuantRiskWorkflowTemplate(stage, policies)
	if err != nil {
		t.Fatal(err)
	}
	if value.Ref != quantRiskWorkflowTemplateRef || value.Version != quantRiskWorkflowTemplateVersion ||
		value.ParameterSchemaRef != quantRiskParameterSchemaRef ||
		value.OutputRegistryVersion != quantbootstrap.RiskStageOutputRegistryVersion ||
		value.ResourcePolicyRef != resourcepolicy.QuantDailyBarsProvidersRef {
		t.Fatalf("unexpected Risk workflow template: %+v", value)
	}
	// 本轮不声明 hard_risk：组合根 gates 为 nil，且恒 reject 会把所有 Run 打成失败。
	if value.RequiresHardRiskGate {
		t.Fatal("Quant Risk template must not require a hard risk gate in this slice")
	}
	if len(value.Stages) != 1 {
		t.Fatalf("Risk template stages = %d, want 1", len(value.Stages))
	}
	definition := value.Stages[0]
	if definition.Code != quantstage.RiskStageCode || !definition.Required ||
		definition.GateType != "" ||
		definition.Applicability.RuleRef != quantRiskApplicabilityRuleRef ||
		definition.Applicability.RuleVersion != quantRiskApplicabilityVersion ||
		definition.Retry.Ref != quantRiskRetryPolicyRef || definition.Retry.MaxAttempts != 1 {
		t.Fatalf("unexpected Risk Stage definition: %+v", definition)
	}
	if definition.Propagation.OnDegraded != researchflowdomain.PropagateAccept ||
		definition.Propagation.OnFailed != researchflowdomain.PropagateFail ||
		definition.Propagation.OnTimedOut != researchflowdomain.PropagateFail ||
		definition.Propagation.OnBlocked != researchflowdomain.PropagateFail ||
		definition.Propagation.OnSkipped != researchflowdomain.PropagateFail {
		t.Fatalf("unexpected Risk propagation policy: %+v", definition.Propagation)
	}
}

func TestQuantRiskParameterSchemaIsStrictImmutableAndDocumented(t *testing.T) {
	validator := mustResearchflowParameterValidator(t)
	snapshot, err := validator.Validate(context.Background(), quantRiskParameterSchemaRef, validQuantRiskStageParameters())
	if err != nil {
		t.Fatalf("valid Quant Risk parameters rejected: %v", err)
	}
	if snapshot.Ref != quantRiskParameterSchemaRef ||
		snapshot.Version != quantRiskParameterSchemaVersion || len(snapshot.Fingerprint) != 64 {
		t.Fatalf("unexpected Quant Risk parameter Schema snapshot: %+v", snapshot)
	}
	for _, raw := range []string{
		`{"symbol":"600519","trade_date":"2026-11-25"}`,
		`{"symbol":"600519.SH"}`,
		`{"trade_date":"2026-11-25"}`,
		`{"symbol":"600519.SH","trade_date":"2026/11/25"}`,
		`{"symbol":"600519.SH","trade_date":"2026-11-25","window":20}`,
		`{"symbol":"600519.SH","trade_date":"2026-11-25","threshold":0.05}`,
	} {
		if _, err := validator.Validate(context.Background(), quantRiskParameterSchemaRef, json.RawMessage(raw)); err == nil {
			t.Errorf("invalid Quant Risk parameters were accepted: %s", raw)
		}
	}
	documented, err := os.ReadFile("../../../doc/researchflow/schema/quant-risk-parameters-1.0.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(documented) != quantRiskParameterSchemaDocument+"\n" {
		t.Fatal("documented Quant Risk parameter Schema drifted from Server registry")
	}
	golden, err := os.ReadFile("../../../doc/researchflow/golden/quant-risk-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validator.Validate(context.Background(), quantRiskParameterSchemaRef, golden); err != nil {
		t.Fatalf("Quant Risk parameter Golden does not satisfy its Schema: %v", err)
	}
	applicable, reason, err := (researchflowApplicabilityEvaluator{}).Evaluate(
		context.Background(),
		template.ApplicabilityRule{RuleRef: quantRiskApplicabilityRuleRef, RuleVersion: quantRiskApplicabilityVersion},
		validQuantRiskStageParameters(),
	)
	if err != nil || !applicable || reason != "" {
		t.Fatalf("Quant Risk applicability rule rejected validated parameters: applicable=%v reason=%q err=%v", applicable, reason, err)
	}
	if _, _, err := (quantRiskApplicabilityEvaluator{}).Evaluate(
		context.Background(),
		template.ApplicabilityRule{RuleRef: quantRiskApplicabilityRuleRef, RuleVersion: "9.9.9"},
		validQuantRiskStageParameters(),
	); err == nil {
		t.Fatal("Quant Risk applicability evaluator accepted an unknown rule version")
	}
}

func TestResearchflowStageDispatcherRoutesQuantRiskStage(t *testing.T) {
	riskExecutor := &recordingQuantStageExecutor{}
	dispatcher, err := researchflowexecution.NewStageExecutorDispatcher(
		researchflowapplication.StageExecutorRegistration{StageCode: quantstage.RiskStageCode, Executor: riskExecutor},
	)
	if err != nil {
		t.Fatalf("build dispatcher with Quant Risk Stage: %v", err)
	}
	if _, err := dispatcher.ExecuteStage(context.Background(), researchflowapplication.StageExecutionRequest{
		Stage: researchflowdomain.Stage{Code: quantstage.RiskStageCode},
	}); err != nil {
		t.Fatalf("dispatcher did not route %s: %v", quantstage.RiskStageCode, err)
	}
	if riskExecutor.calls != 1 || riskExecutor.stageCode != quantstage.RiskStageCode {
		t.Fatalf("dispatcher routed %s elsewhere: %+v", quantstage.RiskStageCode, riskExecutor)
	}
	if _, err := researchflowexecution.NewStageExecutorDispatcher(); err == nil {
		t.Fatal("dispatcher accepted an empty registration set")
	}
}

func TestQuantRiskOutputRegistryVersionDoesNotCollide(t *testing.T) {
	riskRegistry := mustQuantRiskOutputRegistry(t)
	for name, version := range map[string]string{
		"news search":  "1.0.0",
		"quant sma20":  "1.1.0",
		"news feed":    "1.2.0",
		"quant factor": "1.3.0",
		"quant trend":  "1.4.0",
	} {
		if riskRegistry.Version() == version {
			t.Fatalf("Quant Risk Output Registry version collides with %s (%s)", name, version)
		}
	}
	if riskRegistry.Version() != quantbootstrap.RiskStageOutputRegistryVersion {
		t.Fatalf("Quant Risk Output Registry version = %q", riskRegistry.Version())
	}
}

func mustQuantRiskOutputRegistry(t *testing.T) *stageoutput.Registry {
	t.Helper()
	registry, err := researchflowapplication.BuildStageOutputRegistry(quantbootstrap.RiskStageOutputDescriptor())
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func mustResearchflowParameterValidator(t *testing.T) *parameterschema.Validator {
	t.Helper()
	validator, err := newResearchflowParameterSchemaValidator()
	if err != nil {
		t.Fatal(err)
	}
	return validator
}

// 关联规格表的存在性必须显式断言：契约测试按规格表遍历，
// 漏登记只会让遍历变短，不会失败——这正是"结果落库但读不回来"的成因。
func TestQuantRiskStageIsRegisteredForResultAssociation(t *testing.T) {
	spec, ok := quantStageAssociationSpecFor(quantstage.RiskStageCode)
	if !ok {
		t.Fatalf("%s is missing from the Quant result association spec table", quantstage.RiskStageCode)
	}
	if spec.OutputType != quantstage.RiskOutputType || spec.SchemaVersion != quantstage.RiskSchemaVersion ||
		spec.PayloadSchemaRef != quantbootstrap.RiskPayloadSchemaRef ||
		spec.QualitySummarySchemaRef != quantbootstrap.RiskQualitySchemaRef ||
		spec.PayloadValidator == nil || spec.QualitySummaryValidator == nil || spec.ResultID == nil {
		t.Fatalf("Risk association spec is incomplete: %+v", spec)
	}
	raw, err := json.Marshal(quantstage.RiskOutput{ResultID: quantRiskTestResultID})
	if err != nil {
		t.Fatal(err)
	}
	resultID, err := spec.ResultID(raw)
	if err != nil {
		t.Fatalf("Risk association spec cannot extract result_id: %v", err)
	}
	if resultID != quantRiskTestResultID {
		t.Fatalf("Risk association result_id = %q, want %q", resultID, quantRiskTestResultID)
	}
}
