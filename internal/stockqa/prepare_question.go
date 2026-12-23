package stockqa

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// QuestionIntent 是首版允许解释器返回的问题类别；它不是可扩展的任意数据域列表。
type QuestionIntent string

const (
	IntentQuote        QuestionIntent = "quote"
	IntentDailyBars    QuestionIntent = "daily_bars"
	IntentFundamentals QuestionIntent = "fundamentals"
	IntentValuations   QuestionIntent = "valuations"
	IntentGeneral      QuestionIntent = "general"
)

// InterpretationStatus 表示自然语言解释是否足以进入受控检索。
type InterpretationStatus string

const (
	InterpretationReady              InterpretationStatus = "ready"
	InterpretationNeedsClarification InterpretationStatus = "needs_clarification"
	InterpretationUnsupported        InterpretationStatus = "unsupported"
)

// QuestionInterpretation 是解释器的受限输出。不得包含任意模块名、URL、SQL 或工具名。
// 该结构仍属于不可信输入：即使来自模型，也必须由 PrepareQuestion 重新执行业务校验。
type QuestionInterpretation struct {
	// Status 表示解释器是否完成识别；只有 ready 才会继续解析证券和时间。
	Status InterpretationStatus
	// Intent 只能取本模块定义的固定意图，不允许模型扩展新的数据域。
	Intent QuestionIntent
	// SecurityQuery 是交给 Data 证券目录检索的名称或代码线索，不是最终证券身份。
	SecurityQuery string
	// TimeExpression 是用户问题中的时间表达，最终截止时点由服务端时钟解析。
	TimeExpression string
	// DailyBarsLimit 仅对 daily_bars 意图有效；零值使用模块内固定默认条数。
	DailyBarsLimit int
}

// QuestionInterpreter 将原始问题解释为受限结构。其实现可以调用模型，但输出必须经过本模块二次校验。
type QuestionInterpreter interface {
	Interpret(ctx context.Context, text string) (QuestionInterpretation, error)
}

// PreparationStatus 是问股准备阶段的结果，不等同于最终回答状态。
type PreparationStatus string

const (
	PreparationReady              PreparationStatus = "ready"
	PreparationNeedsClarification PreparationStatus = "needs_clarification"
	PreparationUnsupported        PreparationStatus = "unsupported"
	PreparationFailed             PreparationStatus = "failed"
)

const defaultDailyBarsLimit = 120

// PreparedQuestion 是经过解释、证券确认、时间锚定和计划校验后的内部结果。
// SecurityResolution 即使在澄清或失败时也会保留，便于诊断证券目录质量和候选情况。
type PreparedQuestion struct {
	// Status 区分可检索、需要用户补充、不支持和内部失败，不能将它们合并成空计划。
	Status PreparationStatus
	// Plan 只有 Status=ready 时才有值；下游必须使用已校验计划，不重新解释原始文本。
	Plan *QuestionPlan
	// SecurityResolution 保留 Data 证券搜索结果及质量信息；一般知识问题时为空。
	SecurityResolution *SecurityResolution
	// Message 是面向用户的固定提示，不直接透传模型或 Provider 的自由文本。
	Message string
}

// PrepareQuestion 负责把原始问题转换成受控 QuestionPlan；解释器只提取意图，业务规则由 StockQA 固定执行。
// 处理顺序为：输入边界校验 → 受限意图解释 → 证券身份确认 → 服务端时间锚定 → 计划二次校验。
// 任何一步未通过，都不会把部分计划交给数据读取层执行。
func PrepareQuestion(
	ctx context.Context,
	question Question,
	interpreter QuestionInterpreter,
	securityReader SecuritySearchReader,
	timeSource TimeSource,
) (PreparedQuestion, error) {
	if ctx == nil {
		return PreparedQuestion{
			Status:  PreparationFailed,
			Message: "问股请求无效",
		}, errors.New("问股准备 context 不能为空")
	}
	if err := ValidateQuestion(question); err != nil {
		// 输入校验失败也返回明确状态，调用方不能把零值结构误当作尚未处理的成功结果。
		return PreparedQuestion{
			Status:  PreparationFailed,
			Message: "问股问题为空或超出长度限制",
		}, err
	}
	if interpreter == nil {
		// 未装配解释器属于服务端能力缺失，必须返回 failed，不能让调用方误认为准备流程尚未开始。
		return PreparedQuestion{
			Status:  PreparationFailed,
			Message: "问股问题理解服务暂不可用",
		}, errors.New("问股问题解释器未装配")
	}
	if err := ctx.Err(); err != nil {
		return PreparedQuestion{}, fmt.Errorf("问股准备已取消: %w", err)
	}

	interpreted, err := interpreter.Interpret(ctx, strings.TrimSpace(question.Text))
	if ctxErr := ctx.Err(); ctxErr != nil {
		return PreparedQuestion{Status: PreparationFailed, Message: "问股准备已取消"}, fmt.Errorf("问股准备已取消: %w", ctxErr)
	}
	if err != nil {
		return PreparedQuestion{Status: PreparationFailed, Message: "问题理解失败"}, fmt.Errorf("解释问股问题失败: %w", err)
	}
	switch interpreted.Status {
	case InterpretationNeedsClarification:
		return PreparedQuestion{
			Status:  PreparationNeedsClarification,
			Message: "问题还不够明确，请补充证券或时间范围，或拆分成单一问题",
		}, nil
	case InterpretationUnsupported:
		return PreparedQuestion{
			Status:  PreparationUnsupported,
			Message: "当前暂不支持此类问股问题",
		}, nil
	case InterpretationReady:
	default:
		return PreparedQuestion{Status: PreparationFailed, Message: "问题解释器返回了未知状态"}, errors.New("问题解释器返回了未知状态")
	}

	domain, needsSecurity, err := domainForIntent(interpreted.Intent)
	if err != nil {
		return PreparedQuestion{Status: PreparationUnsupported, Message: "当前暂不支持此类问股问题"}, nil
	}
	if utf8.RuneCountInString(interpreted.TimeExpression) > maxTimeExpressionLength {
		return PreparedQuestion{Status: PreparationFailed, Message: "时间表达超过允许长度"}, errors.New("解释器返回的时间表达超过 64 个字符")
	}

	plan := QuestionPlan{Domains: []DataDomain{domain}}
	var securityResolution *SecurityResolution
	if domain == DomainGeneral {
		if strings.TrimSpace(interpreted.SecurityQuery) != "" || strings.TrimSpace(interpreted.TimeExpression) != "" || interpreted.DailyBarsLimit != 0 {
			return PreparedQuestion{Status: PreparationFailed, Message: "一般知识问题不能携带证券、分析时间或日线参数"}, errors.New("一般知识解释结果包含证券数据参数")
		}
	} else {
		if needsSecurity {
			if strings.TrimSpace(interpreted.SecurityQuery) == "" {
				return PreparedQuestion{Status: PreparationNeedsClarification, Message: "请明确要查询的证券名称或代码"}, nil
			}
			resolution := ResolveSecurity(ctx, securityReader, interpreted.SecurityQuery)
			securityResolution = &resolution
			if err := ctx.Err(); err != nil {
				return PreparedQuestion{Status: PreparationFailed, SecurityResolution: securityResolution, Message: "问股准备已取消"}, fmt.Errorf("问股准备已取消: %w", err)
			}
			if resolution.Status != SecurityResolved && !(resolution.Status == SecurityDegraded && resolution.Security != nil) {
				switch resolution.Status {
				case SecurityAmbiguous, SecurityNeedsRefinement, SecurityNotFound, SecurityDegraded:
					return PreparedQuestion{
						Status: PreparationNeedsClarification, SecurityResolution: securityResolution,
						Message: resolution.Reason,
					}, nil
				default:
					// 解析原因保留在 SecurityResolution 供诊断使用，不把 Provider 内部错误透传给用户。
					return PreparedQuestion{
						Status:  PreparationFailed, SecurityResolution: securityResolution,
						Message: "证券解析失败，请稍后重试",
					}, nil
				}
			}
			plan.Security = resolution.Security
		} else if strings.TrimSpace(interpreted.SecurityQuery) != "" {
			return PreparedQuestion{Status: PreparationFailed, Message: "当前问题类型不应携带证券查询内容"}, errors.New("解释器为非证券问题返回了证券查询内容")
		}

		if timeSource == nil {
			return PreparedQuestion{
				Status:  PreparationFailed, SecurityResolution: securityResolution,
				Message: "服务端时间服务未装配",
			}, errors.New("Platform 时间服务未装配")
		}
		analysisTime, timeErr := ResolveAnalysisTime(ctx, timeSource, interpreted.TimeExpression)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return PreparedQuestion{Status: PreparationFailed, SecurityResolution: securityResolution, Message: "问股准备已取消"}, fmt.Errorf("问股准备已取消: %w", ctxErr)
		}
		if timeErr != nil {
			if errors.Is(timeErr, context.Canceled) || errors.Is(timeErr, context.DeadlineExceeded) {
				return PreparedQuestion{Status: PreparationFailed, SecurityResolution: securityResolution, Message: "问股准备已取消"}, fmt.Errorf("问股准备已取消: %w", timeErr)
			}
			if errors.Is(timeErr, errInvalidTimeExpression) {
				return PreparedQuestion{
					Status: PreparationNeedsClarification, SecurityResolution: securityResolution,
					Message: "时间范围无法识别或超出支持范围，请使用具体日期、今天/昨天或近 N 天",
				}, nil
			}
			return PreparedQuestion{
				Status:  PreparationFailed, SecurityResolution: securityResolution,
				Message: "服务端时间解析失败",
			}, fmt.Errorf("解析问股时间失败: %w", timeErr)
		}
		if domain == DomainQuote && (analysisTime.AsOf.Before(analysisTime.SystemAsOf) || analysisTime.WindowFrom != nil) {
			return PreparedQuestion{
				Status:             PreparationNeedsClarification,
				SecurityResolution: securityResolution,
				Message:            "当前行情只支持当前时点；查询历史日期或时间范围时，请明确询问历史行情",
			}, nil
		}
		plan.AnalysisTime = analysisTime
		if domain == DomainDailyBars {
			plan.DailyBarsLimit = interpreted.DailyBarsLimit
			if plan.DailyBarsLimit == 0 {
				plan.DailyBarsLimit = defaultDailyBarsLimit
			}
		} else if interpreted.DailyBarsLimit != 0 {
			return PreparedQuestion{
				Status:  PreparationFailed, SecurityResolution: securityResolution,
				Message: "非日线问题不能设置日线条数",
			}, errors.New("解释器为非日线问题返回了日线条数")
		}
	}

	if err := ValidateQuestionPlan(plan); err != nil {
		return PreparedQuestion{Status: PreparationFailed, SecurityResolution: securityResolution, Message: err.Error()}, fmt.Errorf("问股检索计划校验失败: %w", err)
	}
	return PreparedQuestion{
		Status: PreparationReady, Plan: &plan, SecurityResolution: securityResolution,
	}, nil
}

func domainForIntent(intent QuestionIntent) (DataDomain, bool, error) {
	switch intent {
	case IntentQuote:
		return DomainQuote, true, nil
	case IntentDailyBars:
		return DomainDailyBars, true, nil
	case IntentFundamentals:
		return DomainFundamentals, true, nil
	case IntentValuations:
		return DomainValuations, true, nil
	case IntentGeneral:
		return DomainGeneral, false, nil
	default:
		return "", false, fmt.Errorf("当前暂不支持的问题类型 %q", intent)
	}
}
