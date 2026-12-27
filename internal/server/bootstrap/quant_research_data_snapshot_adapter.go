package bootstrap

import (
	"context"
	"errors"
	"fmt"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	quantresearchdata "example.com/stock-analysis-flow/internal/quant/researchdata"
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
	ctx context.Context, request quantresearchdata.ResearchDataSnapshotRequest,
) (quantresearchdata.ResearchDataSnapshotReferences, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantresearchdata.ResearchDataSnapshotReferences{}, errors.New("Quant research-data Snapshot creator unavailable")
	}
	if err := request.Validate(); err != nil {
		return quantresearchdata.ResearchDataSnapshotReferences{}, err
	}
	if request.Universe.Kind != quantresearchdata.ResearchUniverseExplicitSymbols {
		return quantresearchdata.ResearchDataSnapshotReferences{}, errors.New("Data cross-sectional creator currently supports explicit_symbols only")
	}
	featureBasis, err := crossSectionalAdjustmentBasis(request.FeatureAdjustmentBasis)
	if err != nil {
		return quantresearchdata.ResearchDataSnapshotReferences{}, err
	}
	outcomeBasis, err := crossSectionalAdjustmentBasis(request.OutcomeAdjustmentBasis)
	if err != nil {
		return quantresearchdata.ResearchDataSnapshotReferences{}, err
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
	}, quantresearchdata.ResearchDataPurposeCode)
	if err != nil {
		return quantresearchdata.ResearchDataSnapshotReferences{}, fmt.Errorf("Data CreateCrossSectionalResearchSnapshot: %w", err)
	}
	result := quantresearchdata.ResearchDataSnapshotReferences{
		SnapshotRef: refs.SnapshotRef, AuthorizationRef: refs.AuthorizationRef,
	}
	if err := result.Validate(); err != nil {
		return quantresearchdata.ResearchDataSnapshotReferences{}, fmt.Errorf("Data returned invalid cross-sectional references: %w", err)
	}
	return result, nil
}

// ReadAuthorizedResearchDataSnapshot 只做 Data-to-Quant DTO 映射；授权与指纹由 Data 负责并在边界再次复核。
func (a *quantResearchDataSnapshotAdapter) ReadAuthorizedResearchDataSnapshot(
	ctx context.Context, request quantresearchdata.ResearchDataSnapshotReadRequest,
) (quantresearchdata.ResearchDataSnapshot, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantresearchdata.ResearchDataSnapshot{}, errors.New("Quant research-data Snapshot reader unavailable")
	}
	if err := request.Validate(); err != nil {
		return quantresearchdata.ResearchDataSnapshot{}, err
	}
	snapshot, err := a.data.ReadAuthorizedCrossSectionalResearchSnapshot(
		ctx, request.SnapshotRef, request.AuthorizationRef, request.PurposeCode,
	)
	if err != nil {
		return quantresearchdata.ResearchDataSnapshot{}, fmt.Errorf("Data ReadAuthorizedCrossSectionalResearchSnapshot: %w", err)
	}
	if err := snapshot.Verify(); err != nil {
		return quantresearchdata.ResearchDataSnapshot{}, fmt.Errorf("Data returned invalid cross-sectional Snapshot: %w", err)
	}
	manifest, payload := snapshot.Manifest, snapshot.Payload
	if manifest.SnapshotRef != request.SnapshotRef || manifest.PurposeCode != request.PurposeCode ||
		payload.PayloadKind != quantresearchdata.ResearchDataSnapshotPayloadKind {
		return quantresearchdata.ResearchDataSnapshot{}, errors.New("Data cross-sectional Snapshot identity mismatch")
	}
	featureAlgorithm := payload.FeatureAdjustmentAlgorithmVersion
	if string(payload.FeatureAdjustmentBasis) == "none" {
		featureAlgorithm = ""
	}
	outcomeAlgorithm := payload.OutcomeAdjustmentAlgorithmVersion
	if string(payload.OutcomeAdjustmentBasis) == "none" {
		outcomeAlgorithm = ""
	}
	result := quantresearchdata.ResearchDataSnapshot{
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
		UniverseKind:                      quantresearchdata.ResearchUniverseKind(payload.UniverseKind),
		UniverseComplete:                  payload.UniverseComplete,
		ExpectedMemberCount:               payload.ExpectedMemberCount,
		QualityStatus:                     string(payload.QualityStatus),
		Warnings:                          append([]string(nil), payload.Warnings...),
		Securities:                        make([]quantresearchdata.ResearchSecurityPanel, len(payload.Securities)),
	}
	for index, security := range payload.Securities {
		member := security.Membership
		panel := quantresearchdata.ResearchSecurityPanel{
			Membership: quantresearchdata.ResearchUniverseMembership{
				SecurityID:       member.SecurityID, Symbol: member.Symbol, Name: member.Name,
				StatusOnDecision: member.StatusOnDecision, SourceRef: member.SourceRef,
				QualityStatus:    string(member.QualityStatus),
			},
			OutcomeBaseClose:                      cloneStringPointer(security.OutcomeBaseClose),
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

func mapCrossSectionalDailyBars(bars []marketdatacontract.CrossSectionalResearchBar) []quantresearchdata.ResearchDailyBar {
	result := make([]quantresearchdata.ResearchDailyBar, len(bars))
	for index, bar := range bars {
		algorithmVersion := bar.AdjustmentAlgorithmVersion
		if string(bar.AdjustmentBasis) == "none" {
			algorithmVersion = ""
		}
		result[index] = quantresearchdata.ResearchDailyBar{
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

func mapCrossSectionalDecimalEvidence(value *marketdatacontract.CrossSectionalResearchDecimalEvidence) *quantresearchdata.ResearchDecimalEvidence {
	if value == nil {
		return nil
	}
	return &quantresearchdata.ResearchDecimalEvidence{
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

var _ quantresearchdata.ResearchDataSnapshotCreator = (*quantResearchDataSnapshotAdapter)(nil)
var _ quantresearchdata.ResearchDataSnapshotReader = (*quantResearchDataSnapshotAdapter)(nil)
