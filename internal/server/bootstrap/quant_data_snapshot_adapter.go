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

// quantDataSnapshotPort 是 Quant 消费 Data 日线快照时使用的最窄接口。
//
// 这个接口只描述“创建快照”和“按授权读取快照”两件事，不暴露 Data 的 Repository、
// Provider 或内部 Service。这样 Quant 只依赖 Data 已承诺的能力，不需要知道数据如何采集和存储。
// 具体实现由 Server 组合根中的 marketdata/bootstrap.Module 提供。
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

// CreateDailyBarsCloseSeriesSnapshot 把 Quant 的请求翻译成 Data 的日线查询请求。
//
// request.SystemAsOf 是本次研究允许使用信息的业务截止时间，不是本机采集时间。
// Data 的 DailyBarsQuery 为兼容既有命名仍使用 SystemObservedAtCutoff 字段，
// 但这里传入的是 Run.SystemAsOf，Data 会据此执行历史 PIT 版本选择。
func (adapter *quantDataSnapshotAdapter) CreateDailyBarsCloseSeriesSnapshot(
	ctx context.Context,
	request quantcontract.SnapshotCreateRequest,
) (quantcontract.SnapshotReferences, error) {
	if adapter == nil || adapter.data == nil || ctx == nil {
		return quantcontract.SnapshotReferences{}, errors.New("Quant Data Snapshot creator is unavailable")
	}
	// 统一成 UTC 只改变时间的表示方式，不改变 SystemAsOf 对应的实际时刻。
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

// ReadAuthorizedCloseSeriesSnapshot 通过 Data 的授权读口取回快照，再转换为 Quant DTO。
//
// Data 负责验证授权、撤销状态、当前访问策略和快照内容；这里再次验证快照自身的
// 内容完整性及请求身份，防止错误引用或错误用途的快照进入 Quant 计算。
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
	// Manifest 来源信息单独映射，避免 Quant 只看到收盘价却不知道数据来自哪里。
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
	// Quant 计算只需要交易日、精确 Close、质量状态和审计时间。
	// Close 的原始 Decimal Evidence、归一化版本及质量原因已由 Data 的 Snapshot.Verify
	// 和 Builder 校验；这里不重复实现 Data 的证据校验，也不把审计时间当成 PIT 门槛。
	bars := make([]quantcontract.CloseSeriesBar, len(payload.Bars))
	for index, bar := range payload.Bars {
		bars[index] = quantcontract.CloseSeriesBar{
			TradeDate:        bar.TradeDate,
			Close:            bar.Close,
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
