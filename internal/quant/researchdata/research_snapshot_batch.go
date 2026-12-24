package researchdata

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	ResearchDataSnapshotBatchPayloadKind           = "cross_sectional_research_panel_batch"
	ResearchDataSnapshotBatchManifestSchemaVersion = "1.0.0"
	ResearchDataSnapshotBatchPayloadSchemaVersion  = "1.0.0"
	MaxResearchDataSnapshotBatchSize               = 500
)

var ErrInvalidResearchDataSnapshotBatchRequest = errors.New("invalid Quant research data snapshot batch request")

// ResearchDataSnapshotBatchRequest 要求 Data 在一次原子操作中冻结多个决策日的横截面快照。
// 每个子请求保留原有单日 PIT 语义；批次中的证券池、研究截止时间和计算口径必须一致。
type ResearchDataSnapshotBatchRequest struct {
	Requests []ResearchDataSnapshotRequest
}

func (request ResearchDataSnapshotBatchRequest) Validate() error {
	if len(request.Requests) < 2 || len(request.Requests) > MaxResearchDataSnapshotBatchSize {
		return ErrInvalidResearchDataSnapshotBatchRequest
	}
	first := request.Requests[0]
	if first.Validate() != nil {
		return ErrInvalidResearchDataSnapshotBatchRequest
	}
	previousDecisionDate := ""
	for _, item := range request.Requests {
		if item.Validate() != nil ||
			(previousDecisionDate != "" && item.DecisionDate <= previousDecisionDate) ||
			!sameResearchSnapshotBatchScope(first, item) {
			return ErrInvalidResearchDataSnapshotBatchRequest
		}
		previousDecisionDate = item.DecisionDate
	}
	return nil
}

func sameResearchSnapshotBatchScope(first, candidate ResearchDataSnapshotRequest) bool {
	return sameResearchUniverse(first.Universe, candidate.Universe) &&
		first.ResearchSystemAsOf.Equal(candidate.ResearchSystemAsOf) &&
		first.HistoryStartDate == candidate.HistoryStartDate &&
		first.ForwardReturnTradingDays == candidate.ForwardReturnTradingDays &&
		first.FeatureAdjustmentBasis == candidate.FeatureAdjustmentBasis &&
		first.OutcomeAdjustmentBasis == candidate.OutcomeAdjustmentBasis &&
		sameResearchStrings(first.RequiredFields, candidate.RequiredFields) &&
		sameResearchStrings(first.AllowedProviderCodes, candidate.AllowedProviderCodes)
}

func sameResearchUniverse(first, candidate ResearchUniverseSpec) bool {
	return first.Kind == candidate.Kind &&
		first.IndexCode == candidate.IndexCode &&
		sameResearchStrings(first.Symbols, candidate.Symbols)
}

func sameResearchStrings(first, candidate []string) bool {
	if len(first) != len(candidate) {
		return false
	}
	for index := range first {
		if first[index] != candidate[index] {
			return false
		}
	}
	return true
}

// ResearchDataSnapshotBatchReferences 是 Data 创建原子批次后返回的父级不可变引用。
// AuthorizationRef 必须绑定整个批次及其全部子快照，不能只授权其中某个决策日。
type ResearchDataSnapshotBatchReferences struct {
	BatchSnapshotRef string
	AuthorizationRef string
}

func (references ResearchDataSnapshotBatchReferences) Validate() error {
	if strings.TrimSpace(references.BatchSnapshotRef) == "" ||
		references.BatchSnapshotRef != strings.TrimSpace(references.BatchSnapshotRef) ||
		strings.TrimSpace(references.AuthorizationRef) == "" ||
		references.AuthorizationRef != strings.TrimSpace(references.AuthorizationRef) {
		return errors.New("invalid Quant research data snapshot batch references")
	}
	return nil
}

type ResearchDataSnapshotBatchReadRequest struct {
	BatchSnapshotRef string
	AuthorizationRef string
	PurposeCode      string
}

func (request ResearchDataSnapshotBatchReadRequest) Validate() error {
	if strings.TrimSpace(request.BatchSnapshotRef) == "" ||
		request.BatchSnapshotRef != strings.TrimSpace(request.BatchSnapshotRef) ||
		strings.TrimSpace(request.AuthorizationRef) == "" ||
		request.AuthorizationRef != strings.TrimSpace(request.AuthorizationRef) ||
		request.PurposeCode != ResearchDataPurposeCode {
		return errors.New("invalid Quant research data snapshot batch read request")
	}
	return nil
}

// ResearchDataSnapshotBatch 是 Data 在一次授权读取中返回的完整多决策日数据面板。
// Snapshots 必须按请求日期顺序返回；父级 BatchSnapshotRef 是本批次唯一的输入证据引用。
type ResearchDataSnapshotBatch struct {
	BatchSnapshotRef      string
	ManifestSchemaVersion string
	PayloadSchemaVersion  string
	PayloadKind           string
	CallerRef             string
	PurposeCode           string
	ResearchSystemAsOf    string
	Snapshots             []ResearchDataSnapshot
	QualityStatus         string
	Warnings              []string
}

func (batch ResearchDataSnapshotBatch) Validate(request ResearchDataSnapshotBatchRequest) error {
	if request.Validate() != nil ||
		strings.TrimSpace(batch.BatchSnapshotRef) == "" ||
		batch.BatchSnapshotRef != strings.TrimSpace(batch.BatchSnapshotRef) ||
		batch.ManifestSchemaVersion != ResearchDataSnapshotBatchManifestSchemaVersion ||
		batch.PayloadSchemaVersion != ResearchDataSnapshotBatchPayloadSchemaVersion ||
		batch.PayloadKind != ResearchDataSnapshotBatchPayloadKind ||
		strings.TrimSpace(batch.CallerRef) == "" ||
		batch.CallerRef != strings.TrimSpace(batch.CallerRef) ||
		batch.PurposeCode != ResearchDataPurposeCode ||
		batch.ResearchSystemAsOf != request.Requests[0].ResearchSystemAsOf.UTC().Format(time.RFC3339Nano) ||
		batch.QualityStatus == "" ||
		len(batch.Snapshots) != len(request.Requests) {
		return fmt.Errorf("invalid Quant research data snapshot batch identity or request binding")
	}
	seenSnapshotRefs := make(map[string]struct{}, len(batch.Snapshots))
	calendarRef := ""
	featureAdjustmentAlgorithmVersion := ""
	outcomeAdjustmentAlgorithmVersion := ""
	for index, snapshot := range batch.Snapshots {
		// 先保留子快照自身校验原因，避免把 PIT/行情证据错误误报为批次身份错误。
		if err := snapshot.Validate(request.Requests[index]); err != nil {
			return fmt.Errorf("research data snapshot batch child %d does not match its request: %w", index, err)
		}
		if snapshot.CallerRef != batch.CallerRef ||
			snapshot.PurposeCode != batch.PurposeCode ||
			snapshot.ResearchSystemAsOf != batch.ResearchSystemAsOf {
			return fmt.Errorf("research data snapshot batch child %d does not match batch identity", index)
		}
		if strings.TrimSpace(snapshot.SnapshotRef) == "" || snapshot.SnapshotRef != strings.TrimSpace(snapshot.SnapshotRef) {
			return fmt.Errorf("invalid child snapshot reference")
		}
		if snapshot.SnapshotRef == batch.BatchSnapshotRef {
			return fmt.Errorf("research data snapshot batch reference duplicates a child snapshot reference")
		}
		if _, exists := seenSnapshotRefs[snapshot.SnapshotRef]; exists {
			return fmt.Errorf("duplicate child snapshot reference %q", snapshot.SnapshotRef)
		}
		seenSnapshotRefs[snapshot.SnapshotRef] = struct{}{}
		if calendarRef == "" {
			calendarRef = snapshot.TradingCalendarRef
			featureAdjustmentAlgorithmVersion = snapshot.FeatureAdjustmentAlgorithmVersion
			outcomeAdjustmentAlgorithmVersion = snapshot.OutcomeAdjustmentAlgorithmVersion
		} else {
			if snapshot.TradingCalendarRef != calendarRef {
				return fmt.Errorf("research data snapshot batch mixes trading calendar versions")
			}
			if snapshot.FeatureAdjustmentAlgorithmVersion != featureAdjustmentAlgorithmVersion ||
				snapshot.OutcomeAdjustmentAlgorithmVersion != outcomeAdjustmentAlgorithmVersion {
				return fmt.Errorf("research data snapshot batch mixes adjustment algorithm versions")
			}
		}
	}
	return nil
}

// ResearchDataSnapshotBatchCreator 由 Server 的 Data Adapter 实现。
// Data 必须一次性冻结所有决策日、历史证券池和同一交易日历，不得在 Quant 中循环调用单日 Creator 拼接。
type ResearchDataSnapshotBatchCreator interface {
	CreateResearchDataSnapshotBatch(context.Context, ResearchDataSnapshotBatchRequest) (ResearchDataSnapshotBatchReferences, error)
}

// ResearchDataSnapshotBatchReader 由 Server 的 Data Adapter 实现。
// Data 必须重新验证父级授权、撤销状态、调用方和 Purpose，并完整返回批次内全部子快照。
type ResearchDataSnapshotBatchReader interface {
	ReadAuthorizedResearchDataSnapshotBatch(context.Context, ResearchDataSnapshotBatchReadRequest) (ResearchDataSnapshotBatch, error)
}
