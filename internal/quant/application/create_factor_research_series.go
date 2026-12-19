package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/quant/manifest"
	researchfactor "example.com/stock-analysis-flow/internal/quant/research/factor"
	"example.com/stock-analysis-flow/internal/quant/researchdata"
	"example.com/stock-analysis-flow/internal/quant/result"
)

const factorResearchSeriesAlgorithmVersion = "factor-research-series.v1"

var (
	ErrInvalidCreateFactorResearchSeriesRequest = errors.New("invalid Quant FactorResearchSeries request")
	ErrInvalidFactorResearchSeriesSnapshot      = errors.New("invalid Quant FactorResearchSeries snapshot")
)

// CreateFactorResearchSeriesRequest 描述同一证券池、同一研究截止时间下的多个决策日研究。
type CreateFactorResearchSeriesRequest struct {
	FactorCode           string
	GroupCount           int
	SnapshotBatchRequest researchdata.ResearchDataSnapshotBatchRequest
}

// FactorResearchSeriesExecutionResult 是已持久化的多日期因子研究结果。
type FactorResearchSeriesExecutionResult struct {
	Manifest manifest.Manifest
	Payload  result.FactorResearchSeriesPayload
}

// CreateFactorResearchSeriesService 通过 Data 批量快照执行多日期因子研究，并复用现有结果仓储。
type CreateFactorResearchSeriesService struct {
	creator   researchdata.ResearchDataSnapshotBatchCreator
	reader    researchdata.ResearchDataSnapshotBatchReader
	persister *resultPersister
}

// NewCreateFactorResearchSeriesService 创建多日期因子研究用例。
func NewCreateFactorResearchSeriesService(
	creator researchdata.ResearchDataSnapshotBatchCreator,
	reader researchdata.ResearchDataSnapshotBatchReader,
	repository result.Repository,
) (*CreateFactorResearchSeriesService, error) {
	if creator == nil || reader == nil || repository == nil {
		return nil, ErrInvalidCreateFactorResearchSeriesRequest
	}
	persister, err := newResultPersister(repository)
	if err != nil {
		return nil, err
	}
	return &CreateFactorResearchSeriesService{creator: creator, reader: reader, persister: persister}, nil
}

// Execute 对 Data 批次只创建、授权读取各一次；逐日计算后仅持久化一条父级快照结果。
func (service *CreateFactorResearchSeriesService) Execute(
	ctx context.Context,
	request CreateFactorResearchSeriesRequest,
) (FactorResearchSeriesExecutionResult, error) {
	if service == nil || service.creator == nil || service.reader == nil || service.persister == nil ||
		ctx == nil || strings.TrimSpace(request.FactorCode) == "" || request.FactorCode != strings.TrimSpace(request.FactorCode) ||
		request.GroupCount < 2 || request.GroupCount > 20 || request.SnapshotBatchRequest.Validate() != nil {
		return FactorResearchSeriesExecutionResult{}, ErrInvalidCreateFactorResearchSeriesRequest
	}
	if err := ctx.Err(); err != nil {
		return FactorResearchSeriesExecutionResult{}, err
	}
	if err := researchfactor.ValidateResearchFactorCode(request.FactorCode); err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("%w: %v", ErrInvalidCreateFactorResearchSeriesRequest, err)
	}

	fingerprint, err := factorResearchSeriesParameterFingerprint(request)
	if err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("%w: parameter fingerprint: %v", ErrInvalidCreateFactorResearchSeriesRequest, err)
	}

	// 必须由 Data 原子创建完整批次，Quant 不得循环创建单日快照。
	references, err := service.creator.CreateResearchDataSnapshotBatch(ctx, request.SnapshotBatchRequest)
	if err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("create Data research snapshot batch: %w", err)
	}
	if err := references.Validate(); err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("%w: invalid Data batch references: %v", ErrInvalidFactorResearchSeriesSnapshot, err)
	}
	if err := ctx.Err(); err != nil {
		return FactorResearchSeriesExecutionResult{}, err
	}

	readRequest := researchdata.ResearchDataSnapshotBatchReadRequest{
		BatchSnapshotRef: references.BatchSnapshotRef,
		AuthorizationRef: references.AuthorizationRef,
		PurposeCode:      researchdata.ResearchDataPurposeCode,
	}
	if err := readRequest.Validate(); err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("%w: invalid batch read request", ErrInvalidFactorResearchSeriesSnapshot)
	}
	batch, err := service.reader.ReadAuthorizedResearchDataSnapshotBatch(ctx, readRequest)
	if err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("read authorized Data research snapshot batch: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return FactorResearchSeriesExecutionResult{}, err
	}
	if batch.BatchSnapshotRef != references.BatchSnapshotRef {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("%w: Data returned a different BatchSnapshotRef", ErrInvalidFactorResearchSeriesSnapshot)
	}
	if err := batch.Validate(request.SnapshotBatchRequest); err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("%w: %v", ErrInvalidFactorResearchSeriesSnapshot, err)
	}

	decisions := make([]result.FactorResearchSeriesDecision, 0, len(batch.Snapshots))
	icObservations := make([]researchfactor.ICObservation, 0, len(batch.Snapshots))
	groupObservations := make([]researchfactor.DatedGroupReturnObservation, 0, len(batch.Snapshots))
	allComplete := true
	allInsufficientSample := true

	for index, snapshot := range batch.Snapshots {
		if err := ctx.Err(); err != nil {
			return FactorResearchSeriesExecutionResult{}, err
		}
		snapshotRequest := request.SnapshotBatchRequest.Requests[index]
		built, buildErr := researchfactor.BuildRankICInput(snapshot, snapshotRequest, request.FactorCode)
		if buildErr != nil {
			return FactorResearchSeriesExecutionResult{}, fmt.Errorf("build PIT Rank IC input for %s: %w", snapshotRequest.DecisionDate, buildErr)
		}

		decision, icObservation, groupObservation, status, buildErr := buildFactorResearchSeriesDecision(
			built, request.GroupCount,
		)
		if buildErr != nil {
			return FactorResearchSeriesExecutionResult{}, fmt.Errorf("analyze FactorResearchSeries date %s: %w", snapshotRequest.DecisionDate, buildErr)
		}
		decisions = append(decisions, decision)
		groupObservations = append(groupObservations, groupObservation)
		if icObservation != nil {
			icObservations = append(icObservations, *icObservation)
		}
		if status != "completed" {
			allComplete = false
		}
		if status != "insufficient_sample" {
			allInsufficientSample = false
		}
	}

	var icSummary *result.FactorResearchSeriesICSummary
	if len(icObservations) >= 2 {
		summary, summaryErr := researchfactor.AnalyzeICSeries(icObservations)
		if summaryErr != nil {
			return FactorResearchSeriesExecutionResult{}, fmt.Errorf("summarize Rank IC series: %w", summaryErr)
		}
		icSummary = &result.FactorResearchSeriesICSummary{
			SampleCount: summary.SampleCount, Mean: summary.Mean, SampleStdDev: summary.SampleStdDev,
			PositiveRatio: summary.PositiveRatio, ICIR: summary.ICIR,
			FirstDecisionDate: summary.FirstDecisionDate, LastDecisionDate: summary.LastDecisionDate,
		}
	}
	groupSummary, err := researchfactor.AnalyzeGroupReturnSeries(groupObservations)
	if err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("summarize group return series: %w", err)
	}

	payloadGroups := make([]result.FactorResearchSeriesGroupSummary, len(groupSummary.Groups))
	for index, group := range groupSummary.Groups {
		payloadGroups[index] = result.FactorResearchSeriesGroupSummary{
			Group: group.Group, DecisionCount: group.DecisionCount, MeanReturn: group.MeanReturn,
		}
	}
	payload, err := result.NewFactorResearchSeriesPayload(result.FactorResearchSeriesPayload{
		FactorCode:               request.FactorCode,
		BatchSnapshotRef:         references.BatchSnapshotRef,
		ForwardReturnTradingDays: request.SnapshotBatchRequest.Requests[0].ForwardReturnTradingDays,
		ResearchSystemAsOf:       batch.ResearchSystemAsOf,
		GroupCount:               request.GroupCount,
		DecisionCount:            len(decisions),
		Decisions:                decisions,
		ICSeries:                 icSummary,
		GroupReturnSeries: result.FactorResearchSeriesGroupReturnSummary{
			Groups:                       payloadGroups,
			TopBottomSpreadDecisionCount: groupSummary.TopBottomSpreadDecisionCount,
			MeanTopBottomSpread:          groupSummary.MeanTopBottomSpread,
		},
	})
	if err != nil {
		return FactorResearchSeriesExecutionResult{}, fmt.Errorf("build FactorResearchSeries payload: %w", err)
	}

	resultStatus := "completed"
	if !allComplete {
		resultStatus = "insufficient_data"
		if allInsufficientSample {
			resultStatus = "insufficient_sample"
		}
	}
	firstRequest := request.SnapshotBatchRequest.Requests[0]
	input := manifest.Input{
		ResultType:           "factor_research_series",
		Scope:                "market",
		TradeDate:            firstRequest.DecisionDate,
		Period:               fmt.Sprintf("%dd/%ddates", firstRequest.ForwardReturnTradingDays, len(decisions)),
		QualityStatus:        batch.QualityStatus,
		ResultStatus:         resultStatus,
		SchemaVersion:        result.EnvelopeSchemaVersion,
		PayloadSchemaVersion: "1.0.0",
		AlgorithmVersion:     factorResearchSeriesAlgorithmVersion,
		ParameterFingerprint: fingerprint,
		SystemAsOf:           firstRequest.ResearchSystemAsOf,
		// Manifest 只绑定父级批次；子快照属于批次内部证据，不单独暴露为输入引用。
		InputSnapshotRefs: []string{references.BatchSnapshotRef},
	}
	persisted, err := service.persister.persist(ctx, input, payload)
	if err != nil {
		return FactorResearchSeriesExecutionResult{}, err
	}
	return FactorResearchSeriesExecutionResult{Manifest: persisted, Payload: payload.Summary()}, nil
}

func buildFactorResearchSeriesDecision(
	built researchfactor.RankICInputBuildResult,
	groupCount int,
) (result.FactorResearchSeriesDecision, *researchfactor.ICObservation, researchfactor.DatedGroupReturnObservation, string, error) {
	observations := built.Request.Observations
	decision := result.FactorResearchSeriesDecision{
		DecisionDate:           built.Request.DecisionDate,
		DecisionAsOf:           built.Request.DecisionAsOf.UTC().Format(time.RFC3339Nano),
		ForwardReturnStartDate: built.Request.ForwardReturnStartDate,
		ForwardReturnEndDate:   built.Request.ForwardReturnEndDate,
		SampleCount:            len(observations),
		RankICStatus:           "insufficient_sample",
		GroupReturnStatus:      "insufficient_sample",
		Groups:                 make([]result.FactorResearchGroupReturn, groupCount),
		Exclusions:             make([]result.FactorResearchExclusion, 0, len(built.Exclusions)),
	}
	for index := range decision.Groups {
		decision.Groups[index].Group = index + 1
	}
	for _, exclusion := range built.Exclusions {
		decision.Exclusions = append(decision.Exclusions, result.FactorResearchExclusion{
			Symbol: exclusion.Symbol, ReasonCode: exclusion.ReasonCode,
		})
	}

	groupInput := make([]researchfactor.GroupObservation, 0, len(observations))
	for _, observation := range observations {
		groupInput = append(groupInput, researchfactor.GroupObservation{
			Symbol: observation.Symbol, FactorValue: observation.FactorValue, ForwardReturn: observation.ForwardReturn,
		})
	}
	groupObservation := researchfactor.DatedGroupReturnObservation{
		DecisionDate: built.Request.DecisionDate,
		Groups:       make([]researchfactor.GroupReturn, groupCount),
	}
	for index := range groupObservation.Groups {
		groupObservation.Groups[index].Group = index + 1
	}
	if len(observations) == 0 {
		decision.RankICStatus = "insufficient_data"
		decision.GroupReturnStatus = "insufficient_data"
	} else {
		decision.RankICStatus = "insufficient_sample"
		if len(observations) >= 3 {
			analyzed, err := researchfactor.AnalyzeRankIC(built.Request)
			if err == nil {
				value := analyzed.RankIC
				decision.RankIC = &value
				decision.RankICStatus = "completed"
			} else if strings.Contains(err.Error(), "constant series") {
				decision.RankICStatus = "undefined"
			} else {
				return result.FactorResearchSeriesDecision{}, nil, researchfactor.DatedGroupReturnObservation{}, "", err
			}
		}
		if len(observations) >= groupCount {
			analyzed, err := researchfactor.AnalyzeGroupReturns(groupInput, groupCount)
			if err != nil {
				return result.FactorResearchSeriesDecision{}, nil, researchfactor.DatedGroupReturnObservation{}, "", err
			}
			decision.GroupReturnStatus = "completed"
			decision.Groups = mapFactorResearchGroups(analyzed.Groups)
			decision.TopBottomSpread = analyzed.TopBottomSpread
			groupObservation.Groups = analyzed.Groups
			groupObservation.TopBottomSpread = analyzed.TopBottomSpread
		}
	}
	var icObservation *researchfactor.ICObservation
	if decision.RankICStatus == "completed" {
		icObservation = &researchfactor.ICObservation{DecisionDate: decision.DecisionDate, RankIC: *decision.RankIC}
	}
	status := "completed"
	if decision.RankICStatus != "completed" || decision.GroupReturnStatus != "completed" {
		status = "insufficient_data"
		if (decision.RankICStatus == "insufficient_sample" || decision.RankICStatus == "undefined") &&
			(decision.GroupReturnStatus == "insufficient_sample") {
			status = "insufficient_sample"
		}
	}
	return decision, icObservation, groupObservation, status, nil
}

type factorResearchSeriesParameterSet struct {
	FactorCode    string                                     `json:"factor_code"`
	GroupCount    int                                        `json:"group_count"`
	BatchRequests []researchdata.ResearchDataSnapshotRequest `json:"batch_requests"`
}

// 指纹覆盖有序决策日及所有影响 PIT 样本、收益窗口和计算口径的参数。
func factorResearchSeriesParameterFingerprint(request CreateFactorResearchSeriesRequest) (string, error) {
	parameters := factorResearchSeriesParameterSet{
		FactorCode:    request.FactorCode,
		GroupCount:    request.GroupCount,
		BatchRequests: append([]researchdata.ResearchDataSnapshotRequest{}, request.SnapshotBatchRequest.Requests...),
	}
	raw, err := json.Marshal(parameters)
	if err != nil {
		return "", err
	}
	return manifest.FingerprintPayload(raw)
}

// 避免 NaN/Inf 进入序列统计；最终 payload 校验仍会再次验证汇总值。
func validFactorResearchSeriesFloat(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
