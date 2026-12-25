package domain

import (
	"strings"
	"time"
)

// NormalizeCandidate 统一搜索候选的文本、时间和缺失字段语义。
// 不从 URL 推断发布者身份，也不把无时区日期解释为精确时间。
func NormalizeCandidate(candidate Candidate, observedAt time.Time, queryDimension string) Candidate {
	candidate.ProviderCode = strings.TrimSpace(candidate.ProviderCode)
	candidate.ProviderItemID = strings.TrimSpace(candidate.ProviderItemID)
	candidate.SourceItemID = strings.TrimSpace(candidate.SourceItemID)
	candidate.PublisherName = strings.TrimSpace(candidate.PublisherName)
	candidate.Author = normalizeCandidateText(candidate.Author)
	candidate.PublisherDomain = strings.ToLower(strings.TrimSpace(candidate.PublisherDomain))
	candidate.Title = normalizeCandidateText(candidate.Title)
	candidate.ProviderSummary = normalizeCandidateText(candidate.ProviderSummary)
	candidate.SubjectRefs = normalizeCandidateRefs(candidate.SubjectRefs)
	candidate.RawURL = strings.TrimSpace(candidate.RawURL)
	candidate.CanonicalURL = strings.TrimSpace(candidate.CanonicalURL)
	candidate.PublishedAtRaw = strings.TrimSpace(candidate.PublishedAtRaw)
	candidate.QueryDimension = strings.TrimSpace(candidate.QueryDimension)

	if candidate.ObservedAt.IsZero() {
		candidate.ObservedAt = observedAt
	}
	if !candidate.ObservedAt.IsZero() {
		candidate.ObservedAt = candidate.ObservedAt.UTC()
	}
	if candidate.QueryDimension == "" {
		candidate.QueryDimension = strings.TrimSpace(queryDimension)
	}
	if candidate.PublishedAt != nil {
		publishedAt := candidate.PublishedAt.UTC()
		candidate.PublishedAt = &publishedAt
	} else if parsed, ok := parseCandidateTimestamp(candidate.PublishedAtRaw); ok {
		parsed = parsed.UTC()
		candidate.PublishedAt = &parsed
	} else if publishedDate, ok := parseCandidateDate(candidate.PublishedAtRaw); ok {
		candidate.PublishedDate = publishedDate
	}
	if candidate.PublishedAt != nil {
		// 精确时刻比日期更具体；两者不能同时作为同一条新闻的发布时间。
		candidate.PublishedDate = ""
	} else if candidate.PublishedDate != "" {
		if _, err := time.Parse("2006-01-02", candidate.PublishedDate); err != nil {
			candidate.PublishedDate = ""
		}
	}
	if candidate.FetchedAt != nil {
		fetchedAt := candidate.FetchedAt.UTC()
		candidate.FetchedAt = &fetchedAt
	}
	if candidate.NormalizedAt != nil {
		normalizedAt := candidate.NormalizedAt.UTC()
		candidate.NormalizedAt = &normalizedAt
	}

	// Candidate 按值传递，但 MissingFields 是引用类型；重新分配，避免改写调用方切片。
	candidate.MissingFields = make([]string, 0, 4)
	if candidate.Title == "" {
		candidate.MissingFields = append(candidate.MissingFields, "title")
	}
	if candidate.RawURL == "" {
		candidate.MissingFields = append(candidate.MissingFields, "url")
	}
	if candidate.PublishedAt == nil && candidate.PublishedDate == "" {
		candidate.MissingFields = append(candidate.MissingFields, "published_at")
	}
	if candidate.PublisherName == "" {
		candidate.MissingFields = append(candidate.MissingFields, "publisher")
	}
	return candidate
}

// parseCandidateDate 只接受明确的 YYYY-MM-DD，不为日期补造时分秒或时区。
func parseCandidateDate(raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil || parsed.Format("2006-01-02") != value {
		return "", false
	}
	return value, true
}

func parseCandidateTimestamp(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC1123Z, time.RFC822Z} {
		parsed, err := time.Parse(layout, raw)
		if err == nil && !parsed.IsZero() {
			return parsed, true
		}
	}
	// Tavily 返回的部分发布时间使用 RFC1123 的 UTC/GMT 时区缩写。
	// 只接受明确的零时区缩写，拒绝 Go 对未知缩写生成的伪零偏移时区。
	parsed, err := time.Parse(time.RFC1123, raw)
	if err == nil && !parsed.IsZero() {
		zone, offset := parsed.Zone()
		if offset == 0 && (strings.EqualFold(zone, "UTC") || strings.EqualFold(zone, "GMT")) {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func normalizeCandidateText(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func normalizeCandidateRefs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
