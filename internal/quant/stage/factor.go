package stage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/quant/application"
)

// Factor Stage Adapter：把已授权 Data Close Series Snapshot 交给 Factor 生产 Facade，
// 再把已持久化的 Decimal Metric 投影为 Researchflow Stage Output/Quality。
// 同一批指标共用 Data Snapshot；每个指标仍独立生成 Quant Result 和 Manifest。
//
// Authorization 只由 Data 签发，result_id 只来自已落库 Manifest；Adapter 不推导、不伪造二者。
var ErrInvalidFactorStageRequest = errors.New("invalid Quant Factor stage request")

// FactorRequest 是 Factor Stage Adapter 的输入。
// FactorCode 只用于封闭分派，不透传给 Application；因子参数由活动 Registry Entry 固定。
type FactorRequest struct {
	FactorCode           string
	Symbol               string
	StartDate            string
	EndDate              string
	Limit                int
	SystemAsOf           time.Time
	AllowedProviderCodes []string
}

type FactorAdapter struct {
	snapshots DailyBarsCloseSeriesSnapshotCreator
	service   *application.CreateFactorService
}

func NewFactorAdapter(
	snapshots DailyBarsCloseSeriesSnapshotCreator,
	service *application.CreateFactorService,
) (*FactorAdapter, error) {
	if snapshots == nil || service == nil {
		return nil, ErrInvalidFactorStageRequest
	}
	return &FactorAdapter{snapshots: snapshots, service: service}, nil
}

// validateRequest 校验单个指标和公共行情输入，避免无效请求触达 Data。
func (adapter *FactorAdapter) validateRequest(ctx context.Context, request FactorRequest) error {
	minimumBars, knownCode := factorStageMinimumBarsByCode[request.FactorCode]
	if adapter == nil || adapter.snapshots == nil || adapter.service == nil || ctx == nil ||
		!knownCode ||
		!quantSymbolPattern.MatchString(request.Symbol) ||
		!validISODate(request.StartDate) || !validISODate(request.EndDate) ||
		request.StartDate > request.EndDate ||
		request.Limit < minimumBars || request.Limit > 1000 ||
		request.SystemAsOf.IsZero() || request.SystemAsOf.Location() != time.UTC ||
		!canonicalProviderCodeSet(request.AllowedProviderCodes) {
		return ErrInvalidFactorStageRequest
	}
	return ctx.Err()
}

// createSnapshot 为本次执行创建唯一的、经过 Data 授权的行情快照。
func (adapter *FactorAdapter) createSnapshot(ctx context.Context, request FactorRequest) (SnapshotReferences, error) {
	refs, err := adapter.snapshots.CreateDailyBarsCloseSeriesSnapshot(ctx, SnapshotCreateRequest{
		Symbol: request.Symbol, StartDate: request.StartDate, EndDate: request.EndDate,
		Limit: request.Limit, SystemAsOf: request.SystemAsOf,
		AllowedProviderCodes: append([]string(nil), request.AllowedProviderCodes...),
	})
	if err != nil {
		return SnapshotReferences{}, closeSeriesInputNotApplicable(
			fmt.Errorf("create authorized Data Snapshot for Factor: %w", err),
		)
	}
	if strings.TrimSpace(refs.SnapshotRef) == "" || strings.TrimSpace(refs.AuthorizationRef) == "" {
		return SnapshotReferences{}, ErrInvalidFactorStageRequest
	}
	return refs, nil
}

// Execute 计算单个指标；单指标调用也走统一的快照创建和结果映射逻辑。
func (adapter *FactorAdapter) Execute(
	ctx context.Context,
	request FactorRequest,
) (FactorOutput, FactorQualitySummary, error) {
	if err := adapter.validateRequest(ctx, request); err != nil {
		return FactorOutput{}, FactorQualitySummary{}, err
	}
	refs, err := adapter.createSnapshot(ctx, request)
	if err != nil {
		return FactorOutput{}, FactorQualitySummary{}, err
	}
	return adapter.executeWithSnapshot(ctx, request, refs)
}

// executeWithSnapshot 在已有授权快照上计算一个指标，不重复创建行情快照。
func (adapter *FactorAdapter) executeWithSnapshot(
	ctx context.Context,
	request FactorRequest,
	refs SnapshotReferences,
) (FactorOutput, FactorQualitySummary, error) {
	if err := ctx.Err(); err != nil {
		return FactorOutput{}, FactorQualitySummary{}, err
	}
	execution, err := adapter.service.Execute(ctx, application.CreateFactorRequest{
		FactorCode:       request.FactorCode,
		SnapshotRef:      refs.SnapshotRef,
		AuthorizationRef: refs.AuthorizationRef,
		SystemAsOf:       request.SystemAsOf,
		// Facade 的 parameters 契约是严格空对象：因子参数由 Registry Entry 固定。
		Parameters:           json.RawMessage("{}"),
		AllowedProviderCodes: request.AllowedProviderCodes,
	})
	if err != nil {
		return FactorOutput{}, FactorQualitySummary{}, fmt.Errorf("produce authorized Factor Quant Result: %w", err)
	}
	value := json.RawMessage("null")
	if execution.Metric.Value != nil {
		encoded, encodeErr := json.Marshal(*execution.Metric.Value)
		if encodeErr != nil {
			return FactorOutput{}, FactorQualitySummary{}, ErrInvalidFactorStageOutput
		}
		value = encoded
	}
	output := FactorOutput{
		SchemaVersion:      FactorSchemaVersion,
		ResultID:           execution.Manifest.ResultID,
		SnapshotRef:        execution.SnapshotRef,
		MetricCode:         execution.Metric.MetricCode,
		Value:              value,
		Unit:               execution.Metric.Unit,
		Period:             execution.Metric.Period,
		MetricStatus:       string(execution.Metric.MetricStatus),
		SampleCount:        int64(execution.Metric.SampleCount),
		TradeDate:          execution.Manifest.TradeDate,
		SystemAsOf:         execution.Manifest.SystemAsOf,
		QualityStatus:      execution.Manifest.QualityStatus,
		ResultStatus:       execution.Manifest.ResultStatus,
		CalculationVersion: execution.Metric.CalculationVersion,
	}
	quality := FactorQualitySummary{
		SchemaVersion:         FactorQualitySchemaVersion,
		MetricCode:            execution.Metric.MetricCode,
		QualityStatus:         execution.Manifest.QualityStatus,
		CalendarQualityStatus: execution.Coverage.CalendarQualityStatus,
		ExpectedTradingDays:   execution.Coverage.ExpectedTradingDays,
		ObservedBars:          execution.ObservedBars,
		MinimumRequiredBars:   execution.Coverage.MinimumRequiredBars,
		CoverageSufficient:    execution.Coverage.CoverageSufficient,
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return FactorOutput{}, FactorQualitySummary{}, ErrInvalidFactorStageOutput
	}
	if err := ValidateFactorStageOutputJSON(payload); err != nil {
		return FactorOutput{}, FactorQualitySummary{}, err
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return FactorOutput{}, FactorQualitySummary{}, ErrInvalidFactorStageOutput
	}
	if err := ValidateFactorQualitySummaryJSON(qualityJSON); err != nil {
		return FactorOutput{}, FactorQualitySummary{}, err
	}
	return output, quality, nil
}

// FactorBatchRequest 描述一次 Stage 需要计算的多个指标；公共行情输入只维护一份。
type FactorBatchRequest struct {
	FactorCodes          []string
	Symbol               string
	StartDate            string
	EndDate              string
	Limit                int
	SystemAsOf           time.Time
	AllowedProviderCodes []string
}

// ExecuteBatch 先校验完整指标集合，再创建一次 Data Snapshot，供所有指标共用。
// 每个指标仍调用现有 CreateFactorService，分别生成独立 Quant Result；任一失败整批失败。
func (adapter *FactorAdapter) ExecuteBatch(
	ctx context.Context,
	request FactorBatchRequest,
) ([]FactorOutput, []FactorQualitySummary, error) {
	if len(request.FactorCodes) == 0 || adapter == nil || adapter.snapshots == nil || adapter.service == nil || ctx == nil {
		return nil, nil, ErrInvalidFactorStageRequest
	}
	seen := make(map[string]struct{}, len(request.FactorCodes))
	minimumBars := 0
	for _, code := range request.FactorCodes {
		// 先检查完整指标集合，确保重复或不支持的指标不会在调用 Data 后才被发现。
		requiredBars, supported := factorStageMinimumBarsByCode[code]
		if _, exists := seen[code]; exists || !supported {
			return nil, nil, ErrInvalidFactorStageRequest
		}
		seen[code] = struct{}{}
		if requiredBars > minimumBars {
			minimumBars = requiredBars
		}
	}
	if !quantSymbolPattern.MatchString(request.Symbol) ||
		!validISODate(request.StartDate) || !validISODate(request.EndDate) ||
		request.StartDate > request.EndDate ||
		request.Limit < minimumBars || request.Limit > 1000 ||
		request.SystemAsOf.IsZero() || request.SystemAsOf.Location() != time.UTC ||
		!canonicalProviderCodeSet(request.AllowedProviderCodes) {
		return nil, nil, ErrInvalidFactorStageRequest
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	// 同一批指标使用同一份 PIT 快照，避免重复读取行情和重复签发授权引用。
	refs, err := adapter.createSnapshot(ctx, FactorRequest{
		Symbol: request.Symbol, StartDate: request.StartDate, EndDate: request.EndDate,
		Limit: request.Limit, SystemAsOf: request.SystemAsOf,
		AllowedProviderCodes: request.AllowedProviderCodes,
	})
	if err != nil {
		return nil, nil, err
	}
	outputs := make([]FactorOutput, 0, len(request.FactorCodes))
	qualities := make([]FactorQualitySummary, 0, len(request.FactorCodes))
	for _, code := range request.FactorCodes {
		output, quality, err := adapter.executeWithSnapshot(ctx, FactorRequest{
			FactorCode: code, Symbol: request.Symbol,
			StartDate: request.StartDate, EndDate: request.EndDate,
			Limit: request.Limit, SystemAsOf: request.SystemAsOf,
			AllowedProviderCodes: request.AllowedProviderCodes,
		}, refs)
		if err != nil {
			return nil, nil, fmt.Errorf("produce Factor %s: %w", code, err)
		}
		outputs = append(outputs, output)
		qualities = append(qualities, quality)
	}
	return outputs, qualities, nil
}
