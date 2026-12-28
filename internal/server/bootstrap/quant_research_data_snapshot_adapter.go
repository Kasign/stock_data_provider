package bootstrap

import (
	"context"
	"errors"
	"fmt"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

// quantResearchDataSnapshotPort 是横截面研究所需的最窄 Data 边界。
type quantResearchDataSnapshotPort interface {
	CreateCrossSectionalResearchSnapshot(
		context.Context, marketdatacontract.CrossSectionalResearchCreateRequest, string,
	) (marketdatacontract.CrossSectionalResearchSnapshotReferences, error)
	ReadAuthorizedCrossSectionalResearchSnapshot(
		context.Context, string, string, string,
	) (marketdatacontract.CrossSectionalResearchSnapshot, error)
}


// quantResearchDataSnapshotBatchPort 是可选的批次扩展，不扩大单日 Data Port 的实现要求。
type quantResearchDataSnapshotBatchPort interface {
	CreateCrossSectionalResearchBatchSnapshot(
		context.Context, marketdatacontract.CrossSectionalResearchBatchCreateRequest, string,
	) (marketdatacontract.CrossSectionalResearchBatchSnapshotReferences, error)
	ReadAuthorizedCrossSectionalResearchBatchSnapshot(
		context.Context, string, string, string,
	) (marketdatacontract.CrossSectionalResearchBatchSnapshot, error)
}

type quantResearchDataSnapshotAdapter struct {
	data quantResearchDataSnapshotPort
}

func newQuantResearchDataSnapshotAdapter(data quantResearchDataSnapshotPort) (*quantResearchDataSnapshotAdapter, error) {
	if data == nil {
		return nil, errors.New("Quant research-data adapter requires the Market Data module")
	}
	return &quantResearchDataSnapshotAdapter{data: data}, nil
}

// CreateResearchDataSnapshot 将 Quant 的显式证券池请求转换为 Data-owned PIT Snapshot 请求。
// 当前 Data 只承诺 explicit_symbols；不把当前证券目录冒充历史全市场或指数成分股。
func (a *quantResearchDataSnapshotAdapter) CreateResearchDataSnapshot(
	ctx context.Context, request quantcontract.ResearchDataSnapshotRequest,
) (quantcontract.ResearchDataSnapshotReferences, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantcontract.ResearchDataSnapshotReferences{}, errors.New("Quant research-data Snapshot creator unavailable")
	}
	if err := request.Validate(); err != nil {
		return quantcontract.ResearchDataSnapshotReferences{}, err
	}
	if request.Universe.Kind != quantcontract.ResearchUniverseExplicitSymbols {
		return quantcontract.ResearchDataSnapshotReferences{}, errors.New("Data cross-sectional creator currently supports explicit_symbols only")
	}
	featureBasis, err := crossSectionalAdjustmentBasis(request.FeatureAdjustmentBasis)
	if err != nil {
		return quantcontract.ResearchDataSnapshotReferences{}, err
	}
	outcomeBasis, err := crossSectionalAdjustmentBasis(request.OutcomeAdjustmentBasis)
	if err != nil {
		return quantcontract.ResearchDataSnapshotReferences{}, err
	}
	refs, err := a.data.CreateCrossSectionalResearchSnapshot(ctx, marketdatacontract.CrossSectionalResearchCreateRequest{
		Symbols:                  append([]string(nil), request.Universe.Symbols...),
		DecisionDate:             request.DecisionDate,
		HistoryStartDate:         request.HistoryStartDate,
		ForwardReturnTradingDays: request.ForwardReturnTradingDays,
		RequiredFields:           append([]string(nil), request.RequiredFields...),
		AllowedProviderCodes:     append([]string(nil), request.AllowedProviderCodes...),
		DecisionAsOf:             request.DecisionAsOf.UTC(),
		ResearchSystemAsOf:       request.ResearchSystemAsOf.UTC(),
		FeatureAdjustmentBasis:   featureBasis,
		OutcomeAdjustmentBasis:   outcomeBasis,
	}, quantcontract.ResearchDataPurposeCode)
	if err != nil {
		return quantcontract.ResearchDataSnapshotReferences{}, fmt.Errorf("Data CreateCrossSectionalResearchSnapshot: %w", err)
	}
	result := quantcontract.ResearchDataSnapshotReferences{
		SnapshotRef: refs.SnapshotRef, AuthorizationRef: refs.AuthorizationRef,
	}
	if err := result.Validate(); err != nil {
		return quantcontract.ResearchDataSnapshotReferences{}, fmt.Errorf("Data returned invalid cross-sectional references: %w", err)
	}
	return result, nil
}

// ReadAuthorizedResearchDataSnapshot 只做 Data-to-Quant DTO 映射；授权与指纹由 Data 负责并在边界再次复核。
func (a *quantResearchDataSnapshotAdapter) ReadAuthorizedResearchDataSnapshot(
	ctx context.Context, request quantcontract.ResearchDataSnapshotReadRequest,
) (quantcontract.ResearchDataSnapshot, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantcontract.ResearchDataSnapshot{}, errors.New("Quant research-data Snapshot reader unavailable")
	}
	if err := request.Validate(); err != nil {
		return quantcontract.ResearchDataSnapshot{}, err
	}
	snapshot, err := a.data.ReadAuthorizedCrossSectionalResearchSnapshot(
		ctx, request.SnapshotRef, request.AuthorizationRef, request.PurposeCode,
	)
	if err != nil {
		return quantcontract.ResearchDataSnapshot{}, fmt.Errorf("Data ReadAuthorizedCrossSectionalResearchSnapshot: %w", err)
	}
	if err := snapshot.Verify(); err != nil {
		return quantcontract.ResearchDataSnapshot{}, fmt.Errorf("Data returned invalid cross-sectional Snapshot: %w", err)
	}
	manifest, payload := snapshot.Manifest, snapshot.Payload
	if manifest.SnapshotRef != request.SnapshotRef || manifest.PurposeCode != request.PurposeCode ||
		payload.PayloadKind != quantcontract.ResearchDataSnapshotPayloadKind {
		return quantcontract.ResearchDataSnapshot{}, errors.New("Data cross-sectional Snapshot identity mismatch")
	}
	featureAlgorithm := payload.FeatureAdjustmentAlgorithmVersion
	if string(payload.FeatureAdjustmentBasis) == "none" {
		featureAlgorithm = ""
	}
	outcomeAlgorithm := payload.OutcomeAdjustmentAlgorithmVersion
	if string(payload.OutcomeAdjustmentBasis) == "none" {
		outcomeAlgorithm = ""
	}
	result := quantcontract.ResearchDataSnapshot{
		SnapshotRef:                       manifest.SnapshotRef,
		ManifestSchemaVersion:             manifest.SchemaVersion,
		PayloadSchemaVersion:              payload.SchemaVersion,
		PayloadKind:                       payload.PayloadKind,
		CallerRef:                         manifest.CallerRef,
		PurposeCode:                       manifest.PurposeCode,
		DecisionDate:                      payload.DecisionDate,
		DecisionAsOf:                      payload.DecisionAsOf,
		ResearchSystemAsOf:                payload.ResearchSystemAsOf,
		HistoryStartDate:                  payload.HistoryStartDate,
		OutcomeEndDate:                    payload.OutcomeEndDate,
		FeatureAdjustmentBasis:            string(payload.FeatureAdjustmentBasis),
		FeatureAdjustmentReferenceDate:    payload.DecisionDate,
		FeatureAdjustmentAlgorithmVersion: featureAlgorithm,
		OutcomeAdjustmentBasis:            string(payload.OutcomeAdjustmentBasis),
		OutcomeAdjustmentReferenceDate:    payload.OutcomeEndDate,
		OutcomeAdjustmentAlgorithmVersion: outcomeAlgorithm,
		TradingCalendarRef:                payload.TradingCalendarRef,
		FeatureTradingDates:               append([]string(nil), payload.FeatureTradingDates...),
		OutcomeTradingDates:               append([]string(nil), payload.OutcomeTradingDates...),
		UniverseKind:                      quantcontract.ResearchUniverseKind(payload.UniverseKind),
		UniverseComplete:                  payload.UniverseComplete,
		ExpectedMemberCount:               payload.ExpectedMemberCount,
		QualityStatus:                     string(payload.QualityStatus),
		Warnings:                          append([]string(nil), payload.Warnings...),
		Securities:                        make([]quantcontract.ResearchSecurityPanel, len(payload.Securities)),
	}
	for index, security := range payload.Securities {
		member := security.Membership
		panel := quantcontract.ResearchSecurityPanel{
			Membership: quantcontract.ResearchUniverseMembership{
				SecurityID: member.SecurityID, Symbol: member.Symbol, Name: member.Name,
				StatusOnDecision: member.StatusOnDecision, SourceRef: member.SourceRef,
				QualityStatus: string(member.QualityStatus),
			},
			OutcomeBaseClose:                      cloneStringPointer(security.OutcomeBaseClose),
			OutcomeBaseTradeDate:                  security.OutcomeBaseTradeDate,
			OutcomeBaseAdjustmentBasis:            string(security.OutcomeBaseAdjustmentBasis),
			OutcomeBaseSourceRef:                  security.OutcomeBaseSourceRef,
			OutcomeBaseQualityStatus:              string(security.OutcomeBaseQualityStatus),
			OutcomeBaseEvidence:                   mapCrossSectionalDecimalEvidence(security.OutcomeBaseEvidence),
			OutcomeBaseAdjustmentAlgorithmVersion: security.OutcomeBaseAdjustmentAlgorithmVersion,
			FeatureBars:                           mapCrossSectionalDailyBars(security.FeatureBars),
			OutcomeBars:                           mapCrossSectionalDailyBars(security.OutcomeBars),
			QualityStatus:                         string(security.QualityStatus),
			MissingReasons:                        append([]string(nil), security.MissingReasons...),
		}
		if string(payload.OutcomeAdjustmentBasis) == "none" {
			panel.OutcomeBaseAdjustmentAlgorithmVersion = ""
		}
		result.Securities[index] = panel
	}
	return result, nil
}

// CreateResearchDataSnapshotBatch 将 Quant 多决策日请求交给 Data 一次性冻结和授权。
func (a *quantResearchDataSnapshotAdapter) CreateResearchDataSnapshotBatch(
	ctx context.Context, request quantcontract.ResearchDataSnapshotBatchRequest,
) (quantcontract.ResearchDataSnapshotBatchReferences, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantcontract.ResearchDataSnapshotBatchReferences{}, errors.New("Quant research-data batch creator unavailable")
	}
	batchPort, ok := a.data.(quantResearchDataSnapshotBatchPort)
	if !ok {
		return quantcontract.ResearchDataSnapshotBatchReferences{}, errors.New("Data cross-sectional batch creator unavailable")
	}
	if err := request.Validate(); err != nil {
		return quantcontract.ResearchDataSnapshotBatchReferences{}, err
	}
	first := request.Requests[0]
	if first.Universe.Kind != quantcontract.ResearchUniverseExplicitSymbols {
		return quantcontract.ResearchDataSnapshotBatchReferences{}, errors.New("Data cross-sectional batch creator currently supports explicit_symbols only")
	}
	featureBasis, err := crossSectionalAdjustmentBasis(first.FeatureAdjustmentBasis)
	if err != nil {
		return quantcontract.ResearchDataSnapshotBatchReferences{}, err
	}
	outcomeBasis, err := crossSectionalAdjustmentBasis(first.OutcomeAdjustmentBasis)
	if err != nil {
		return quantcontract.ResearchDataSnapshotBatchReferences{}, err
	}
	dataRequest := marketdatacontract.CrossSectionalResearchBatchCreateRequest{
		Symbols:                append([]string(nil), first.Universe.Symbols...),
		HistoryStartDate:       first.HistoryStartDate,
		RequiredFields:         append([]string(nil), first.RequiredFields...),
		AllowedProviderCodes:   append([]string(nil), first.AllowedProviderCodes...),
		ResearchSystemAsOf:     first.ResearchSystemAsOf.UTC(),
		FeatureAdjustmentBasis: featureBasis,
		OutcomeAdjustmentBasis: outcomeBasis,
		Decisions:              make([]marketdatacontract.CrossSectionalResearchBatchDecision, 0, len(request.Requests)),
	}
	for _, item := range request.Requests {
		dataRequest.Decisions = append(dataRequest.Decisions, marketdatacontract.CrossSectionalResearchBatchDecision{
			DecisionDate: item.DecisionDate, DecisionAsOf: item.DecisionAsOf.UTC(),
			ForwardReturnTradingDays: item.ForwardReturnTradingDays,
		})
	}
	refs, err := batchPort.CreateCrossSectionalResearchBatchSnapshot(ctx, dataRequest, quantcontract.ResearchDataPurposeCode)
	if err != nil {
		return quantcontract.ResearchDataSnapshotBatchReferences{}, fmt.Errorf("Data CreateCrossSectionalResearchBatchSnapshot: %w", err)
	}
	result := quantcontract.ResearchDataSnapshotBatchReferences{
		BatchSnapshotRef: refs.SnapshotRef, AuthorizationRef: refs.AuthorizationRef,
	}
	if err := result.Validate(); err != nil {
		return quantcontract.ResearchDataSnapshotBatchReferences{}, fmt.Errorf("Data returned invalid cross-sectional batch references: %w", err)
	}
	return result, nil
}

// ReadAuthorizedResearchDataSnapshotBatch 通过一次父级授权读取返回完整批次。
func (a *quantResearchDataSnapshotAdapter) ReadAuthorizedResearchDataSnapshotBatch(
	ctx context.Context, request quantcontract.ResearchDataSnapshotBatchReadRequest,
) (quantcontract.ResearchDataSnapshotBatch, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantcontract.ResearchDataSnapshotBatch{}, errors.New("Quant research-data batch reader unavailable")
	}
	batchPort, ok := a.data.(quantResearchDataSnapshotBatchPort)
	if !ok {
		return quantcontract.ResearchDataSnapshotBatch{}, errors.New("Data cross-sectional batch reader unavailable")
	}
	if err := request.Validate(); err != nil {
		return quantcontract.ResearchDataSnapshotBatch{}, err
	}
	batch, err := batchPort.ReadAuthorizedCrossSectionalResearchBatchSnapshot(
		ctx, request.BatchSnapshotRef, request.AuthorizationRef, request.PurposeCode,
	)
	if err != nil {
		return quantcontract.ResearchDataSnapshotBatch{}, fmt.Errorf("Data ReadAuthorizedCrossSectionalResearchBatchSnapshot: %w", err)
	}
	if err := batch.Verify(); err != nil {
		return quantcontract.ResearchDataSnapshotBatch{}, fmt.Errorf("Data returned invalid cross-sectional batch: %w", err)
	}
	if batch.Payload.PayloadKind != quantcontract.ResearchDataSnapshotBatchPayloadKind ||
		batch.Payload.PurposeCode != request.PurposeCode {
		return quantcontract.ResearchDataSnapshotBatch{}, errors.New("Data cross-sectional batch identity mismatch")
	}
	result := quantcontract.ResearchDataSnapshotBatch{
		BatchSnapshotRef:      batch.SnapshotRef,
		ManifestSchemaVersion: marketdatacontract.CrossSectionalResearchBatchManifestSchemaVersion,
		PayloadSchemaVersion:  batch.Payload.SchemaVersion,
		PayloadKind:           batch.Payload.PayloadKind,
		CallerRef:             batch.Payload.CallerRef, PurposeCode: batch.Payload.PurposeCode,
		ResearchSystemAsOf: batch.Payload.ResearchSystemAsOf,
		Snapshots:          make([]quantcontract.ResearchDataSnapshot, len(batch.Payload.Snapshots)),
		QualityStatus:      string(batch.Payload.QualityStatus),
		Warnings:           append([]string(nil), batch.Payload.Warnings...),
	}
	for index, child := range batch.Payload.Snapshots {
		mapped, mapErr := mapCrossSectionalResearchSnapshot(child)
		if mapErr != nil {
			return quantcontract.ResearchDataSnapshotBatch{}, fmt.Errorf("map Data batch child %d: %w", index, mapErr)
		}
		result.Snapshots[index] = mapped
	}
	if len(result.Snapshots) < 2 || result.BatchSnapshotRef == "" ||
		result.ManifestSchemaVersion != quantcontract.ResearchDataSnapshotBatchManifestSchemaVersion ||
		result.PayloadSchemaVersion != quantcontract.ResearchDataSnapshotBatchPayloadSchemaVersion ||
		result.PayloadKind != quantcontract.ResearchDataSnapshotBatchPayloadKind {
		return quantcontract.ResearchDataSnapshotBatch{}, errors.New("Data returned invalid cross-sectional batch shape")
	}
	previousDate, calendarRef := "", ""
	for index, child := range result.Snapshots {
		if child.CallerRef != result.CallerRef || child.PurposeCode != result.PurposeCode ||
			child.ResearchSystemAsOf != result.ResearchSystemAsOf ||
			child.SnapshotRef == "" || child.SnapshotRef == result.BatchSnapshotRef ||
			(previousDate != "" && child.DecisionDate <= previousDate) {
			return quantcontract.ResearchDataSnapshotBatch{}, fmt.Errorf("Data batch child %d does not match parent identity or date order", index)
		}
		if calendarRef == "" {
			calendarRef = child.TradingCalendarRef
		} else if child.TradingCalendarRef != calendarRef {
			return quantcontract.ResearchDataSnapshotBatch{}, errors.New("Data batch children mix trading calendar versions")
		}
		previousDate = child.DecisionDate
	}
	return result, nil
}


// mapCrossSectionalResearchSnapshot 将已验证的 Data 子快照转换为 Quant DTO。
func mapCrossSectionalResearchSnapshot(snapshot marketdatacontract.CrossSectionalResearchSnapshot) (quantcontract.ResearchDataSnapshot, error) {
	if err := snapshot.Verify(); err != nil {
		return quantcontract.ResearchDataSnapshot{}, err
	}
	manifest, payload := snapshot.Manifest, snapshot.Payload
	if payload.PayloadKind != quantcontract.ResearchDataSnapshotPayloadKind {
		return quantcontract.ResearchDataSnapshot{}, errors.New("Data cross-sectional Snapshot payload kind mismatch")
	}
	featureAlgorithm := payload.FeatureAdjustmentAlgorithmVersion
	if string(payload.FeatureAdjustmentBasis) == "none" {
		featureAlgorithm = ""
	}
	outcomeAlgorithm := payload.OutcomeAdjustmentAlgorithmVersion
	if string(payload.OutcomeAdjustmentBasis) == "none" {
		outcomeAlgorithm = ""
	}
	result := quantcontract.ResearchDataSnapshot{
		SnapshotRef:                       manifest.SnapshotRef,
		ManifestSchemaVersion:             manifest.SchemaVersion,
		PayloadSchemaVersion:              payload.SchemaVersion,
		PayloadKind:                       payload.PayloadKind,
		CallerRef:                         manifest.CallerRef,
		PurposeCode:                       manifest.PurposeCode,
		DecisionDate:                      payload.DecisionDate,
		DecisionAsOf:                      payload.DecisionAsOf,
		ResearchSystemAsOf:                payload.ResearchSystemAsOf,
		HistoryStartDate:                  payload.HistoryStartDate,
		OutcomeEndDate:                    payload.OutcomeEndDate,
		FeatureAdjustmentBasis:            string(payload.FeatureAdjustmentBasis),
		FeatureAdjustmentReferenceDate:    payload.DecisionDate,
		FeatureAdjustmentAlgorithmVersion: featureAlgorithm,
		OutcomeAdjustmentBasis:            string(payload.OutcomeAdjustmentBasis),
		OutcomeAdjustmentReferenceDate:    payload.OutcomeEndDate,
		OutcomeAdjustmentAlgorithmVersion: outcomeAlgorithm,
		TradingCalendarRef:                payload.TradingCalendarRef,
		FeatureTradingDates:               append([]string(nil), payload.FeatureTradingDates...),
		OutcomeTradingDates:               append([]string(nil), payload.OutcomeTradingDates...),
		UniverseKind:                      quantcontract.ResearchUniverseKind(payload.UniverseKind),
		UniverseComplete:                  payload.UniverseComplete,
		ExpectedMemberCount:               payload.ExpectedMemberCount,
		QualityStatus:                     string(payload.QualityStatus),
		Warnings:                          append([]string(nil), payload.Warnings...),
		Securities:                        make([]quantcontract.ResearchSecurityPanel, len(payload.Securities)),
	}
	for index, security := range payload.Securities {
		member := security.Membership
		panel := quantcontract.ResearchSecurityPanel{
			Membership: quantcontract.ResearchUniverseMembership{
				SecurityID: member.SecurityID, Symbol: member.Symbol, Name: member.Name,
				StatusOnDecision: member.StatusOnDecision, SourceRef: member.SourceRef,
				QualityStatus: string(member.QualityStatus),
			},
			OutcomeBaseClose:                      cloneStringPointer(security.OutcomeBaseClose),
			OutcomeBaseTradeDate:                  security.OutcomeBaseTradeDate,
			OutcomeBaseAdjustmentBasis:            string(security.OutcomeBaseAdjustmentBasis),
			OutcomeBaseSourceRef:                  security.OutcomeBaseSourceRef,
			OutcomeBaseQualityStatus:              string(security.OutcomeBaseQualityStatus),
			OutcomeBaseEvidence:                   mapCrossSectionalDecimalEvidence(security.OutcomeBaseEvidence),
			OutcomeBaseAdjustmentAlgorithmVersion: security.OutcomeBaseAdjustmentAlgorithmVersion,
			FeatureBars:                           mapCrossSectionalDailyBars(security.FeatureBars),
			OutcomeBars:                           mapCrossSectionalDailyBars(security.OutcomeBars),
			QualityStatus:                         string(security.QualityStatus),
			MissingReasons:                        append([]string(nil), security.MissingReasons...),
		}
		if string(payload.OutcomeAdjustmentBasis) == "none" {
			panel.OutcomeBaseAdjustmentAlgorithmVersion = ""
		}
		result.Securities[index] = panel
	}
	return result, nil
}

func crossSectionalAdjustmentBasis(value string) (marketdatacontract.AdjustmentBasis, error) {
	switch value {
	case "none", "forward_adjusted", "backward_adjusted":
		return marketdatacontract.AdjustmentBasis(value), nil
	default:
		return "", fmt.Errorf("Data DailyBarsV2 does not support adjustment basis %q", value)
	}
}

func mapCrossSectionalDailyBars(bars []marketdatacontract.CrossSectionalResearchBar) []quantcontract.ResearchDailyBar {
	result := make([]quantcontract.ResearchDailyBar, len(bars))
	for index, bar := range bars {
		// 无复权数据在 Quant 契约中用空版本表示，Data 内部的 none 仅用于明确区分口径。
		algorithmVersion := bar.AdjustmentAlgorithmVersion
		if string(bar.AdjustmentBasis) == "none" {
			algorithmVersion = ""
		}
		result[index] = quantcontract.ResearchDailyBar{
			TradeDate:                  bar.TradeDate,
			Open:                       cloneStringPointer(bar.Open),
			High:                       cloneStringPointer(bar.High),
			Low:                        cloneStringPointer(bar.Low),
			Close:                      cloneStringPointer(bar.Close),
			Volume:                     cloneStringPointer(bar.Volume),
			Amount:                     cloneStringPointer(bar.Amount),
			AdjustmentBasis:            string(bar.AdjustmentBasis),
			AdjustmentAlgorithmVersion: algorithmVersion,
			TradingStatus:              bar.TradingStatus,
			SourceRef:                  bar.SourceRef,
			ProviderCode:               bar.ProviderCode,
			QualityStatus:              string(bar.QualityStatus),
			QualityReasons:             append([]string(nil), bar.QualityReasons...),
			OpenEvidence:               mapCrossSectionalDecimalEvidence(bar.OpenEvidence),
			HighEvidence:               mapCrossSectionalDecimalEvidence(bar.HighEvidence),
			LowEvidence:                mapCrossSectionalDecimalEvidence(bar.LowEvidence),
			CloseEvidence:              mapCrossSectionalDecimalEvidence(bar.CloseEvidence),
			VolumeEvidence:             mapCrossSectionalDecimalEvidence(bar.VolumeEvidence),
			AmountEvidence:             mapCrossSectionalDecimalEvidence(bar.AmountEvidence),
		}
	}
	return result
}

func mapCrossSectionalDecimalEvidence(value *marketdatacontract.CrossSectionalResearchDecimalEvidence) *quantcontract.ResearchDecimalEvidence {
	if value == nil {
		return nil
	}
	return &quantcontract.ResearchDecimalEvidence{
		EvidenceKind:         value.EvidenceKind,
		SourceToken:          value.SourceToken,
		SourceFractionDigits: cloneIntPointer(value.SourceFractionDigits),
		ProtocolScale:        cloneIntPointer(value.ProtocolScale),
		UnitConversionFactor: value.UnitConversionFactor,
	}
}

func cloneIntPointer(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

var _ quantcontract.ResearchDataSnapshotCreator = (*quantResearchDataSnapshotAdapter)(nil)
var _ quantcontract.ResearchDataSnapshotReader = (*quantResearchDataSnapshotAdapter)(nil)

var _ quantcontract.ResearchDataSnapshotBatchCreator = (*quantResearchDataSnapshotAdapter)(nil)
var _ quantcontract.ResearchDataSnapshotBatchReader = (*quantResearchDataSnapshotAdapter)(nil)
