// Package stockqa 提供问股模块当前对 Server 开放的应用入口和请求/响应类型。
//
// Server 通过本包的导出 API 组合 Data 只读能力；问股模块内部实现不跨模块暴露。
package stockqa

import (
	"context"
	"errors"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

// DailyBarsApplication 是问股使用 Data 日线的最小应用入口。
// 它只保存 Data 的只读 Port 和 Server 传入的实际复权配置，不复制数据读取逻辑。
type DailyBarsApplication struct {
	// reader 是 Data Module 暴露的只读 Port；StockQA 不持有 Repository 或数据库连接。
	reader marketdataapp.DailyBarsV2Reader
	// adjustmentBasis 来自 Server 的 Data 配置，保证问股与其他 Data 消费者使用同一复权口径。
	adjustmentBasis marketdataapp.AdjustmentBasis
}

// NewDailyBarsApplication 创建问股日线应用；启动时即检查必需依赖和复权配置。
func NewDailyBarsApplication(
	reader marketdataapp.DailyBarsV2Reader,
	adjustmentBasis marketdataapp.AdjustmentBasis,
) (*DailyBarsApplication, error) {
	if reader == nil {
		return nil, errors.New("问股日线应用缺少 Data DailyBarsV2 Reader")
	}
	switch adjustmentBasis {
	case marketdataapp.AdjustmentNone, marketdataapp.AdjustmentForward, marketdataapp.AdjustmentBackward:
	default:
		return nil, errors.New("问股日线应用收到无效的 Data 复权配置")
	}
	return &DailyBarsApplication{reader: reader, adjustmentBasis: adjustmentBasis}, nil
}

// ReadDailyBars 按已校验的问股计划读取 PIT 日线，并保留 Data 原始质量和来源证据。
// ReadDailyBars 是 StockQA 内部日线读取入口；调用方仍须先完成 PrepareQuestion。
// 此处再次通过 ReadDailyBarsV2 校验计划，避免直接调用应用对象绕过业务约束。
func (a *DailyBarsApplication) ReadDailyBars(
	ctx context.Context,
	plan QuestionPlan,
) (DailyBarsReadResult, error) {
	if a == nil || a.reader == nil {
		return DailyBarsReadResult{}, errors.New("问股日线应用未装配")
	}
	return ReadDailyBarsV2(ctx, a.reader, plan, a.adjustmentBasis)
}
