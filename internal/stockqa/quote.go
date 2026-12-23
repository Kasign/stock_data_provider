package stockqa

import (
	"context"
	"errors"
	"fmt"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

// QuoteReadResult 保留 Data 返回的完整行情快照，不重新定义价格、单位或来源时间语义。
type QuoteReadResult struct {
	Symbol   string
	Snapshot marketdataapp.QuoteSnapshot
}

// ReadQuote 读取当前行情。历史时点请求在 PrepareQuestion/计划校验阶段就会被拒绝，
// 这里仍重新校验计划，防止内部调用方绕过问股业务入口。
func ReadQuote(
	ctx context.Context,
	reader marketdataapp.QuoteReader,
	plan QuestionPlan,
) (QuoteReadResult, error) {
	if ctx == nil {
		return QuoteReadResult{}, errors.New("问股行情读取 context 不能为空")
	}
	if reader == nil {
		return QuoteReadResult{}, errors.New("Data Quote Reader 未装配")
	}
	if err := ctx.Err(); err != nil {
		return QuoteReadResult{}, err
	}
	if err := ValidateQuestionPlan(plan); err != nil {
		return QuoteReadResult{}, fmt.Errorf("问股行情计划无效: %w", err)
	}
	if len(plan.Domains) != 1 || plan.Domains[0] != DomainQuote {
		return QuoteReadResult{}, errors.New("Data Quote 只接受当前行情检索计划")
	}

	// Data Quote 接口只提供当前视图，不接收历史截止时间；因此只允许当前时点计划。
	if plan.AnalysisTime.Mode != AnalysisTimeCurrent ||
		!plan.AnalysisTime.AsOf.Equal(plan.AnalysisTime.SystemAsOf) {
		return QuoteReadResult{}, errors.New("Data Quote 不支持历史分析时点")
	}
	symbol := plan.Security.Symbol
	snapshot, err := reader.GetQuote(ctx, symbol)
	if err != nil {
		return QuoteReadResult{}, fmt.Errorf("读取 Data Quote 失败: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return QuoteReadResult{}, err
	}
	if snapshot.Symbol != symbol {
		return QuoteReadResult{}, fmt.Errorf("Data Quote 返回证券不匹配: got=%q want=%q", snapshot.Symbol, symbol)
	}

	// 价格、成交量单位、来源版本、行情时间和质量由 Data 负责解释；
	// StockQA 原样保留，不能用采集时间补成行情时间，也不能把未知值补零。
	return QuoteReadResult{Symbol: symbol, Snapshot: snapshot}, nil
}

// QuoteApplication 是 Server 装配 Data Quote Reader 后交给问股用例的最小入口。
type QuoteApplication struct {
	reader marketdataapp.QuoteReader
}

// NewQuoteApplication 创建问股当前行情应用，不复制 Data 的 Provider 或缓存逻辑。
func NewQuoteApplication(reader marketdataapp.QuoteReader) (*QuoteApplication, error) {
	if reader == nil {
		return nil, errors.New("问股行情应用缺少 Data Quote Reader")
	}
	return &QuoteApplication{reader: reader}, nil
}

// ReadQuote 执行受控的当前行情读取。
func (a *QuoteApplication) ReadQuote(ctx context.Context, plan QuestionPlan) (QuoteReadResult, error) {
	if a == nil || a.reader == nil {
		return QuoteReadResult{}, errors.New("问股行情应用未装配")
	}
	return ReadQuote(ctx, a.reader, plan)
}
