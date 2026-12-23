package stockqa

import (
	"context"
	"errors"
	"fmt"
)

// QuestionDataResult 保存本轮实际读取到的数据。
// Quote 和 DailyBars 都保留 Data 原始 Snapshot，不把不同数据域拼成自定义行情结构。
type QuestionDataResult struct {
	// Prepared 保留证券解析质量、分析时点和最终计划，便于回答和诊断使用。
	Prepared PreparedQuestion
	// Quote 仅在当前行情问题中有值。
	Quote *QuoteReadResult
	// DailyBars 仅在日线问题中有值。
	DailyBars *DailyBarsReadResult
}

// ReadPreparedQuestion 按 PrepareQuestion 生成的唯一计划读取数据。
// 澄清、暂不支持和准备失败的请求不会进入 Data；General 只走模型知识回答，不读取项目数据。
func ReadPreparedQuestion(
	ctx context.Context,
	prepared PreparedQuestion,
	quote *QuoteApplication,
	dailyBars *DailyBarsApplication,
) (QuestionDataResult, error) {
	result := QuestionDataResult{Prepared: prepared}
	if ctx == nil {
		return result, errors.New("问股数据读取 context 不能为空")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if prepared.Status != PreparationReady {
		// 未准备完成的问题不能通过数据读取入口继续执行。
		return result, nil
	}
	if prepared.Plan == nil {
		return result, errors.New("问股准备状态为 ready，但检索计划为空")
	}
	if err := ValidateQuestionPlan(*prepared.Plan); err != nil {
		return result, fmt.Errorf("问股数据读取计划无效: %w", err)
	}

	switch prepared.Plan.Domains[0] {
	case DomainGeneral:
		// 一般知识解释没有项目数据证据，不需要调用 Data。
		return result, nil
	case DomainQuote:
		if quote == nil {
			return result, errors.New("问股当前行情应用未装配")
		}
		read, err := quote.ReadQuote(ctx, *prepared.Plan)
		if err != nil {
			return result, err
		}
		result.Quote = &read
		return result, nil
	case DomainDailyBars:
		if dailyBars == nil {
			return result, errors.New("问股日线应用未装配")
		}
		read, err := dailyBars.ReadDailyBars(ctx, *prepared.Plan)
		if err != nil {
			return result, err
		}
		result.DailyBars = &read
		return result, nil
	default:
		// 即使调用方手工构造了计划，也不能从这里打开未接通的数据域。
		return result, fmt.Errorf("当前问股数据域没有读取实现: %q", prepared.Plan.Domains[0])
	}
}
