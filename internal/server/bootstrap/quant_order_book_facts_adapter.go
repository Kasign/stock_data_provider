package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"time"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

// quantOrderBookFactsPort 是 Data 侧盘口事实快照的窄边界。
// 生产实现是 marketdata/bootstrap.Module；此处只依赖不可变快照的创建与授权读取。
type quantOrderBookFactsPort interface {
	CreateOrderBookFactsSnapshot(
		context.Context, string, time.Time, string,
	) (marketdatacontract.OrderBookFactsSnapshotReferences, error)
	ReadAuthorizedOrderBookFactsSnapshot(
		context.Context, string, string, string,
	) (marketdatacontract.OrderBookFactsSnapshot, error)
}

// quantOrderBookFactsAdapter 把 Data 的授权盘口快照转换为 Quant 的消费 DTO。
// 两侧类型刻意不同名：任一侧变更都必须显式落到这里，不能靠类型别名静默传播。
type quantOrderBookFactsAdapter struct {
	data quantOrderBookFactsPort
}

func newQuantOrderBookFactsAdapter(data quantOrderBookFactsPort) (*quantOrderBookFactsAdapter, error) {
	if data == nil {
		return nil, errors.New("Quant order-book facts adapter requires the Data Module")
	}
	return &quantOrderBookFactsAdapter{data: data}, nil
}

type quantOrderBookFactsPreparationPort interface {
	PersistOrderBookFactsSnapshot(context.Context, string, time.Time, string) (string, error)
}

// PrepareOrderBookFacts 在 SystemAsOf 已冻结后采集盘口，不提前签发授权。
// Stage Creator 只会复用来源 ObservedAt 不晚于 Run cutoff 的记录，并保留真实采集时间。
func (adapter *quantOrderBookFactsAdapter) PrepareOrderBookFacts(ctx context.Context, symbol string) error {
	if adapter == nil || adapter.data == nil || ctx == nil {
		return errors.New("Quant order-book facts preparer is unavailable")
	}
	preparer, ok := adapter.data.(quantOrderBookFactsPreparationPort)
	if !ok {
		return errors.New("Data order-book facts pre-run preparation is unavailable")
	}
	if _, err := preparer.PersistOrderBookFactsSnapshot(ctx, symbol, time.Time{}, quantcontract.RiskPurposeCode); err != nil {
		return fmt.Errorf("Data PersistOrderBookFactsSnapshot: %w", err)
	}
	return nil
}

func (adapter *quantOrderBookFactsAdapter) CreateOrderBookFactsSnapshot(
	ctx context.Context, symbol string, systemAsOf time.Time, purpose string,
) (string, string, error) {
	if adapter == nil || adapter.data == nil || ctx == nil {
		return "", "", errors.New("Quant order-book facts creator is unavailable")
	}
	refs, err := adapter.data.CreateOrderBookFactsSnapshot(ctx, symbol, systemAsOf.UTC(), purpose)
	if err != nil {
		return "", "", fmt.Errorf("Data CreateOrderBookFactsSnapshot: %w", err)
	}
	if err := validateQuantFactsSnapshotReferences(refs.SnapshotRef, refs.AuthorizationRef, "order-book facts"); err != nil {
		return "", "", err
	}
	return refs.SnapshotRef, refs.AuthorizationRef, nil
}

func (adapter *quantOrderBookFactsAdapter) ReadOrderBookFactsSnapshot(
	ctx context.Context, snapshotRef, authorizationRef, purpose string,
) (quantcontract.OrderBookFactsSnapshot, error) {
	if adapter == nil || adapter.data == nil || ctx == nil {
		return quantcontract.OrderBookFactsSnapshot{}, errors.New("Quant order-book facts reader is unavailable")
	}
	snapshot, err := adapter.data.ReadAuthorizedOrderBookFactsSnapshot(ctx, snapshotRef, authorizationRef, purpose)
	if err != nil {
		return quantcontract.OrderBookFactsSnapshot{}, fmt.Errorf("Data ReadAuthorizedOrderBookFactsSnapshot: %w", err)
	}
	// Data 已复核过双指纹，这里仍独立复核一次，避免传输层替换 Payload。
	if err := verifyQuantFactsSnapshot("order-book facts", snapshot.Verify); err != nil {
		return quantcontract.OrderBookFactsSnapshot{}, err
	}
	manifest := snapshot.Manifest
	payload := snapshot.Payload
	if err := validateQuantFactsSnapshotIdentity(
		snapshotRef, purpose, manifest.SnapshotRef, manifest.PurposeCode,
		payload.PayloadKind, quantcontract.OrderBookFactsPayloadKind, "order-book facts",
	); err != nil {
		return quantcontract.OrderBookFactsSnapshot{}, err
	}
	return quantcontract.OrderBookFactsSnapshot{
		SnapshotRef:           manifest.SnapshotRef,
		AuthorizationRef:      authorizationRef,
		ManifestSchemaVersion: manifest.SchemaVersion,
		PayloadSchemaVersion:  payload.SchemaVersion,
		PayloadKind:           payload.PayloadKind,
		CallerRef:             manifest.CallerRef,
		PurposeCode:           manifest.PurposeCode,
		Symbol:                manifest.Symbol,
		ObservedAt:            payload.ObservedAt.UTC().Format(time.RFC3339Nano),
		SystemAsOf:            manifest.SystemAsOf,
		TradableVolumeShares:  payload.TradableVolumeShares,
		BidLevels:             payload.BidLevels,
		AskLevels:             payload.AskLevels,
		Source:                payload.Source,
		QualityStatus:         string(payload.QualityStatus),
	}, nil
}

var _ quantcontract.OrderBookSnapshotCreator = (*quantOrderBookFactsAdapter)(nil)
var _ quantcontract.OrderBookFactsReader = (*quantOrderBookFactsAdapter)(nil)
var _ quantcontract.OrderBookFactsPreparer = (*quantOrderBookFactsAdapter)(nil)
