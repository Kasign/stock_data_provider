package stockqa

import (
	"context"
	"errors"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

// DailyBarsApplication 是问股使用 Data 日线的最小应用入口。
// 它只保存 Data 的只读 Port 和 Server 传入的实际复权配置，不复制数据读取逻辑。
type DailyBarsApplication struct {
	reader           marketdataapp.DailyBarsV2Reader
	adjustmentBasis  marketdataapp.AdjustmentBasis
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
func (a *DailyBarsApplication) ReadDailyBars(
	ctx context.Context,
	plan QuestionPlan,
) (DailyBarsReadResult, error) {
	if a == nil || a.reader == nil {
		return DailyBarsReadResult{}, errors.New("问股日线应用未装配")
	}
	return ReadDailyBarsV2(ctx, a.reader, plan, a.adjustmentBasis)
}
