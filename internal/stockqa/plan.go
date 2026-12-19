package stockqa

import (
	"errors"
	"fmt"
	"strings"
)

// DataDomain 是业务代码允许的检索域，不接受模型输出的任意模块名或 URL。
type DataDomain string

const (
	DomainQuote        DataDomain = "quote"
	DomainDailyBars    DataDomain = "daily_bars"
	DomainFundamentals DataDomain = "fundamentals"
	DomainValuations   DataDomain = "valuations"
	DomainGeneral      DataDomain = "general"
	DomainNews         DataDomain = "news"
	DomainResearch     DataDomain = "research"
	DomainQuant        DataDomain = "quant"
)

// QuestionPlan 是经过业务规则约束的检索计划，不包含 SQL、URL 或任意工具参数。
type QuestionPlan struct {
	// Domains 是业务代码固定映射后的检索域；首版只允许一个域，避免隐式组合多个数据源。
	Domains        []DataDomain
	// Security 是 Data 证券目录确认后的稳定证券身份；General 问题必须为空。
	Security       *SecurityRef
	// DailyBarsLimit 仅对 DailyBars 生效，范围由 ValidateQuestionPlan 统一约束。
	DailyBarsLimit int
	// AnalysisTime 是服务端锚定的业务研究时点，不是数据采集或入库时间。
	AnalysisTime   AnalysisTime
}

// ValidateQuestionPlan 只放行当前已有读取契约支持的检索域；未完成生产者契约的域明确拒绝。
// ValidateQuestionPlan 是数据读取前的最后一道业务契约校验。
// 即使计划来自 PrepareQuestion，也要在读取入口重新校验，防止内部调用方绕过准备流程构造非法计划。
func ValidateQuestionPlan(plan QuestionPlan) error {
	if len(plan.Domains) == 0 {
		return errors.New("检索计划至少需要一个数据域")
	}
	if len(plan.Domains) != 1 {
		return errors.New("首版问股检索计划只允许一个数据域")
	}
	seen := make(map[DataDomain]struct{}, len(plan.Domains))
	hasGeneral := false
	needsSecurity := false
	for _, domain := range plan.Domains {
		if _, exists := seen[domain]; exists {
			return fmt.Errorf("检索计划包含重复数据域 %q", domain)
		}
		seen[domain] = struct{}{}
		switch domain {
		case DomainQuote, DomainDailyBars, DomainFundamentals, DomainValuations:
			needsSecurity = true
		case DomainGeneral:
			hasGeneral = true
		case DomainNews:
			return errors.New("新闻检索暂不可用：等待 Research 新闻-证券关联 Evidence 查询契约完成")
		case DomainResearch, DomainQuant:
			return errors.New("既有研究/量化结果读取暂不可用：等待 SQA-005 完成")
		default:
			return fmt.Errorf("不支持的数据域 %q", domain)
		}
	}
	// General 是不读取项目数据的独立路径，不能夹带证券或市场时间参数。
	if hasGeneral {
		if plan.Security != nil {
			return errors.New("一般知识解释不能携带证券身份")
		}
		if !plan.AnalysisTime.SystemAsOf.IsZero() || !plan.AnalysisTime.AsOf.IsZero() ||
			plan.AnalysisTime.WindowFrom != nil || plan.AnalysisTime.Mode != "" {
			return errors.New("一般知识解释不能携带市场分析时点")
		}
	}
	// 所有证券数据域都必须绑定完整身份，不能把模型提取的名称/代码直接当作 SecurityRef。
	if needsSecurity && !validSecurityRef(plan.Security) {
		return errors.New("行情、财务和证券信息检索必须先解析出唯一且字段完整的证券")
	}
	if _, requested := seen[DomainQuote]; requested {
		if plan.AnalysisTime.Mode != AnalysisTimeCurrent && plan.AnalysisTime.AsOf.Before(plan.AnalysisTime.SystemAsOf) {
			return errors.New("当前 Quote 不支持历史时点；历史行情必须使用 DailyBars")
		}
		if plan.AnalysisTime.WindowFrom != nil {
			return errors.New("当前 Quote 不支持时间范围查询")
		}
	}
	if _, requested := seen[DomainDailyBars]; requested {
		if plan.DailyBarsLimit < 1 || plan.DailyBarsLimit > 2000 {
			return errors.New("日线查询条数必须在 1–2000 之间")
		}
	} else if plan.DailyBarsLimit != 0 {
		return errors.New("未请求日线数据时不能设置日线条数")
	}
	// 一般知识问答不读取项目数据，不需要额外依赖服务端市场时间。
	if needsSecurity {
		if err := ValidateAnalysisTime(plan.AnalysisTime); err != nil {
			return fmt.Errorf("检索计划的分析时点无效: %w", err)
		}
	}
	return nil
}

func validSecurityRef(ref *SecurityRef) bool {
	return ref != nil &&
		strings.TrimSpace(ref.Symbol) != "" &&
		strings.TrimSpace(ref.Code) != "" &&
		strings.TrimSpace(ref.Name) != "" &&
		strings.TrimSpace(ref.Exchange) != "" &&
		strings.TrimSpace(ref.Source) != ""
}
