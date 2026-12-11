package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

// quantLimitPoolFactsPort 是 Data 侧涨跌停事实快照的窄边界。
type quantLimitPoolFactsPort interface {
	CreateLimitPoolFactsSnapshot(
		context.Context, string, string, time.Time, string,
	) (marketdatacontract.LimitPoolFactsSnapshotReferences, error)
	ReadAuthorizedLimitPoolFactsSnapshot(
		context.Context, string, string, string,
	) (marketdatacontract.LimitPoolFactsSnapshot, error)
}

// quantLimitPoolFactsAdapter 把 Data 的授权涨跌停快照转换为 Quant 的消费 DTO。
// 两侧类型刻意不同名：任一侧变更都必须显式落到这里。
type quantLimitPoolFactsAdapter struct {
	data quantLimitPoolFactsPort
}

func newQuantLimitPoolFactsAdapter(data quantLimitPoolFactsPort) (*quantLimitPoolFactsAdapter, error) {
	if data == nil {
		return nil, errors.New("Quant limit-pool facts adapter requires the Data Module")
	}
	return &quantLimitPoolFactsAdapter{data: data}, nil
}

func (adapter *quantLimitPoolFactsAdapter) CreateLimitPoolFactsSnapshot(
	ctx context.Context, symbol, tradeDate string, systemAsOf time.Time, purpose string,
) (string, string, error) {
	if adapter == nil || adapter.data == nil || ctx == nil {
		return "", "", errors.New("Quant limit-pool facts creator is unavailable")
	}
	refs, err := adapter.data.CreateLimitPoolFactsSnapshot(ctx, symbol, tradeDate, systemAsOf.UTC(), purpose)
	if err != nil {
		return "", "", fmt.Errorf("Data CreateLimitPoolFactsSnapshot: %w", err)
	}
	if err := validateQuantFactsSnapshotReferences(refs.SnapshotRef, refs.AuthorizationRef, "limit-pool facts"); err != nil {
		return "", "", err
	}
	return refs.SnapshotRef, refs.AuthorizationRef, nil
}

func (adapter *quantLimitPoolFactsAdapter) ReadLimitPoolFactsSnapshot(
	ctx context.Context, snapshotRef, authorizationRef, purpose string,
) (quantcontract.LimitPoolFactsSnapshot, error) {
	if adapter == nil || adapter.data == nil || ctx == nil {
		return quantcontract.LimitPoolFactsSnapshot{}, errors.New("Quant limit-pool facts reader is unavailable")
	}
	snapshot, err := adapter.data.ReadAuthorizedLimitPoolFactsSnapshot(ctx, snapshotRef, authorizationRef, purpose)
	if err != nil {
		return quantcontract.LimitPoolFactsSnapshot{}, fmt.Errorf("Data ReadAuthorizedLimitPoolFactsSnapshot: %w", err)
	}
	if err := verifyQuantFactsSnapshot("limit-pool facts", snapshot.Verify); err != nil {
		return quantcontract.LimitPoolFactsSnapshot{}, err
	}
	manifest := snapshot.Manifest
	payload := snapshot.Payload
	if err := validateQuantFactsSnapshotIdentity(
		snapshotRef, purpose, manifest.SnapshotRef, manifest.PurposeCode,
		payload.PayloadKind, quantcontract.LimitPoolFactsPayloadKind, "limit-pool facts",
	); err != nil {
		return quantcontract.LimitPoolFactsSnapshot{}, err
	}
	return quantcontract.LimitPoolFactsSnapshot{
		SnapshotRef:           manifest.SnapshotRef,
		AuthorizationRef:      authorizationRef,
		ManifestSchemaVersion: manifest.SchemaVersion,
		PayloadSchemaVersion:  payload.SchemaVersion,
		PayloadKind:           payload.PayloadKind,
		CallerRef:             manifest.CallerRef,
		PurposeCode:           manifest.PurposeCode,
		Symbol:                manifest.Symbol,
		TradeDate:             manifest.TradeDate,
		ObservedAt:            payload.ObservedAt.UTC().Format(time.RFC3339Nano),
		SystemAsOf:            manifest.SystemAsOf,
		LimitStatus:           string(payload.LimitStatus),
		UpPoolTotal:           payload.UpPoolTotal,
		DownPoolTotal:         payload.DownPoolTotal,
		UpPoolComplete:        payload.UpPoolComplete,
		DownPoolComplete:      payload.DownPoolComplete,
		Source:                payload.Source,
		QualityStatus:         string(payload.QualityStatus),
	}, nil
}

var _ quantcontract.LimitPoolSnapshotCreator = (*quantLimitPoolFactsAdapter)(nil)
var _ quantcontract.LimitPoolFactsReader = (*quantLimitPoolFactsAdapter)(nil)
