package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

type quantDailyBarsBacktestDataPort interface {
	CreateDailyBarsBacktestSnapshot(context.Context, marketdatacontract.DailyBarsQuery, string) (marketdatacontract.DailyBarsBacktestSnapshotReferences, error)
	ReadAuthorizedDailyBarsBacktestSnapshot(context.Context, string, string, string) (marketdatacontract.DailyBarsBacktestSnapshot, error)
}

type quantDailyBarsBacktestAdapter struct {
	data quantDailyBarsBacktestDataPort
}

func newQuantDailyBarsBacktestAdapter(data quantDailyBarsBacktestDataPort) (*quantDailyBarsBacktestAdapter, error) {
	if data == nil {
		return nil, errors.New("Quant backtest Data adapter requires Market Data module")
	}
	return &quantDailyBarsBacktestAdapter{data: data}, nil
}

// CreateDailyBarsBacktestSnapshot 将 Run 的 PIT 查询交给 Data，Server 不读取 Provider 或拼接行情。
func (a *quantDailyBarsBacktestAdapter) CreateDailyBarsBacktestSnapshot(ctx context.Context, request quantcontract.SnapshotCreateRequest) (quantcontract.SnapshotReferences, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantcontract.SnapshotReferences{}, errors.New("Quant backtest Snapshot creator unavailable")
	}
	cutoff := request.SystemAsOf.UTC()
	refs, err := a.data.CreateDailyBarsBacktestSnapshot(ctx, marketdatacontract.DailyBarsQuery{
		Symbol: request.Symbol, StartDate: request.StartDate, EndDate: request.EndDate, Limit: request.Limit,
		AdjustmentBasis: marketdatacontract.AdjustmentNone, SystemObservedAtCutoff: &cutoff,
		AllowedProviderCodes: append([]string(nil), request.AllowedProviderCodes...),
	}, "quant_analysis")
	if err != nil {
		return quantcontract.SnapshotReferences{}, fmt.Errorf("Data CreateDailyBarsBacktestSnapshot: %w", err)
	}
	return quantcontract.SnapshotReferences{SnapshotRef: refs.SnapshotRef, AuthorizationRef: refs.AuthorizationRef}, nil
}

// ReadAuthorizedDailyBarsBacktestSnapshot 只做契约映射；数据真实性和指纹由 Data Snapshot.Verify 负责。
func (a *quantDailyBarsBacktestAdapter) ReadAuthorizedDailyBarsBacktestSnapshot(ctx context.Context, snapshotRef, authorizationRef, purpose string) (quantcontract.DailyBarsBacktestSnapshot, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, errors.New("Quant backtest Snapshot reader unavailable")
	}
	s, err := a.data.ReadAuthorizedDailyBarsBacktestSnapshot(ctx, snapshotRef, authorizationRef, purpose)
	if err != nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, fmt.Errorf("Data ReadAuthorizedDailyBarsBacktestSnapshot: %w", err)
	}
	if err = s.Verify(); err != nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, fmt.Errorf("Data returned invalid backtest Snapshot: %w", err)
	}
	m := s.Manifest
	if m.SnapshotRef != snapshotRef || m.PurposeCode != purpose {
		return quantcontract.DailyBarsBacktestSnapshot{}, errors.New("Data backtest Snapshot identity mismatch")
	}
	payloadJSON, err := json.Marshal(s.Payload)
	if err != nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, err
	}
	var payload quantcontract.DailyBarsBacktestPayload
	if err := json.Unmarshal(payloadJSON, &payload); err != nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, fmt.Errorf("decode Data backtest Payload contract: %w", err)
	}
	if payload.SchemaVersion != quantcontract.DailyBarsBacktestPayloadSchemaVersion ||
		payload.PayloadKind != quantcontract.DailyBarsBacktestPayloadKind {
		return quantcontract.DailyBarsBacktestSnapshot{}, errors.New("Data backtest Payload schema identity mismatch")
	}
	sources := make([]quantcontract.DailyBarsBacktestSource, len(m.Sources))
	for i, v := range m.Sources {
		var version *string
		if v.SourceVersion != nil {
			x := *v.SourceVersion
			version = &x
		}
		sources[i] = quantcontract.DailyBarsBacktestSource{SourceRef: v.SourceRef, SourceVersion: version, ProviderInterfaceVersion: v.ProviderInterfaceVersion}
	}
	return quantcontract.DailyBarsBacktestSnapshot{
		SnapshotRef: m.SnapshotRef, ManifestFingerprint: m.ManifestFingerprint, ManifestSchemaVersion: m.SchemaVersion, PayloadSchemaVersion: s.Payload.SchemaVersion,
		PayloadKind: s.Payload.PayloadKind, CallerRef: m.CallerRef, PurposeCode: m.PurposeCode, Symbol: m.Symbol,
		StartDate: m.StartDate, EndDate: m.EndDate, AdjustmentBasis: string(m.AdjustmentBasis), SystemAsOf: m.SystemAsOf,
		Sources: sources, PayloadFingerprint: s.PayloadFingerprint, Payload: payload,
	}, nil
}

var _ quantcontract.DailyBarsBacktestSnapshotCreator = (*quantDailyBarsBacktestAdapter)(nil)
var _ quantcontract.DailyBarsBacktestSnapshotReader = (*quantDailyBarsBacktestAdapter)(nil)
