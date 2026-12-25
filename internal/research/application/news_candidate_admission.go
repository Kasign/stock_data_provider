package application

import (
	"strings"
	"time"
)

// NewsCandidateSource 标记新闻候选来自通用 Feed，还是目标证券限定的 Search。
type NewsCandidateSource string

const (
	NewsCandidateSourceFeed   NewsCandidateSource = "feed"
	NewsCandidateSourceSearch NewsCandidateSource = "search"
)

// NewsCandidateAdmissionRequest 是 Research 判断新闻是否进入某次证券 Run 的输入。
// 这里只传递研究判断需要的字段，不暴露 News Domain Candidate。
type NewsCandidateAdmissionRequest struct {
	Source               NewsCandidateSource
	TargetSymbol         string
	SearchQuery          string
	SearchQueryDimension string
	SearchQuerySymbol    string
	SearchQueryScoped    bool
	PublishedAt          *time.Time
	PublishedDate        string
	PublishedAtFrom      time.Time
	PublishedAtTo        time.Time
	SubjectRefs          []string
	Title                string
	Summary              string
}

// NewsCandidateAdmissionResult 返回明确的准入结论和原因码。
// 拒绝只表示不进入当前 Run，不表示 News 记录需要删除。
type NewsCandidateAdmissionResult struct {
	Accepted   bool
	ReasonCode string
}

// evaluateNewsCandidate 是纯规则判断，不访问数据库，也不修改 News 事实。
func evaluateNewsCandidate(request NewsCandidateAdmissionRequest) NewsCandidateAdmissionResult {
	target := strings.ToUpper(strings.TrimSpace(request.TargetSymbol))
	if !validNewsCandidateSymbol(target) || request.PublishedAtFrom.IsZero() ||
		request.PublishedAtTo.IsZero() || request.PublishedAtFrom.After(request.PublishedAtTo) {
		return NewsCandidateAdmissionResult{ReasonCode: "invalid_admission_request"}
	}
	if request.PublishedAt != nil {
		if request.PublishedDate != "" || request.PublishedAt.IsZero() {
			return NewsCandidateAdmissionResult{ReasonCode: "publication_time_invalid"}
		}
		publishedAt := request.PublishedAt.UTC()
		if publishedAt.Before(request.PublishedAtFrom.UTC()) || publishedAt.After(request.PublishedAtTo.UTC()) {
			return NewsCandidateAdmissionResult{ReasonCode: "published_at_out_of_window"}
		}
	} else if request.PublishedDate != "" {
		parsed, err := time.Parse("2006-01-02", request.PublishedDate)
		if err != nil || parsed.Format("2006-01-02") != request.PublishedDate {
			return NewsCandidateAdmissionResult{ReasonCode: "published_date_invalid"}
		}
		location, err := time.LoadLocation("Asia/Shanghai")
		if err != nil {
			location = time.FixedZone("Asia/Shanghai", 8*60*60)
		}
		fromDate := request.PublishedAtFrom.In(location).Format("2006-01-02")
		toDate := request.PublishedAtTo.In(location).Format("2006-01-02")
		if request.PublishedDate < fromDate || request.PublishedDate >= toDate {
			return NewsCandidateAdmissionResult{ReasonCode: "published_date_out_of_window"}
		}
	} else {
		return NewsCandidateAdmissionResult{ReasonCode: "published_at_missing"}
	}

	hasTargetRef, hasOtherSecurityRef := matchNewsCandidateSubjectRefs(request.SubjectRefs, target)
	if hasOtherSecurityRef && !hasTargetRef {
		return NewsCandidateAdmissionResult{ReasonCode: "subject_ref_conflicts_with_target"}
	}

	switch request.Source {
	case NewsCandidateSourceSearch:
		// Search 只有在查询本身确实限定目标证券时，才可在 Provider 未返回 SubjectRefs 时作为关联依据。
		if !request.SearchQueryScoped || strings.ToUpper(strings.TrimSpace(request.SearchQuerySymbol)) != target ||
			strings.TrimSpace(request.SearchQueryDimension) == "" ||
			(!containsNewsCandidateSymbol(request.SearchQuery, target) && !containsNewsCandidateSymbol(request.SearchQuery, target[:6])) {
			return NewsCandidateAdmissionResult{ReasonCode: "search_query_not_scoped_to_target"}
		}
		if hasOtherSecurityRef && !hasTargetRef {
			return NewsCandidateAdmissionResult{ReasonCode: "subject_ref_conflicts_with_target"}
		}
		return NewsCandidateAdmissionResult{Accepted: true, ReasonCode: "search_query_scoped_to_target"}
	case NewsCandidateSourceFeed:
		if hasTargetRef {
			return NewsCandidateAdmissionResult{Accepted: true, ReasonCode: "subject_ref_matches_target"}
		}
		if hasOtherSecurityRef {
			return NewsCandidateAdmissionResult{ReasonCode: "subject_ref_conflicts_with_target"}
		}
		// Feed 是通用来源，没有明确 SubjectRefs 时，只按完整证券代码匹配；
		// 不使用公司名称，避免当前名称被带入历史时点。
		if containsNewsCandidateSymbol(request.Title+" "+request.Summary, target) ||
			containsNewsCandidateSymbol(request.Title+" "+request.Summary, target[:6]) {
			return NewsCandidateAdmissionResult{Accepted: true, ReasonCode: "security_symbol_in_text"}
		}
		return NewsCandidateAdmissionResult{ReasonCode: "feed_security_relation_unconfirmed"}
	default:
		return NewsCandidateAdmissionResult{ReasonCode: "candidate_source_invalid"}
	}
}

func validNewsCandidateSymbol(value string) bool {
	if len(value) != 9 || value[6] != '.' {
		return false
	}
	for _, char := range value[:6] {
		if char < '0' || char > '9' {
			return false
		}
	}
	switch value[7:] {
	case "SH", "SZ", "BJ":
		return true
	default:
		return false
	}
}

func matchNewsCandidateSubjectRefs(values []string, target string) (bool, bool) {
	hasTarget, hasOther := false, false
	for _, value := range values {
		ref := strings.TrimSpace(value)
		if strings.HasPrefix(strings.ToLower(ref), "security:") {
			ref = strings.TrimSpace(ref[len("security:"):])
		}
		ref = strings.ToUpper(ref)
		if ref == "" {
			continue
		}
		// 完整交易所代码必须精确匹配，不能把同代码不同交易所当成同一证券。
		// 历史 SubjectRef 若只保存六位代码，则按六位代码比较。
		switch {
		case validNewsCandidateSymbol(ref):
			if ref == target {
				hasTarget = true
			} else {
				hasOther = true
			}
		case len(ref) == 6 && onlyNewsCandidateDigits(ref):
			if ref == target[:6] {
				hasTarget = true
			} else {
				hasOther = true
			}
		}
	}
	return hasTarget, hasOther
}

func onlyNewsCandidateDigits(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return len(value) == 6
}

func containsNewsCandidateSymbol(text, symbol string) bool {
	text = strings.ToUpper(text)
	// 证券代码必须作为完整代码出现，避免 600000.SH 命中 1600000.SH 等其它数字串。
	for start := 0; start+len(symbol) <= len(text); start++ {
		if text[start:start+len(symbol)] != symbol {
			continue
		}
		beforeOK := start == 0 || !isNewsCandidateCodeChar(text[start-1])
		end := start + len(symbol)
		afterOK := end == len(text) || !isNewsCandidateCodeChar(text[end])
		if beforeOK && afterOK {
			return true
		}
	}
	return false
}

func isNewsCandidateCodeChar(value byte) bool {
	return value >= 'A' && value <= 'Z' || value >= '0' && value <= '9' || value == '.'
}
