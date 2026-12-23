package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"github.com/santhosh-tekuri/jsonschema/v5"
)

// Quant → Researchflow 消费方契约测试。
//
// 与 Quant 模块内的 DTO 测试不同，这里站在 Researchflow 与 Server 组合根的角度，
// 断言四件事必须同时成立，任何一侧漂移都失败：
//  1. 生产 Output Registry 的 Entry 与 Quant 结果关联规格表指向同一份 Schema/Validator；
//  2. Researchflow 的 Registry.Validate 接受 Quant Stage 真实产出的 Envelope；
//  3. 文档化 JSON Schema 与运行时 Validator 对同一 payload 的判定一致；
//  4. 模板声明的 degraded 传播语义与 Stage Executor 的状态映射一致。
//
// 测试通过 Quant Bootstrap 的内部 Executor/Descriptor 与 Researchflow 生产 Registry 交叉验证；不向 Server 暴露单个 Stage 工厂。

type quantContractAssociationSpec struct {
	StageCode               string
	OutputType              string
	SchemaVersion           string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
}

func quantContractAssociationSpecs() []quantContractAssociationSpec {
	descriptors := []stageport.OutputRegistryDescriptor{
		sma20StageOutputDescriptor(),
		factorStageOutputDescriptor(),
		trendStageOutputDescriptor(),
		riskStageOutputDescriptor(),
	}
	var specs []quantContractAssociationSpec
	for _, descriptor := range descriptors {
		for _, entry := range descriptor.Entries {
			specs = append(specs, quantContractAssociationSpec{
				StageCode: entry.StageCode, OutputType: entry.OutputType,
				SchemaVersion: entry.SchemaVersion, PayloadSchemaRef: entry.PayloadSchemaRef,
				QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
			})
		}
	}
	return specs
}

const quantContractSMA20Payload = `{"schema_version":"1.0.0","result_id":"quant_result:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","snapshot_ref":"data_snapshot:sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","metric_code":"sma","value":"43.1200","unit":"CNY/share","period":"20d","metric_status":"available","sample_count":20,"trade_date":"2026-10-30","system_as_of":"2026-11-20T08:00:00Z","quality_status":"valid","result_status":"completed"}`
const quantContractSMA20Quality = `{"schema_version":"1.0.0","quality_status":"valid","calendar_quality_status":"valid","expected_trading_days":20,"observed_bars":20,"minimum_required_bars":20,"coverage_sufficient":true}`

func quantContractFactorRegistry(t *testing.T) *stageoutput.Registry {
	t.Helper()
	registry, err := researchflowapplication.BuildStageOutputRegistry(factorStageOutputDescriptor())
	if err != nil {
		t.Fatalf("create Quant Factor Output Registry: %v", err)
	}
	return registry
}

func quantContractTrendRegistry(t *testing.T) *stageoutput.Registry {
	t.Helper()
	registry, err := researchflowapplication.BuildStageOutputRegistry(trendStageOutputDescriptor())
	if err != nil {
		t.Fatalf("create Quant Trend Output Registry: %v", err)
	}
	return registry
}

func quantContractRiskRegistry(t *testing.T) *stageoutput.Registry {
	t.Helper()
	registry, err := researchflowapplication.BuildStageOutputRegistry(riskStageOutputDescriptor())
	if err != nil {
		t.Fatalf("create Quant Risk Output Registry: %v", err)
	}
	return registry
}

func quantContractSMA20Registry(t *testing.T) *stageoutput.Registry {
	t.Helper()
	registry, err := researchflowapplication.BuildStageOutputRegistry(sma20StageOutputDescriptor())
	if err != nil {
		t.Fatalf("create Quant SMA20 Output Registry: %v", err)
	}
	return registry
}

// quantContractFixtures 返回关联规格表与 Output Registry 都应接受的真实契约样本。
func quantContractFixtures(t *testing.T) map[string]struct {
	payload  []byte
	quality  []byte
	registry *stageoutput.Registry
} {
	t.Helper()
	return map[string]struct {
		payload  []byte
		quality  []byte
		registry *stageoutput.Registry
	}{
		quantstage.SMA20StageCode: {
			payload: []byte(quantContractSMA20Payload), quality: []byte(quantContractSMA20Quality),
			registry: quantContractSMA20Registry(t),
		},
		quantstage.FactorStageCode: {
			payload: quantFactorAssociationPayload(t), quality: mustQuantFactorAssociationQuality(t),
			registry: quantContractFactorRegistry(t),
		},
		quantstage.TrendStageCode: {
			payload: quantTrendAssociationPayload(t), quality: mustQuantTrendAssociationQuality(t),
			registry: quantContractTrendRegistry(t),
		},
		quantstage.RiskStageCode: {
			payload: quantRiskAssociationPayload(t), quality: mustQuantRiskAssociationQuality(t),
			registry: quantContractRiskRegistry(t),
		},
	}
}

func quantContractFactorExecutor(t *testing.T, adapter factorStageAdapter) researchflowapplication.StageExecutor {
	t.Helper()
	executor, err := newQuantFactorStageExecutor(adapter)
	if err != nil {
		t.Fatal(err)
	}
	return researchflowapplication.AdaptStagePortExecutor(executor)
}

func quantContractTrendExecutor(t *testing.T, adapter trendStageAdapter) researchflowapplication.StageExecutor {
	t.Helper()
	executor, err := newQuantTrendStageExecutor(adapter)
	if err != nil {
		t.Fatal(err)
	}
	return researchflowapplication.AdaptStagePortExecutor(executor)
}

func quantContractRiskExecutor(t *testing.T, adapter riskStageAdapter) researchflowapplication.StageExecutor {
	t.Helper()
	executor, err := newQuantRiskStageExecutor(adapter)
	if err != nil {
		t.Fatal(err)
	}
	return researchflowapplication.AdaptStagePortExecutor(executor)
}

func TestQuantResearchflowContractOutputRegistryMatchesAssociationSpec(t *testing.T) {
	fixtures := quantContractFixtures(t)
	for _, spec := range quantContractAssociationSpecs() {
		fixture, ok := fixtures[spec.StageCode]
		if !ok {
			t.Fatalf("Quant Stage %q has no contract fixture", spec.StageCode)
		}
		entry, present := fixture.registry.Entry(spec.StageCode, spec.OutputType, spec.SchemaVersion)
		if !present {
			t.Fatalf("Researchflow Output Registry has no entry for %s/%s/%s registered by the association spec",
				spec.StageCode, spec.OutputType, spec.SchemaVersion)
		}
		if entry.PayloadSchemaRef != spec.PayloadSchemaRef ||
			entry.QualitySummarySchemaRef != spec.QualitySummarySchemaRef ||
			entry.PayloadValidator == nil || entry.QualitySummaryValidator == nil {
			t.Fatalf("Output Registry entry and association spec for %q disagree: entry=%+v spec=%+v", spec.StageCode, entry, spec)
		}
		if err := entry.PayloadValidator.ValidateJSON(fixture.payload); err != nil {
			t.Fatalf("Output Registry payload validator for %q rejected the contract fixture: %v", spec.StageCode, err)
		}
		if err := entry.QualitySummaryValidator.ValidateJSON(fixture.quality); err != nil {
			t.Fatalf("Output Registry quality validator for %q rejected the contract fixture: %v", spec.StageCode, err)
		}
	}
}

func quantFactorAssociationPayload(t *testing.T) []byte {
	t.Helper()
	fixture := validQuantFactorStageAdapterStub()
	payload, err := json.Marshal(quantstage.FactorBatchOutput{SchemaVersion: quantstage.FactorBatchSchemaVersion, Results: fixture.outputs})
	if err != nil {
		t.Fatalf("marshal Factor contract fixture: %v", err)
	}
	return payload
}

func mustQuantFactorAssociationQuality(t *testing.T) []byte {
	t.Helper()
	stub := validQuantFactorStageAdapterStub()
	quality, err := json.Marshal(quantstage.FactorBatchQualitySummary{SchemaVersion: quantstage.FactorBatchQualitySchemaVersion, Results: stub.qualities})
	if err != nil {
		t.Fatalf("marshal Factor quality fixture: %v", err)
	}
	return quality
}

func quantTrendAssociationPayload(t *testing.T) []byte {
	t.Helper()
	stub := validQuantTrendStageAdapterStub(t)
	encoded, err := json.Marshal(stub.output)
	if err != nil {
		t.Fatalf("marshal Trend contract fixture: %v", err)
	}
	return encoded
}

func mustQuantTrendAssociationQuality(t *testing.T) []byte {
	t.Helper()
	stub := validQuantTrendStageAdapterStub(t)
	encoded, err := json.Marshal(stub.quality)
	if err != nil {
		t.Fatalf("marshal Trend quality fixture: %v", err)
	}
	return encoded
}

func quantRiskAssociationPayload(t *testing.T) []byte {
	t.Helper()
	stub := validQuantRiskStageAdapterStub()
	encoded, err := json.Marshal(stub.output)
	if err != nil {
		t.Fatalf("marshal Risk contract fixture: %v", err)
	}
	return encoded
}

func mustQuantRiskAssociationQuality(t *testing.T) []byte {
	t.Helper()
	stub := validQuantRiskStageAdapterStub()
	encoded, err := json.Marshal(stub.quality)
	if err != nil {
		t.Fatalf("marshal Risk quality fixture: %v", err)
	}
	return encoded
}

func quantContractRiskIdentity() stageoutput.ExecutionIdentity {
	return stageoutput.ExecutionIdentity{
		RunRef: "run:researchflow:contract-001", StageRef: "stage:quant.risk", AttemptRef: "attempt:001",
		StageCode: quantstage.RiskStageCode, TemplateVersion: "1.0.0",
		RegistryVersion: RiskStageOutputRegistryVersion,
	}
}

func TestQuantResearchflowContractRegistryAcceptsRealRiskStageEnvelope(t *testing.T) {
	adapter := validQuantRiskStageAdapterStub()
	result, err := quantContractRiskExecutor(t, adapter).ExecuteStage(
		context.Background(), researchflowapplication.StageExecutionRequest{
			Stage:      researchflowdomain.Stage{Code: quantstage.RiskStageCode},
			Parameters: validQuantRiskStageParameters(),
			SystemAsOf: time.Date(2026, 11, 25, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil || result.ProviderResult == nil {
		t.Fatalf("Quant Risk Stage Executor did not produce a ProviderResult: %+v (err=%v)", result, err)
	}
	identity := quantContractRiskIdentity()
	envelope, err := stageoutput.BuildEnvelope(identity, *result.ProviderResult, time.Date(2026, 11, 25, 15, 1, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("build Stage Output envelope from the Quant Risk ProviderResult: %v", err)
	}
	registry := quantContractRiskRegistry(t)
	if err := registry.Validate(envelope, stageoutput.ValidationContext{Identity: identity}); err != nil {
		t.Fatalf("Researchflow Output Registry rejected the Quant Risk Stage output: %v", err)
	}

	payloadSchema := compileQuantContractSchema(t, RiskPayloadSchemaRef)
	qualitySchema := compileQuantContractSchema(t, RiskQualitySchemaRef)
	for name, testCase := range map[string]struct {
		schema  *jsonschema.Schema
		payload []byte
	}{
		"payload":         {payloadSchema, envelope.Payload},
		"quality_summary": {qualitySchema, envelope.QualitySummary},
	} {
		decoder := json.NewDecoder(bytes.NewReader(testCase.payload))
		decoder.UseNumber()
		var instance any
		if err := decoder.Decode(&instance); err != nil {
			t.Fatalf("decode %s instance: %v", name, err)
		}
		if err := testCase.schema.Validate(instance); err != nil {
			t.Fatalf("documented %s Schema rejected the runtime-valid Risk output: %v", name, err)
		}
	}

	// 把"拒绝"改写成"完成"必须被契约两侧同时拒绝：
	// 否则文档与运行时对"结论"存在双重标准。
	var decoded map[string]any
	if err := json.Unmarshal(envelope.Payload, &decoded); err != nil {
		t.Fatal(err)
	}
	decoded["result_status"] = "completed"
	drifted, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	driftedEnvelope := envelope
	driftedEnvelope.Payload = drifted
	if err := registry.Validate(driftedEnvelope, stageoutput.ValidationContext{Identity: identity}); err == nil {
		t.Fatal("Researchflow Output Registry accepted a rejected Risk decision published as completed")
	}
	decoder := json.NewDecoder(bytes.NewReader(drifted))
	decoder.UseNumber()
	var driftedInstance any
	if err := decoder.Decode(&driftedInstance); err != nil {
		t.Fatal(err)
	}
	if err := payloadSchema.Validate(driftedInstance); err == nil {
		t.Fatal("documented Risk payload Schema accepted a rejected decision marked as completed")
	}
}

func quantContractTrendIdentity() stageoutput.ExecutionIdentity {
	return stageoutput.ExecutionIdentity{
		RunRef: "run:researchflow:contract-001", StageRef: "stage:quant.trend", AttemptRef: "attempt:001",
		StageCode: quantstage.TrendStageCode, TemplateVersion: "1.0.0",
		RegistryVersion: TrendStageOutputRegistryVersion,
	}
}

func TestQuantResearchflowContractRegistryAcceptsRealTrendStageEnvelope(t *testing.T) {
	adapter := validQuantTrendStageAdapterStub(t)
	result, err := quantContractTrendExecutor(t, adapter).ExecuteStage(
		context.Background(), researchflowapplication.StageExecutionRequest{
			Stage:          researchflowdomain.Stage{Code: quantstage.TrendStageCode},
			Parameters:     validQuantTrendStageParameters(),
			SystemAsOf:     time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
			ResourcePolicy: validQuantFactorResearchflowPolicy(),
		},
	)
	if err != nil || result.ProviderResult == nil {
		t.Fatalf("Quant Trend Stage Executor did not produce a ProviderResult: %+v (err=%v)", result, err)
	}
	identity := quantContractTrendIdentity()
	envelope, err := stageoutput.BuildEnvelope(identity, *result.ProviderResult, time.Date(2026, 11, 20, 8, 1, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("build Stage Output envelope from the Quant Trend ProviderResult: %v", err)
	}
	registry := quantContractTrendRegistry(t)
	if err := registry.Validate(envelope, stageoutput.ValidationContext{Identity: identity}); err != nil {
		t.Fatalf("Researchflow Output Registry rejected the Quant Trend Stage output: %v", err)
	}

	payloadSchema := compileQuantContractSchema(t, TrendPayloadSchemaRef)
	qualitySchema := compileQuantContractSchema(t, TrendQualitySchemaRef)
	for name, testCase := range map[string]struct {
		schema  *jsonschema.Schema
		payload []byte
	}{
		"payload":         {payloadSchema, envelope.Payload},
		"quality_summary": {qualitySchema, envelope.QualitySummary},
	} {
		decoder := json.NewDecoder(bytes.NewReader(testCase.payload))
		decoder.UseNumber()
		var instance any
		if err := decoder.Decode(&instance); err != nil {
			t.Fatalf("decode %s instance: %v", name, err)
		}
		if err := testCase.schema.Validate(instance); err != nil {
			t.Fatalf("documented %s Schema rejected the runtime-valid Trend output: %v", name, err)
		}
	}

	// 证据值类型漂移必须被两侧同时拒绝，否则文档与运行时存在双重标准。
	var decoded map[string]any
	if err := json.Unmarshal(envelope.Payload, &decoded); err != nil {
		t.Fatal(err)
	}
	evidence := decoded["evidence_metrics"].([]any)
	evidence[0].(map[string]any)["value"] = 0.0325
	drifted, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	driftedEnvelope := envelope
	driftedEnvelope.Payload = drifted
	if err := registry.Validate(driftedEnvelope, stageoutput.ValidationContext{Identity: identity}); err == nil {
		t.Fatal("Researchflow Output Registry accepted a numeric Trend evidence value that the contract requires as decimal string")
	}
	decoder := json.NewDecoder(bytes.NewReader(drifted))
	decoder.UseNumber()
	var driftedInstance any
	if err := decoder.Decode(&driftedInstance); err != nil {
		t.Fatal(err)
	}
	if err := payloadSchema.Validate(driftedInstance); err == nil {
		t.Fatal("documented Trend payload Schema accepted a numeric evidence value")
	}
}

func quantContractFactorIdentity() stageoutput.ExecutionIdentity {
	return stageoutput.ExecutionIdentity{
		RunRef: "run:researchflow:contract-001", StageRef: "stage:quant.factor", AttemptRef: "attempt:001",
		StageCode: quantstage.FactorStageCode, TemplateVersion: "1.0.0",
		RegistryVersion: FactorStageOutputRegistryVersion,
	}
}

func TestQuantResearchflowContractRegistryAcceptsRealFactorStageEnvelope(t *testing.T) {
	adapter := validQuantFactorStageAdapterStub()
	result, err := quantContractFactorExecutor(t, adapter).ExecuteStage(
		context.Background(), researchflowapplication.StageExecutionRequest{
			Stage:          researchflowdomain.Stage{Code: quantstage.FactorStageCode},
			Parameters:     validQuantFactorStageParameters(),
			SystemAsOf:     time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
			ResourcePolicy: validQuantFactorResearchflowPolicy(),
		},
	)
	if err != nil || result.ProviderResult == nil {
		t.Fatalf("Quant Factor Stage Executor did not produce a ProviderResult: %+v (err=%v)", result, err)
	}
	identity := quantContractFactorIdentity()
	completedAt := time.Date(2026, 11, 20, 8, 1, 0, 0, time.UTC)
	envelope, err := stageoutput.BuildEnvelope(identity, *result.ProviderResult, completedAt)
	if err != nil {
		t.Fatalf("build Stage Output envelope from the Quant ProviderResult: %v", err)
	}
	registry := quantContractFactorRegistry(t)
	if err := registry.Validate(envelope, stageoutput.ValidationContext{Identity: identity}); err != nil {
		t.Fatalf("Researchflow Output Registry rejected the Quant Factor Stage output: %v", err)
	}

	// 文档化 Schema 必须与运行时 Validator 判定一致：同一 payload 被两者同时接受。
	payloadSchema := compileQuantContractSchema(t, FactorPayloadSchemaRef)
	qualitySchema := compileQuantContractSchema(t, FactorQualitySchemaRef)
	for name, testCase := range map[string]struct {
		schema  *jsonschema.Schema
		payload []byte
	}{
		"payload":         {payloadSchema, envelope.Payload},
		"quality_summary": {qualitySchema, envelope.QualitySummary},
	} {
		decoder := json.NewDecoder(bytes.NewReader(testCase.payload))
		decoder.UseNumber()
		var instance any
		if err := decoder.Decode(&instance); err != nil {
			t.Fatalf("decode %s instance: %v", name, err)
		}
		if err := testCase.schema.Validate(instance); err != nil {
			t.Fatalf("documented %s Schema rejected the runtime-valid output: %v", name, err)
		}
	}

	// 值类型漂移必须被契约两侧同时拒绝，否则文档与运行时存在双重标准。
	var decoded map[string]any
	if err := json.Unmarshal(envelope.Payload, &decoded); err != nil {
		t.Fatal(err)
	}
	decoded["value"] = 0.904761904762
	drifted, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	driftedEnvelope := envelope
	driftedEnvelope.Payload = drifted
	if err := registry.Validate(driftedEnvelope, stageoutput.ValidationContext{Identity: identity}); err == nil {
		t.Fatal("Researchflow Output Registry accepted a numeric Factor value that the contract requires as decimal string")
	}
	decoder := json.NewDecoder(bytes.NewReader(drifted))
	decoder.UseNumber()
	var driftedInstance any
	if err := decoder.Decode(&driftedInstance); err != nil {
		t.Fatal(err)
	}
	if err := payloadSchema.Validate(driftedInstance); err == nil {
		t.Fatal("documented Factor payload Schema accepted a numeric value")
	}
}

func TestQuantResearchflowContractDegradedFactorStaysAcceptedAndPropagates(t *testing.T) {
	registry := quantContractFactorRegistry(t)

	adapter := validQuantFactorStageAdapterStub()
	adapter.outputs[0].MetricStatus = "insufficient_data"
	adapter.outputs[0].ResultStatus = "insufficient_data"
	adapter.outputs[0].Value = json.RawMessage("null")
	adapter.outputs[0].SampleCount = 6
	adapter.qualities[0].ObservedBars = 6
	adapter.qualities[0].ExpectedTradingDays = 6
	adapter.qualities[0].MinimumRequiredBars = 4
	result, err := quantContractFactorExecutor(t, adapter).ExecuteStage(
		context.Background(), researchflowapplication.StageExecutionRequest{
			Stage:          researchflowdomain.Stage{Code: quantstage.FactorStageCode},
			Parameters:     validQuantFactorStageParameters(),
			SystemAsOf:     time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC),
			ResourcePolicy: validQuantFactorResearchflowPolicy(),
		},
	)
	if err != nil || result.ProviderResult == nil {
		t.Fatalf("degraded Factor Stage did not produce a ProviderResult: %+v (err=%v)", result, err)
	}
	if result.AttemptStatus != researchflowdomain.AttemptDegraded ||
		result.StageStatus != researchflowdomain.StageDegraded ||
		len(result.ReasonCodes) != 1 || result.ReasonCodes[0] != "quant_factor_insufficient_data" {
		t.Fatalf("degraded Factor Stage lost its status or reason code: %+v", result)
	}
	identity := quantContractFactorIdentity()
	envelope, err := stageoutput.BuildEnvelope(identity, *result.ProviderResult, time.Date(2026, 11, 20, 8, 1, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("build degraded Stage Output envelope: %v", err)
	}
	if err := registry.Validate(envelope, stageoutput.ValidationContext{Identity: identity}); err != nil {
		t.Fatalf("Researchflow Output Registry rejected a degraded-but-valid Factor output: %v", err)
	}
}

// compileQuantContractSchema 直接编译文档中登记的 Schema 文件。
// Schema 引用是仓库相对路径，测试从 internal/server/bootstrap 出发回到仓库根。
func compileQuantContractSchema(t *testing.T, ref string) *jsonschema.Schema {
	t.Helper()
	document, err := os.ReadFile(filepath.Join("..", "..", "..", ref))
	if err != nil {
		t.Fatalf("read documented schema %s: %v", ref, err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft2020
	compiler.AssertFormat = true
	schemaURL := "https://quant.invalid/" + filepath.Base(ref)
	if err := compiler.AddResource(schemaURL, bytes.NewReader(document)); err != nil {
		t.Fatalf("add documented schema %s: %v", ref, err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		t.Fatalf("compile documented schema %s: %v", ref, err)
	}
	return compiled
}
