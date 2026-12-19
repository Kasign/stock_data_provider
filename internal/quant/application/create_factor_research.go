package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/quant/manifest"
	researchfactor "example.com/stock-analysis-flow/internal/quant/research/factor"
	"example.com/stock-analysis-flow/internal/quant/researchdata"
	"example.com/stock-analysis-flow/internal/quant/result"
)

const factorResearchAlgorithmVersion = "factor-research.v2"

var (
	ErrInvalidCreateFactorResearchRequest = errors.New("invalid Quant FactorResearch request")
	ErrInvalidFactorResearchSnapshot      = errors.New("invalid Quant FactorResearch snapshot")
)

// CreateFactorResearchRequest 描述一次单因子、单决策日、单未来收益窗口的横截面研究。
type CreateFactorResearchRequest struct {
	FactorCode      string
	GroupCount      int
	SnapshotRequest researchdata.ResearchDataSnapshotRequest
}

// FactorResearchExecutionResult 是已持久化的横截面研究摘要。
type FactorResearchExecutionResult struct {
	Manifest manifest.Manifest
	Payload  result.FactorResearchPayload
}

// CreateFactorResearchService 串联 Data Snapshot、Rank IC 输入构建、统计计算和 Quant 结果持久化。
// Data Adapter 负责创建快照与授权读取；本服务不直接访问 Provider，也不复制行情数据。
type CreateFactorResearchService struct {
	creator   researchdata.ResearchDataSnapshotCreator
	reader    researchdata.ResearchDataSnapshotReader
	persister *resultPersister
}

// NewCreateFactorResearchService 创建因子研究应用用例。
func NewCreateFactorResearchService(
	creator researchdata.ResearchDataSnapshotCreator,
	reader researchdata.ResearchDataSnapshotReader,
	repository result.Repository,
) (*CreateFactorResearchService, error) {
	if creator == nil || reader == nil || repository == nil {
		return nil, ErrInvalidCreateFactorResearchRequest
	}
	persister, err := newResultPersister(repository)
	if err != nil {
		return nil, err
	}
	return &CreateFactorResearchService{
		creator:   creator,
		reader:    reader,
		persister: persister,
	}, nil
}

// Execute 创建并读取 PIT Snapshot，计算 Rank IC，并将强类型结果写入不可变 Quant Repository。
// 样本不足三只时仍持久化 insufficient_sample 结果，RankIC 保持 null，不伪造统计值。
func (service *CreateFactorResearchService) Execute(
	ctx context.Context,
	request CreateFactorResearchRequest,
) (FactorResearchExecutionResult, error) {
	if service == nil || service.creator == nil || service.reader == nil || service.persister == nil ||
		ctx == nil || strings.TrimSpace(request.FactorCode) == "" || request.FactorCode != strings.TrimSpace(request.FactorCode) ||
		request.GroupCount < 2 || request.GroupCount > 20 || request.SnapshotRequest.Validate() != nil {
		return FactorResearchExecutionResult{}, ErrInvalidCreateFactorResearchRequest
	}
	if err := ctx.Err(); err != nil {
		return FactorResearchExecutionResult{}, err
	}
	if err := researchfactor.ValidateResearchFactorCode(request.FactorCode); err != nil {
		return FactorResearchExecutionResult{}, fmt.Errorf("%w: %v", ErrInvalidCreateFactorResearchRequest, err)
	}

	parameterFingerprint, err := factorResearchParameterFingerprint(request)
	if err != nil {
		return FactorResearchExecutionResult{}, fmt.Errorf("%w: parameter fingerprint: %v", ErrInvalidCreateFactorResearchRequest, err)
	}

	references, err := service.creator.CreateResearchDataSnapshot(ctx, request.SnapshotRequest)
	if err != nil {
		return FactorResearchExecutionResult{}, fmt.Errorf("create Data research snapshot: %w", err)
	}
	if err := references.Validate(); err != nil {
		return FactorResearchExecutionResult{}, fmt.Errorf("%w: invalid Data snapshot references: %v", ErrInvalidFactorResearchSnapshot, err)
	}
	if err := ctx.Err(); err != nil {
		return FactorResearchExecutionResult{}, err
	}

	readRequest := researchdata.ResearchDataSnapshotReadRequest{
		SnapshotRef:      references.SnapshotRef,
		AuthorizationRef: references.AuthorizationRef,
		PurposeCode:      researchdata.ResearchDataPurposeCode,
	}
	if err := readRequest.Validate(); err != nil {
		return FactorResearchExecutionResult{}, fmt.Errorf("%w: invalid snapshot read request", ErrInvalidFactorResearchSnapshot)
	}
	snapshot, err := service.reader.ReadAuthorizedResearchDataSnapshot(ctx, readRequest)
	if err != nil {
		return FactorResearchExecutionResult{}, fmt.Errorf("read authorized Data research snapshot: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return FactorResearchExecutionResult{}, err
	}
	if snapshot.SnapshotRef != references.SnapshotRef {
		return FactorResearchExecutionResult{}, fmt.Errorf("%w: Data returned a different SnapshotRef", ErrInvalidFactorResearchSnapshot)
	}

	built, err := researchfactor.BuildRankICInput(snapshot, request.SnapshotRequest, request.FactorCode)
	if err != nil {
		return FactorResearchExecutionResult{}, fmt.Errorf("build PIT Rank IC input: %w", err)
	}

	groupObservations := make([]researchfactor.GroupObservation, 0, len(built.Request.Observations))
	for _, observation := range built.Request.Observations {
		groupObservations = append(groupObservations, researchfactor.GroupObservation{
			Symbol: observation.Symbol, FactorValue: observation.FactorValue, ForwardReturn: observation.ForwardReturn,
		})
	}
	groupStatus := "insufficient_sample"
	groupResult := researchfactor.GroupReturnResult{
		GroupCount:  request.GroupCount,
		SampleCount: len(groupObservations),
		Groups:      make([]researchfactor.GroupReturn, request.GroupCount),
	}
	for index := range groupResult.Groups {
		groupResult.Groups[index].Group = index + 1
	}
	if len(groupObservations) >= request.GroupCount {
		groupResult, err = researchfactor.AnalyzeGroupReturns(groupObservations, request.GroupCount)
		if err != nil {
			return FactorResearchExecutionResult{}, fmt.Errorf("analyze factor group returns: %w", err)
		}
		groupStatus = "completed"
	}

	var rankIC *float64
	rankICStatus := "insufficient_sample"
	rankICStatus := "insufficient_sample"
	if len(built.Request.Observations) >= 3 {
		analyzed, analyzeErr := researchfactor.AnalyzeRankIC(built.Request)
		if analyzeErr != nil {
			if !errors.Is(analyzeErr, researchfactor.ErrUndefinedRankIC) {
				return FactorResearchExecutionResult{}, fmt.Errorf("analyze Rank IC: %w", analyzeErr)
			}
			// 数学上不可定义不代表输入无效；保留本次研究及可计算的分组结果。
			rankICStatus = "undefined"
		} else {
			rankIC = &analyzed.RankIC
			rankICStatus = "completed"
		}
	}
	// Manifest 描述整份研究结果：Rank IC 与分组收益都完成才算 completed；
	// 两项都因样本不足而无法计算才算 insufficient_sample，其余不完整情况统一为 insufficient_data。
	resultStatus := "insufficient_data"
	if rankICStatus == "completed" && groupStatus == "completed" {
		resultStatus = "completed"
	} else if rankICStatus == "insufficient_sample" && groupStatus == "insufficient_sample" {
		resultStatus = "insufficient_sample"
	}

	exclusions := make([]result.FactorResearchExclusion, 0, len(built.Exclusions))
	for _, exclusion := range built.Exclusions {
		exclusions = append(exclusions, result.FactorResearchExclusion{
			Symbol:     exclusion.Symbol,
			ReasonCode: exclusion.ReasonCode,
		})
	}
	sort.Slice(exclusions, func(i, j int) bool { return exclusions[i].Symbol < exclusions[j].Symbol })

	payload, err := result.NewFactorResearchPayload(result.FactorResearchPayload{
		FactorCode:               request.FactorCode,
		SnapshotRef:              snapshot.SnapshotRef,
		ForwardReturnTradingDays: built.ForwardReturnTradingDays,
		DecisionDate:             built.Request.DecisionDate,
		DecisionAsOf:             built.Request.DecisionAsOf.UTC().Format(time.RFC3339Nano),
		ResearchSystemAsOf:       built.Request.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		ForwardReturnStartDate:   built.Request.ForwardReturnStartDate,
		ForwardReturnEndDate:     built.Request.ForwardReturnEndDate,
		SampleCount:              len(built.Request.Observations),
		RankICStatus:             rankICStatus,
		RankIC:                   rankIC,
		GroupCount:               request.GroupCount,
		GroupReturnStatus:        groupStatus,
		Groups:                   mapFactorResearchGroups(groupResult.Groups),
		TopBottomSpread:          groupResult.TopBottomSpread,
		Exclusions:               exclusions,
	})
	if err != nil {
		return FactorResearchExecutionResult{}, fmt.Errorf("build FactorResearch result payload: %w", err)
	}

	input := manifest.Input{
		ResultType:           "factor_research",
		Scope:                "market",
		TradeDate:            request.SnapshotRequest.DecisionDate,
		Period:               fmt.Sprintf("%dd", request.SnapshotRequest.ForwardReturnTradingDays),
		QualityStatus:        snapshot.QualityStatus,
		ResultStatus:         resultStatus,
		SchemaVersion:        result.EnvelopeSchemaVersion,
		PayloadSchemaVersion: "3.0.0",
		AlgorithmVersion:     factorResearchAlgorithmVersion,
		ParameterFingerprint: parameterFingerprint,
		SystemAsOf:           request.SnapshotRequest.ResearchSystemAsOf,
		InputSnapshotRefs:    []string{snapshot.SnapshotRef},
	}
	persisted, err := service.persister.persist(ctx, input, payload)
	if err != nil {
		return FactorResearchExecutionResult{}, err
	}
	return FactorResearchExecutionResult{
		Manifest: persisted,
		Payload:  payload.Summary(),
	}, nil
}

type factorResearchParameterSet struct {
	FactorCode               string   `json:"factor_code"`
	GroupCount               int      `json:"group_count"`
	UniverseKind             string   `json:"universe_kind"`
	UniverseIndexCode        string   `json:"universe_index_code,omitempty"`
	UniverseSymbols          []string `json:"universe_symbols,omitempty"`
	DecisionDate             string   `json:"decision_date"`
	DecisionAsOf             string   `json:"decision_as_of"`
	ResearchSystemAsOf       string   `json:"research_system_as_of"`
	HistoryStartDate         string   `json:"history_start_date"`
	ForwardReturnTradingDays int      `json:"forward_return_trading_days"`
	FeatureAdjustmentBasis   string   `json:"feature_adjustment_basis"`
	OutcomeAdjustmentBasis   string   `json:"outcome_adjustment_basis"`
	RequiredFields           []string `json:"required_fields"`
	AllowedProviderCodes     []string `json:"allowed_provider_codes"`
}

// factorResearchParameterFingerprint 固定所有会改变研究样本或算法输入的请求参数。
func factorResearchParameterFingerprint(request CreateFactorResearchRequest) (string, error) {
	parameters := factorResearchParameterSet{
		FactorCode:               request.FactorCode,
		GroupCount:               request.GroupCount,
		UniverseKind:             string(request.SnapshotRequest.Universe.Kind),
		UniverseIndexCode:        request.SnapshotRequest.Universe.IndexCode,
		UniverseSymbols:          append([]string{}, request.SnapshotRequest.Universe.Symbols...),
		DecisionDate:             request.SnapshotRequest.DecisionDate,
		DecisionAsOf:             request.SnapshotRequest.DecisionAsOf.UTC().Format(time.RFC3339Nano),
		ResearchSystemAsOf:       request.SnapshotRequest.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		HistoryStartDate:         request.SnapshotRequest.HistoryStartDate,
		ForwardReturnTradingDays: request.SnapshotRequest.ForwardReturnTradingDays,
		FeatureAdjustmentBasis:   request.SnapshotRequest.FeatureAdjustmentBasis,
		OutcomeAdjustmentBasis:   request.SnapshotRequest.OutcomeAdjustmentBasis,
		RequiredFields:           append([]string{}, request.SnapshotRequest.RequiredFields...),
		AllowedProviderCodes:     append([]string{}, request.SnapshotRequest.AllowedProviderCodes...),
	}
	raw, err := json.Marshal(parameters)
	if err != nil {
		return "", err
	}
	return manifest.FingerprintPayload(raw)
}

func mapFactorResearchGroups(groups []researchfactor.GroupReturn) []result.FactorResearchGroupReturn {
	mapped := make([]result.FactorResearchGroupReturn, len(groups))
	for index, group := range groups {
		mapped[index] = result.FactorResearchGroupReturn{
			Group: group.Group, SampleCount: group.SampleCount, Return: group.Return,
		}
	}
	return mapped
}
