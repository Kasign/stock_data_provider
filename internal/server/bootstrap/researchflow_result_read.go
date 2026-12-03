package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

var (
	errResearchflowResultReadUnavailable = errors.New("Server Researchflow result read is unavailable")
	errResearchflowResultTypeNotExposed  = errors.New("Server Researchflow result type is not exposed")
)

type quantResultsForRunUseCase interface {
	Execute(context.Context, string, []quantcontract.RunStageSnapshot) ([]quantcontract.ResultEnvelope, error)
}

var _ quantResultsForRunUseCase = (*quantcontract.GetResultsForRun)(nil)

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
	stages := make([]quantcontract.RunStageSnapshot, 0, len(aggregate.Stages))
	for _, stage := range aggregate.Stages {
		stages = append(stages, quantcontract.RunStageSnapshot{
			RunRef: stage.RunRef, Ref: stage.StageRef, Code: stage.StageCode, Status: stage.Status,
			OutputRef:         cloneQuantReadRef(stage.OutputRef),
			QualitySummaryRef: cloneQuantReadRef(stage.QualitySummaryRef),
		})
	}
	return s.reader.quantResultsForRun.Execute(ctx, runRef, stages)
}

func cloneQuantReadRef(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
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
	case "indicator", "factor", "trend":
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
