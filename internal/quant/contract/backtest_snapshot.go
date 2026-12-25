package contract

import (
	"context"
	"encoding/json"
)

// DailyBarsBacktestSnapshot 是 Quant 消费的完整日线输入契约。
// Payload 保留 Data 已验证并按 Schema 版本化的完整 OHLCV/成交额 JSON，不在 Server 侧重算或改写数值。
type DailyBarsBacktestSnapshot struct {
	SnapshotRef           string
	ManifestSchemaVersion string
	PayloadSchemaVersion  string
	PayloadKind           string
	CallerRef             string
	PurposeCode           string
	Symbol                string
	StartDate             string
	EndDate               string
	AdjustmentBasis       string
	SystemAsOf            string
	Sources               []DailyBarsBacktestSource
	PayloadFingerprint    string
	Payload               json.RawMessage
}

type DailyBarsBacktestSource struct {
	SourceRef                string
	SourceVersion            *string
	ProviderInterfaceVersion string
}

// DailyBarsBacktestSnapshotCreator 由 Root Server 的 Data Adapter 实现。
type DailyBarsBacktestSnapshotCreator interface {
	CreateDailyBarsBacktestSnapshot(context.Context, SnapshotCreateRequest) (SnapshotReferences, error)
}

// DailyBarsBacktestSnapshotReader 只能通过 Data 授权读取完整回测输入。
type DailyBarsBacktestSnapshotReader interface {
	ReadAuthorizedDailyBarsBacktestSnapshot(context.Context, string, string, string) (DailyBarsBacktestSnapshot, error)
}
