package stockqa

import (
	"context"
	"errors"
	"fmt"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

// DailyBarsReadResult 保留 Data 原始 Snapshot 和本轮实际查询参数，不重复定义日线事实 DTO。
// Query 用于还原本次读取条件；Snapshot 中的来源、版本、质量和时间证据仍以 Data 返回值为准。
type DailyBarsReadResult struct {
	Query    marketdataapp.DailyBarsQuery
	Snapshot marketdataapp.DailyBarsV2Snapshot
}

// BuildDailyBarsV2Query 将已校验的问股计划转换为 Data 的 PIT 日线查询。
// 复权口径必须由 Server 从 Data 配置中传入，StockQA 不自行猜测或覆盖配置。
// BuildDailyBarsV2Query 只把已校验的问股计划映射为 Data 查询参数，不执行数据读取。
// 复权口径必须由 Server 从 Data 配置中传入，StockQA 不自行猜测或覆盖配置。
func BuildDailyBarsV2Query(plan QuestionPlan, adjustmentBasis marketdataapp.AdjustmentBasis) (marketdataapp.DailyBarsQuery, error) {
	if err := ValidateQuestionPlan(plan); err != nil {
		return marketdataapp.DailyBarsQuery{}, fmt.Errorf("问股日线计划无效: %w", err)
	}
	if len(plan.Domains) != 1 || plan.Domains[0] != DomainDailyBars {
		return marketdataapp.DailyBarsQuery{}, errors.New("Data DailyBarsV2 只接受日线检索计划")
	}

	switch adjustmentBasis {
	case marketdataapp.AdjustmentNone, marketdataapp.AdjustmentForward, marketdataapp.AdjustmentBackward:
	default:
		return marketdataapp.DailyBarsQuery{}, fmt.Errorf("Data 日线复权口径无效: %q", adjustmentBasis)
	}

	location, err := platformtime.LoadLocation(marketTimezone)
	if err != nil {
		return marketdataapp.DailyBarsQuery{}, fmt.Errorf("加载中国市场时区失败: %w", err)
	}

	// AsOf 是本轮研究业务截止时点。Data 的字段名虽为 SystemObservedAtCutoff，
	// 但该 Port 契约明确规定它承载业务截止时间，并由 Data 按来源业务修订时间筛选；
	// 不得把 FetchedAt、RecordedAt 或 SystemObservedAt 当成历史事实可用性的门槛。
	cutoff := plan.AnalysisTime.AsOf.UTC()
	query := marketdataapp.DailyBarsQuery{
		Symbol:                 plan.Security.Symbol,
		EndDate:                cutoff.In(location).Format("2006-01-02"),
		Limit:                  plan.DailyBarsLimit,
		AdjustmentBasis:        adjustmentBasis,
		SystemObservedAtCutoff: &cutoff,
	}
	// 只有用户明确给出查询窗口时才设置 StartDate；不把 Limit 条数换算成自然日，
	// 也不为了生成交易日历覆盖率证据而虚构起始日期。
	if plan.AnalysisTime.WindowFrom != nil {
		query.StartDate = plan.AnalysisTime.WindowFrom.In(location).Format("2006-01-02")
	}
	return query, nil
}

// ReadDailyBarsV2 通过 Data 已公开的 Bootstrap Application Port 读取 PIT 日线。
// PIT 的来源可用时间筛选由 Data 实现；StockQA 只校验返回结构与请求边界，
// 不使用 FetchedAt、RecordedAt 或 SystemObservedAt 自行过滤历史日线。
// 返回值保留 Data 的来源、版本、质量、覆盖率和时间元数据，不把降级结果伪装成有效证据。
// ReadDailyBarsV2 通过 Data 已公开的 Bootstrap Application Port 读取 PIT 日线。
// 除查询参数与返回结构的一致性外，不在 StockQA 重复实现 Data 的来源可用时间筛选。
// 因此，FetchedAt、RecordedAt、SystemObservedAt 只能作为诊断信息，不能在这里替代业务 PIT。
func ReadDailyBarsV2(
	ctx context.Context,
	reader marketdataapp.DailyBarsV2Reader,
	plan QuestionPlan,
	adjustmentBasis marketdataapp.AdjustmentBasis,
) (DailyBarsReadResult, error) {
	if ctx == nil {
		return DailyBarsReadResult{}, errors.New("问股日线读取 context 不能为空")
	}
	if reader == nil {
		return DailyBarsReadResult{}, errors.New("Data DailyBarsV2 Reader 未装配")
	}
	if err := ctx.Err(); err != nil {
		return DailyBarsReadResult{}, err
	}

	query, err := BuildDailyBarsV2Query(plan, adjustmentBasis)
	if err != nil {
		return DailyBarsReadResult{}, err
	}
	snapshot, err := reader.GetDailyBarsV2(ctx, query)
	if err != nil {
		return DailyBarsReadResult{}, fmt.Errorf("读取 Data DailyBarsV2 失败: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return DailyBarsReadResult{}, err
	}

	// 以下检查只防止 Data Port 返回错证券、错周期、错截止时点或越界交易日；
	// 数据是否在历史时点可见、来源修订是否符合 PIT，仍由 Data 的读取实现负责。
	if snapshot.Symbol != query.Symbol {
		return DailyBarsReadResult{}, fmt.Errorf("Data DailyBarsV2 返回证券不匹配: got=%q want=%q", snapshot.Symbol, query.Symbol)
	}
	if snapshot.Interval != "1d" {
		return DailyBarsReadResult{}, fmt.Errorf("Data DailyBarsV2 返回周期不匹配: got=%q want=1d", snapshot.Interval)
	}
	// Snapshot 和逐条 Bar 都必须与请求复权口径一致，防止不同口径的数据混入同一份研究证据。
	if snapshot.AdjustmentBasis != query.AdjustmentBasis {
		return DailyBarsReadResult{}, fmt.Errorf("Data DailyBarsV2 返回复权口径不匹配: got=%q want=%q", snapshot.AdjustmentBasis, query.AdjustmentBasis)
	}
	if snapshot.SystemObservedAtCutoff == nil || !snapshot.SystemObservedAtCutoff.Equal(*query.SystemObservedAtCutoff) {
		return DailyBarsReadResult{}, errors.New("Data DailyBarsV2 未保留本轮业务截止时点")
	}

	// 逐条核对证券、复权口径和交易日期，防止一个 Snapshot 内混入其他证券或不同复权口径。
	// 此处不推断缺失日期，也不以返回条数推算完整覆盖率；覆盖率证据以 Data Snapshot 为准。
	for index, bar := range snapshot.Bars {
		if bar.AdjustmentBasis != query.AdjustmentBasis {
			return DailyBarsReadResult{}, fmt.Errorf("Data 日线第 %d 条复权口径不匹配: got=%q want=%q", index, bar.AdjustmentBasis, query.AdjustmentBasis)
		}
		if bar.Symbol != query.Symbol {
			return DailyBarsReadResult{}, fmt.Errorf("Data 日线第 %d 条证券标识不匹配: got=%q want=%q", index, bar.Symbol, query.Symbol)
		}
		tradeDate, parseErr := time.Parse("2006-01-02", bar.TradeDate)
		if parseErr != nil || tradeDate.Format("2006-01-02") != bar.TradeDate {
			return DailyBarsReadResult{}, fmt.Errorf("Data 日线第 %d 条交易日期无效: %q", index, bar.TradeDate)
		}
		if bar.TradeDate > query.EndDate || (query.StartDate != "" && bar.TradeDate < query.StartDate) {
			return DailyBarsReadResult{}, fmt.Errorf("Data 日线第 %d 条超出请求日期范围: %s", index, bar.TradeDate)
		}
	}
	return DailyBarsReadResult{Query: query, Snapshot: snapshot}, nil
}
