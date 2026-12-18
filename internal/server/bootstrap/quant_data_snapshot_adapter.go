package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"sort"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

// quantDataSnapshotPort is the narrow Data-owned Snapshot boundary consumed by Quant.
// The concrete Server dependency is marketdata/bootstrap.Module.
type quantDataSnapshotPort interface {
	CreateDailyBarsCloseSeriesSnapshot(context.Context, marketdatacontract.DailyBarsQuery, string) (marketdatacontract.DailyBarsCloseSeriesSnapshotReferences, error)
	ReadAuthorizedDailyBarsCloseSeriesSnapshot(context.Context, string, string, string) (marketdatacontract.DailyBarsCloseSeriesSnapshot, error)
}

type quantDataSnapshotAdapter struct {
	data quantDataSnapshotPort
}

func newQuantDataSnapshotAdapter(data quantDataSnapshotPort) (*quantDataSnapshotAdapter, error) {
	if data == nil {
		return nil, errors.New("Quant Data Snapshot adapter requires the Data Module")
	}
	return &quantDataSnapshotAdapter{data: data}, nil
}

func (adapter *quantDataSnapshotAdapter) CreateDailyBarsCloseSeriesSnapshot(
	ctx context.Context,
	request quantcontract.SnapshotCreateRequest,
) (quantcontract.SnapshotReferences, error) {
	if adapter == nil || adapter.data == nil || ctx == nil {
		return quantcontract.SnapshotReferences{}, errors.New("Quant Data Snapshot creator is unavailable")
	}
	cutoff := request.SystemAsOf.UTC()
	refs, err := adapter.data.CreateDailyBarsCloseSeriesSnapshot(ctx, marketdatacontract.DailyBarsQuery{
		Symbol: request.Symbol, StartDate: request.StartDate, EndDate: request.EndDate,
		Limit: request.Limit, AdjustmentBasis: marketdatacontract.AdjustmentNone,
		SystemObservedAtCutoff: &cutoff,
		AllowedProviderCodes:   append([]string(nil), request.AllowedProviderCodes...),
	}, quantcontract.SMA20PurposeCode)
	if err != nil {
		return quantcontract.SnapshotReferences{}, fmt.Errorf("Data CreateDailyBarsCloseSeriesSnapshot: %w", err)
	}
	return quantcontract.SnapshotReferences{
		SnapshotRef: refs.SnapshotRef, AuthorizationRef: refs.AuthorizationRef,
	}, nil
}

func (adapter *quantDataSnapshotAdapter) ReadAuthorizedCloseSeriesSnapshot(
	ctx context.Context,
	snapshotRef, authorizationRef, purposeCode string,
) (quantcontract.CloseSeriesSnapshot, error) {
	if adapter == nil || adapter.data == nil || ctx == nil {
		return quantcontract.CloseSeriesSnapshot{}, errors.New("Quant Data Snapshot reader is unavailable")
	}
	snapshot, err := adapter.data.ReadAuthorizedDailyBarsCloseSeriesSnapshot(
		ctx, snapshotRef, authorizationRef, purposeCode,
	)
	if err != nil {
		return quantcontract.CloseSeriesSnapshot{}, fmt.Errorf("Data ReadAuthorizedDailyBarsCloseSeriesSnapshot: %w", err)
	}
	if err := snapshot.Verify(); err != nil {
		return quantcontract.CloseSeriesSnapshot{}, fmt.Errorf("Data returned an invalid close-series Snapshot: %w", err)
	}
	manifest := snapshot.Manifest
	payload := snapshot.Payload
	if manifest.SnapshotRef != snapshotRef || manifest.PurposeCode != purposeCode {
		return quantcontract.CloseSeriesSnapshot{}, errors.New("Data authorized Snapshot identity does not match the requested reference and purpose")
	}
	sources := make([]quantcontract.CloseSeriesSource, len(manifest.Sources))
	for index, source := range manifest.Sources {
		var sourceVersion *string
		if source.SourceVersion != nil {
			value := *source.SourceVersion
			sourceVersion = &value
		}
		sources[index] = quantcontract.CloseSeriesSource{
			SourceRef: source.SourceRef, SourceVersion: sourceVersion,
			ProviderInterfaceVersion: source.ProviderInterfaceVersion,
		}
	}
	bars := make([]quantcontract.CloseSeriesBar, len(payload.Bars))
	for index, bar := range payload.Bars {
		bars[index] = quantcontract.CloseSeriesBar{
			TradeDate:        bar.TradeDate,
			Close:            bar.Close,
			ProviderTime:     valueOrEmpty(bar.ProviderTime),
			FetchedAt:        cloneStringPointer(bar.FetchedAt),
			NormalizedAt:     cloneStringPointer(bar.NormalizedAt),
			RecordedAt:       cloneStringPointer(bar.RecordedAt),
			SystemObservedAt: cloneStringPointer(bar.SystemObservedAt),
			QualityStatus:    string(bar.QualityStatus),
		}
	}
	return quantcontract.CloseSeriesSnapshot{
		SnapshotRef:           manifest.SnapshotRef,
		ManifestSchemaVersion: manifest.SchemaVersion,
		PayloadSchemaVersion:  payload.SchemaVersion,
		PayloadKind:           payload.PayloadKind,
		CallerRef:             manifest.CallerRef,
		PurposeCode:           manifest.PurposeCode,
		Sources:               sources,
		Symbol:                manifest.Symbol,
		StartDate:             manifest.StartDate,
		EndDate:               manifest.EndDate,
		AdjustmentBasis:       string(manifest.AdjustmentBasis),
		SystemAsOf:            manifest.SystemAsOf,
		Interval:              payload.Interval,
		TradingCalendarRef:    payload.TradingCalendarRef,
		QualityStatus:         string(payload.QualityStatus),
		Coverage: quantcontract.CloseSeriesCoverageEvidence{
			CalendarQualityStatus: string(payload.CoverageEvidence.CalendarQualityStatus),
			ExpectedTradingDays:   payload.CoverageEvidence.ExpectedTradingDays,
			RequestedLimit:        payload.CoverageEvidence.RequestedLimit,
			MinimumRequiredBars:   payload.CoverageEvidence.MinimumRequiredBars,
			CoverageSufficient:    payload.CoverageEvidence.CoverageSufficient,
		},
		Bars: bars,
	}, nil
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func cloneStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

var _ quantcontract.DailyBarsCloseSeriesSnapshotCreator = (*quantDataSnapshotAdapter)(nil)
var _ quantcontract.CloseSeriesSnapshotReader = (*quantDataSnapshotAdapter)(nil)

// dailyBarsProviderCodes returns the complete Data-owned DailyBars provider inventory.
// Quant Bootstrap exposes this inventory verbatim as its ResourcePolicy values; there is
// no Quant-side allowlist to merge or filter, so any provider enabled in Data is consumable.
func dailyBarsProviderCodes(dataModule *marketdatabootstrap.Module) []string {
	if dataModule == nil {
		return nil
	}
	providers := append([]string(nil), dataModule.ProviderSummary().DailyBars...)
	sort.Strings(providers)
	return providers
}
