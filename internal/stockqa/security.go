package stockqa

import (
	"context"
	"fmt"
	"strings"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

const (
	securitySearchMaxQueryLength = 64
	securitySearchDefaultLimit   = 10
)

// SecuritySearchReader 只依赖 Data 暴露的证券目录搜索能力。
type SecuritySearchReader interface {
	SearchStocks(ctx context.Context, query marketdataapp.SecuritySearchQuery) (marketdataapp.SecuritySearchSnapshot, error)
}

// SecurityRef 是经过 Data 证券目录确认的证券身份，不承载行情或公司基本面事实。
type SecurityRef struct {
	// Symbol 是 Data 目录使用的规范证券标识，也是后续行情读取的查询键。
	Symbol        string
	// Code 是证券代码，保留独立字段以便展示和诊断，不用它替代 Symbol。
	Code          string
	// Name 和 Exchange 用于向用户展示及复核证券身份。
	Name          string
	Exchange      string
	// Source 与 SourceVersion 记录证券身份的来源及目录版本，便于追溯解析依据。
	Source        string
	SourceVersion string
}

// SecurityResolutionStatus 区分唯一命中、完整候选歧义、搜索结果不完整和数据源失败。
type SecurityResolutionStatus string

const (
	SecurityResolved        SecurityResolutionStatus = "resolved"
	SecurityDegraded        SecurityResolutionStatus = "degraded"
	SecurityAmbiguous       SecurityResolutionStatus = "ambiguous"
	SecurityNeedsRefinement SecurityResolutionStatus = "needs_refinement"
	SecurityNotFound        SecurityResolutionStatus = "not_found"
	SecurityFailed          SecurityResolutionStatus = "failed"
)

// SecurityResolution 保留候选、质量状态和诊断原因；NeedsRefinement 不带可选候选，Ambiguous 只表示完整候选集中的多条结果。
type SecurityResolution struct {
	// Status 区分已确认、可降级使用、候选歧义、结果不完整、无匹配和真实失败。
	Status SecurityResolutionStatus
	// Security 仅在唯一身份已确认时设置；降级状态也可能携带唯一候选，但必须保留质量原因。
	Security *SecurityRef
	// Candidates 只在完整候选集确有多个结果时提供；不完整列表绝不暴露给用户选择。
	Candidates []SecurityRef
	// 以下字段保留 Data 返回的质量与诊断信息，不参与历史业务时间判断。
	QualityStatus  marketdataapp.QualityStatus
	FetchedAt      time.Time
	QualityReasons []string
	Reason         string
}

// ResolveSecurity 只接受 Data 返回的唯一、字段完整的证券身份；多候选必须交由用户澄清。
func ResolveSecurity(ctx context.Context, reader SecuritySearchReader, rawQuery string) SecurityResolution {
	query := strings.TrimSpace(rawQuery)
	if ctx == nil {
		return failedSecurityResolution("证券解析 context 不能为空")
	}
	if reader == nil {
		return failedSecurityResolution("Data 证券搜索能力未装配")
	}
	if query == "" {
		return failedSecurityResolution("证券查询内容不能为空")
	}
	if err := ctx.Err(); err != nil {
		return failedSecurityResolution(fmt.Sprintf("证券解析已取消: %v", err))
	}
	if len([]rune(query)) > securitySearchMaxQueryLength {
		return failedSecurityResolution("证券查询内容超过 64 个字符")
	}

	snapshot, err := reader.SearchStocks(ctx, marketdataapp.SecuritySearchQuery{
		Query: query,
		Limit: securitySearchDefaultLimit,
	})
	if ctxErr := ctx.Err(); ctxErr != nil {
		return failedSecurityResolutionWithSnapshot(fmt.Sprintf("证券解析已取消: %v", ctxErr), snapshot)
	}
	if err != nil {
		return failedSecurityResolutionWithSnapshot(fmt.Sprintf("Data 证券搜索失败: %v", err), snapshot)
	}
	if strings.TrimSpace(snapshot.Source) == "" {
		return failedSecurityResolutionWithSnapshot("Data 证券搜索没有返回来源，不能确认证券目录结果", snapshot)
	}
	if snapshot.Total < 0 || snapshot.Total < len(snapshot.Items) || (snapshot.Total > 0 && len(snapshot.Items) == 0) {
		return failedSecurityResolutionWithSnapshot("Data 证券搜索返回的总数与候选数量不一致", snapshot)
	}
	if snapshot.QualityStatus == marketdataapp.QualityInvalid {
		return SecurityResolution{
			Status: SecurityFailed, QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
			QualityReasons: append([]string(nil), snapshot.QualityReasons...),
			Reason:         "Data 将证券目录结果标记为无效，不能用于证券身份确认",
		}
	}
	if snapshot.Total == 0 && len(snapshot.Items) == 0 {
		if !snapshot.TotalIsExact {
			return SecurityResolution{
				Status: SecurityDegraded, QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
				QualityReasons: append(append([]string(nil), snapshot.QualityReasons...), "证券搜索未声明完整匹配数，不能确认无匹配记录"),
				Reason:         "Data 未能证明搜索结果集完整，不能确认证券不存在",
			}
		}
		if strings.TrimSpace(snapshot.Source) == "" {
			return failedSecurityResolution("Data 证券搜索没有返回来源，不能确认空结果")
		}
		switch snapshot.QualityStatus {
		case marketdataapp.QualityValid:
			return SecurityResolution{
				Status: SecurityNotFound, QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
				QualityReasons: append([]string(nil), snapshot.QualityReasons...),
				Reason:         "证券目录搜索成功，但没有匹配记录",
			}
		case marketdataapp.QualityDegraded, marketdataapp.QualityStale, marketdataapp.QualityUnknown, "":
			reasons := append([]string(nil), snapshot.QualityReasons...)
			if len(reasons) == 0 {
				reasons = append(reasons, "证券目录质量不足，无法确认无匹配记录")
			}
			return SecurityResolution{
				Status: SecurityDegraded, QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
				QualityReasons: reasons,
				Reason:         "目录未返回候选，但质量不足以确认证券不存在",
			}
		default:
			return SecurityResolution{
				Status: SecurityFailed, QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
				QualityReasons: append([]string(nil), snapshot.QualityReasons...),
				Reason:         "Data 返回了不支持的证券目录质量状态",
			}
		}
	}
	// Total 未声明为精确完整匹配数时，Items 只能作为线索，不能确认唯一命中或提供不完整选择列表。
	// 这能避免把 Provider 的截断候选误判为“唯一证券”，也避免把未返回的候选隐藏起来让用户误选。
	if !snapshot.TotalIsExact {
		return SecurityResolution{
			Status: SecurityNeedsRefinement, QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
			QualityReasons: append(append([]string(nil), snapshot.QualityReasons...), "provider_search_total_not_exact"),
			Reason:         "证券搜索来源未证明匹配结果集完整；请缩小查询范围或使用规范证券代码后重试",
		}
	}
	// Data 返回的总命中数超过候选列表时，列表是不完整的；不能让用户在截断列表中误选。
	if snapshot.Total > len(snapshot.Items) {
		return SecurityResolution{
			Status: SecurityNeedsRefinement, QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
			QualityReasons: append([]string(nil), snapshot.QualityReasons...),
			Reason:         fmt.Sprintf("证券搜索共匹配 %d 条，但仅返回 %d 条候选；请缩小证券查询范围后重试，不能从不完整列表中选择", snapshot.Total, len(snapshot.Items)),
		}
	}
	if snapshot.Total > 1 || len(snapshot.Items) > 1 {
		candidates := make([]SecurityRef, 0, len(snapshot.Items))
		seenSymbols := make(map[string]struct{}, len(snapshot.Items))
		for _, item := range snapshot.Items {
			ref, ok := securityRefFromItem(item, snapshot)
			if !ok {
				return failedSecurityResolutionWithSnapshot("多候选证券结果包含身份字段不完整的记录，不能安全地要求用户选择", snapshot)
			}
			if _, exists := seenSymbols[ref.Symbol]; exists {
				return failedSecurityResolutionWithSnapshot("Data 证券搜索返回重复 symbol，候选列表不可靠", snapshot)
			}
			seenSymbols[ref.Symbol] = struct{}{}
			candidates = append(candidates, ref)
		}
		return SecurityResolution{
			Status: SecurityAmbiguous, Candidates: candidates,
			QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
			QualityReasons: append([]string(nil), snapshot.QualityReasons...),
			Reason:         "存在多个证券候选，需要用户明确选择",
		}
	}
	if snapshot.Total != 1 || len(snapshot.Items) != 1 {
		return failedSecurityResolutionWithSnapshot("Data 证券搜索返回的总数与候选记录不一致", snapshot)
	}
	ref, ok := securityRefFromItem(snapshot.Items[0], snapshot)
	if !ok {
		return failedSecurityResolutionWithSnapshot("唯一证券候选缺少 symbol、code、name、exchange 或 source，不能建立可追溯证券引用", snapshot)
	}

	// 只有目录质量明确有效时才返回 resolved；其他质量状态保留唯一身份但明确标记 degraded。
	// PrepareQuestion 可以决定是否继续，但不能丢弃该质量信息。
	switch snapshot.QualityStatus {
	case marketdataapp.QualityValid:
		return SecurityResolution{
			Status: SecurityResolved, Security: &ref,
			QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
			QualityReasons: append([]string(nil), snapshot.QualityReasons...),
		}
	case marketdataapp.QualityDegraded, marketdataapp.QualityStale, marketdataapp.QualityUnknown, "":
		reasons := append([]string(nil), snapshot.QualityReasons...)
		if len(reasons) == 0 {
			reasons = append(reasons, "证券目录质量未达到完全有效状态")
		}
		return SecurityResolution{
			Status: SecurityDegraded, Security: &ref,
			QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt, QualityReasons: reasons,
			Reason: "证券身份唯一，但目录质量需要降级说明",
		}
	default:
		return failedSecurityResolution("Data 返回了不支持的证券目录质量状态")
	}
}

func securityRefFromItem(item marketdataapp.SecuritySearchItem, snapshot marketdataapp.SecuritySearchSnapshot) (SecurityRef, bool) {
	ref := SecurityRef{
		Symbol: strings.TrimSpace(item.Symbol), Code: strings.TrimSpace(item.Code),
		Name: strings.TrimSpace(item.Name), Exchange: strings.TrimSpace(item.Exchange),
		Source: strings.TrimSpace(snapshot.Source), SourceVersion: strings.TrimSpace(snapshot.SourceVersion),
	}
	return ref, ref.Symbol != "" && ref.Code != "" && ref.Name != "" && ref.Exchange != "" && ref.Source != ""
}

func failedSecurityResolution(reason string) SecurityResolution {
	return SecurityResolution{Status: SecurityFailed, Reason: reason}
}

func failedSecurityResolutionWithSnapshot(reason string, snapshot marketdataapp.SecuritySearchSnapshot) SecurityResolution {
	return SecurityResolution{
		Status: SecurityFailed, QualityStatus: snapshot.QualityStatus, FetchedAt: snapshot.FetchedAt,
		QualityReasons: append([]string(nil), snapshot.QualityReasons...), Reason: reason,
	}
}
