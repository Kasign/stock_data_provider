package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

var (
	errResearchflowResultReadUnavailable = errors.New("Server Researchflow result read is unavailable")
	errResearchflowResultTypeNotExposed  = errors.New("Server Researchflow result type is not exposed")
)

type quantResultsForRunUseCase = quantcontract.GetResultsForRun

// 依赖 Researchflow Bootstrap 发布的 RunReader 契约。生产实现是
// *researchflowbootstrap.GetRunService：它在返回 Stage 集合前已经完成
// Owner 身份解析与资源级读取授权，因此结果读取可以安全地以其返回的
// Stage 集合作为唯一发现来源（D5：禁止用 HTTP 输入直查 Repository）。
// researchflowRunResultReadService 是阶段 2.3 的 Server 读用例：
// 先经 GetRun 完成资源级授权，再按已授权 Stage 集合读取领域结果。
// 两个依赖都是窄端口，便于在单测中验证"授权失败不得触达结果读取"。
type researchflowRunResultReadService struct {
	runs   researchflowbootstrap.RunReader
	reader *researchflowComposition
}

func (s *researchflowRunResultReadService) ReadRunResults(
	ctx context.Context,
	runRef string,
) ([]quantcontract.ResultEnvelope, error) {
	if s == nil || s.runs == nil || s.reader == nil || s.reader.quantResultsForRun == nil || ctx == nil {
		return nil, errResearchflowResultReadUnavailable
	}
	// 资源级授权必须先于任何结果读取；GetRun 失败时直接上抛，不降级。
	aggregate, err := s.runs.GetRun(ctx, runRef)
	if err != nil {
		return nil, err
	}
	if aggregate.Run.RunRef != runRef {
		return nil, researchflowbootstrap.ErrStageOutputIntegrity
	}
	// GetRun 已先完成 Owner Session 与 Run 归属校验。
	// Stage 集合由 Quant GetResultsForRun 自己从持久化读取，Server 不再拼装或传递 Stage 快照。
	return s.reader.quantResultsForRun.Execute(ctx, runRef)
}

// researchflowResultReadItem 是 Server 对外公开的受限结果投影。
// 只暴露 Envelope 的元数据与被允许的强类型 Payload；不含 StageOutputResource.Content、
// domain.Run 内部字段、Attempt 明细与 RiskDecision 原始结构（D6）。
type researchflowResultReadItem struct {
	SchemaVersion        string          `json:"schema_version"`
	ResultID             string          `json:"result_id"`
	ResultType           string          `json:"result_type"`
	Scope                string          `json:"scope"`
	SecurityID           string          `json:"security_id,omitempty"`
	SystemAsOf           string          `json:"system_as_of"`
	TradeDate            string          `json:"trade_date,omitempty"`
	QualityStatus        string          `json:"quality_status"`
	ResultStatus         string          `json:"result_status"`
	AuthorizationRef     string          `json:"authorization_ref"`
	PayloadSchemaVersion string          `json:"payload_schema_version"`
	Payload              json.RawMessage `json:"payload,omitempty"`
}

// projectQuantResultForRead 把已授权 Envelope 投影为受限公开 DTO。
// ResultType 与强类型 Payload 由 Quant 定义；公开读取白名单和字段脱敏由 Server 按 SRV-CTR-001 拥有。
// 不得自动跟随 Quant 新增的 ResultType；新增类型必须单独审查并更新 HTTP 契约。
// risk 结果的 Payload 承载 RiskDecision 原始结构，按 D6 明确不对外暴露；
// 其余已注册 Payload 是经 QNT-CTR-004 校验的强类型结果，可完整投影。
// 未登记的 result_type 一律拒绝，防止新增类型绕过投影审查。
func projectQuantResultForRead(envelope quantcontract.ResultEnvelope) (researchflowResultReadItem, error) {
	switch envelope.ResultType {
	case "indicator", "factor", "trend", "factor_research", "factor_research_series":
	case "risk":
	default:
		return researchflowResultReadItem{}, fmt.Errorf("%w: result_type %q is not allowed for public read",
			errResearchflowResultTypeNotExposed, envelope.ResultType)
	}
	item := researchflowResultReadItem{
		SchemaVersion:        envelope.SchemaVersion,
		ResultID:             envelope.ResultID,
		ResultType:           envelope.ResultType,
		Scope:                envelope.Scope,
		SecurityID:           envelope.SecurityID,
		SystemAsOf:           envelope.SystemAsOf,
		TradeDate:            envelope.TradeDate,
		QualityStatus:        envelope.QualityStatus,
		ResultStatus:         envelope.ResultStatus,
		AuthorizationRef:     envelope.AuthorizationRef,
		PayloadSchemaVersion: envelope.PayloadSchemaVersion,
	}
	if envelope.ResultType != "risk" {
		payload, err := json.Marshal(envelope.Payload)
		if err != nil {
			return researchflowResultReadItem{}, err
		}
		item.Payload = json.RawMessage(payload)
	}
	return item, nil
}

// researchflowStageOutputReadPort 是 Owner Session 下读取单个 Stage 结果的窄端口。
type researchflowStageOutputReadPort interface {
	ReadStageOutput(context.Context, string, string) (researchflowStageOutputReadRecord, error)
}

// researchflowStageOutputReadRouter 只公开组合根显式登记的 Stage Output；每个底层 Reader 仍独立执行 Run 归属授权。
type researchflowStageOutputReadRouter struct {
	readers map[string]researchflowStageOutputReadPort
}

func (router *researchflowStageOutputReadRouter) ReadStageOutput(
	ctx context.Context, runRef, stageCode string,
) (researchflowStageOutputReadRecord, error) {
	if router == nil {
		return researchflowStageOutputReadRecord{}, errResearchflowStageOutputReadUnavailable
	}
	reader := router.readers[stageCode]
	if reader == nil {
		return researchflowStageOutputReadRecord{}, errResearchflowStageOutputNotExposed
	}
	return reader.ReadStageOutput(ctx, runRef, stageCode)
}

type researchflowStageOutputReadRecord struct {
	RunRef        string
	StageCode     string
	OutputType    string
	SchemaVersion string
	Payload       json.RawMessage
}

var (
	errResearchflowStageOutputReadUnavailable = errors.New("Server Researchflow Stage Output read is unavailable")
	errResearchflowStageOutputNotReady        = errors.New("Researchflow Stage Output is not ready")
	errResearchflowStageOutputNotExposed      = errors.New("Researchflow Stage Output type is not exposed")
)

// researchflowRunStageOutputReadService 先通过 Owner GetRun 完成 Run 资源授权，
// 再用 Researchflow 已有的 StageOutputAssociationReader 读取持久化结果。
// 浏览器只传 RunRef/StageCode，不允许传 OutputRef，避免绕过 Run→Stage→Attempt 关联。
type researchflowRunStageOutputReadService struct {
	runs          researchflowGetRunUseCase
	reader        researchflowbootstrap.StageOutputAssociationReader
	expectations  []researchflowbootstrap.StageOutputExpectation
	outputType    string
	verifyPayload func(context.Context, json.RawMessage) error
}

func newResearchflowRunStageOutputReadService(
	runs researchflowGetRunUseCase,
	reader researchflowbootstrap.StageOutputAssociationReader,
	descriptor stageport.OutputEntry,
) (researchflowStageOutputReadPort, error) {
	return newResearchflowRunStageOutputReadServiceWithEntries(runs, reader, []stageport.OutputEntry{descriptor})
}

// newResearchflowRunStageOutputReadServiceWithEntries 按持久化输出的真实 Schema 版本读取，
// 供需要跨版本读取历史输出的 Stage 使用；每个版本仍由 Researchflow 单独完成关联与 Schema 校验。
func newResearchflowRunStageOutputReadServiceWithEntries(
	runs researchflowGetRunUseCase,
	reader researchflowbootstrap.StageOutputAssociationReader,
	entries []stageport.OutputEntry,
) (researchflowStageOutputReadPort, error) {
	if runs == nil || reader == nil || len(entries) == 0 {
		return nil, errResearchflowStageOutputReadUnavailable
	}
	stageCode, outputType := entries[0].StageCode, entries[0].OutputType
	if stageCode == "" || outputType == "" {
		return nil, errResearchflowStageOutputReadUnavailable
	}
	expectations := make([]researchflowbootstrap.StageOutputExpectation, 0, len(entries))
	seenVersions := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.StageCode != stageCode || entry.OutputType != outputType ||
			entry.SchemaVersion == "" || entry.PayloadSchemaRef == "" ||
			entry.QualitySummarySchemaRef == "" || entry.PayloadValidator == nil ||
			entry.QualitySummaryValidator == nil || seenVersions[entry.SchemaVersion] {
			return nil, errResearchflowStageOutputReadUnavailable
		}
		seenVersions[entry.SchemaVersion] = true
		expectations = append(expectations, researchflowbootstrap.StageOutputExpectation{
			StageCode: entry.StageCode, OutputType: entry.OutputType,
			SchemaVersion: entry.SchemaVersion, SchemaRef: entry.PayloadSchemaRef,
			QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
			PayloadValidator:        entry.PayloadValidator, QualitySummaryValidator: entry.QualitySummaryValidator,
		})
	}
	return &researchflowRunStageOutputReadService{
		runs: runs, reader: reader, expectations: expectations, outputType: outputType,
	}, nil
}

func (service *researchflowRunStageOutputReadService) ReadStageOutput(
	ctx context.Context, runRef, stageCode string,
) (researchflowStageOutputReadRecord, error) {
	if service == nil || service.runs == nil || service.reader == nil || ctx == nil {
		return researchflowStageOutputReadRecord{}, errResearchflowStageOutputReadUnavailable
	}
	if len(service.expectations) == 0 || stageCode != service.expectations[0].StageCode {
		return researchflowStageOutputReadRecord{}, errResearchflowStageOutputNotExposed
	}
	// GetRun 内部会检查 Owner Session 身份和 Run 归属；授权失败时不会触达 Stage Output Reader。
	aggregate, err := service.runs.GetRun(ctx, runRef)
	if err != nil {
		return researchflowStageOutputReadRecord{}, err
	}
	if aggregate.Run.RunRef != runRef {
		return researchflowStageOutputReadRecord{}, researchflowbootstrap.ErrStageOutputIntegrity
	}
	var selected *researchflowbootstrap.StageSnapshot
	for index := range aggregate.Stages {
		stage := &aggregate.Stages[index]
		if stage.StageCode == stageCode {
			selected = stage
			break
		}
	}
	if selected == nil || (selected.Status != researchflowbootstrap.StageStatusSucceeded &&
		selected.Status != researchflowbootstrap.StageStatusDegraded) ||
		selected.OutputRef == nil || selected.QualitySummaryRef == nil {
		return researchflowStageOutputReadRecord{}, errResearchflowStageOutputNotReady
	}
	var lastErr error
	for _, baseExpectation := range service.expectations {
		expectation := baseExpectation
		expectation.ExpectedStageRef = selected.StageRef
		expectation.ExpectedOutputRef = *selected.OutputRef
		expectation.ExpectedQualitySummaryRef = *selected.QualitySummaryRef
		resource, readErr := service.reader.Read(ctx, runRef, expectation)
		if readErr != nil {
			lastErr = readErr
			if errors.Is(readErr, researchflowbootstrap.ErrStageOutputIntegrity) {
				continue
			}
			return researchflowStageOutputReadRecord{}, readErr
		}
		if service.verifyPayload != nil {
			if verifyErr := service.verifyPayload(ctx, resource.Content); verifyErr != nil {
				return researchflowStageOutputReadRecord{}, fmt.Errorf("%w: %v", researchflowbootstrap.ErrStageOutputIntegrity, verifyErr)
			}
		}
		return researchflowStageOutputReadRecord{
			RunRef: runRef, StageCode: stageCode, OutputType: service.outputType,
			SchemaVersion: expectation.SchemaVersion, Payload: append(json.RawMessage(nil), resource.Content...),
		}, nil
	}
	if lastErr != nil {
		return researchflowStageOutputReadRecord{}, lastErr
	}
	return researchflowStageOutputReadRecord{}, errResearchflowStageOutputNotReady
}
