package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

func (s *DataService) SetFundamentalsProviders(providers []provider.FundamentalsProvider) {
	s.fundamentalsProviders = append([]provider.FundamentalsProvider(nil), providers...)
}
func (s *DataService) FundamentalsProviders() []provider.FundamentalsProvider {
	return append([]provider.FundamentalsProvider(nil), s.fundamentalsProviders...)
}

func (s *DataService) SetFundamentalStatementProviders(providers []provider.FundamentalStatementsProvider) {
	s.fundamentalStatementProviders = append([]provider.FundamentalStatementsProvider(nil), providers...)
}

func fundamentalPeriodEnd(year, quarter int) string {
	return time.Date(year, time.Month(quarter*3+1), 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

func validateFundamentalsSnapshot(symbol string, year, quarter int, snapshot *model.FundamentalsSnapshot) error {
	return validateFundamentalsSnapshotAt(symbol, year, quarter, snapshot, platformtime.SystemClock{}.Now())
}

func validateFundamentalsSnapshotAt(symbol string, year, quarter int, snapshot *model.FundamentalsSnapshot, now time.Time) error {
	return validateFundamentalsSnapshotWithAuditAt(symbol, year, quarter, snapshot, now, true)
}

// validateFundamentalsSnapshotForPITAt 校验财务业务结构和来源时间，不把本地采集审计字段作为历史准入条件。
func validateFundamentalsSnapshotForPITAt(symbol string, year, quarter int, snapshot *model.FundamentalsSnapshot, now time.Time) error {
	return validateFundamentalsSnapshotWithAuditAt(symbol, year, quarter, snapshot, now, false)
}

func validateFundamentalsSnapshotWithAuditAt(
	symbol string, year, quarter int, snapshot *model.FundamentalsSnapshot, now time.Time, validateAudit bool,
) error {
	if snapshot == nil {
		return errors.New("fundamentals provider returned an empty snapshot")
	}
	got, err := normalize.NormalizeSymbol(snapshot.Symbol)
	if err != nil || got != symbol || snapshot.Year != year || snapshot.Quarter != quarter {
		return errors.New("fundamentals snapshot identity/period mismatch")
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) ||
		(validateAudit && snapshot.FetchedAt.IsZero()) {
		return errors.New("fundamentals source, source_version or required fetched_at is missing")
	}
	// 采集入口检查时钟异常；PIT 读取不以本地采集时间判断历史业务是否有效。
	if validateAudit && snapshot.FetchedAt.After(now.UTC().Add(5*time.Minute)) {
		return errors.New("fundamentals snapshot fetched_at is in the future")
	}
	// 六个标准指标分区始终必需；同花顺可额外返回三张独立财务报表。
	if len(snapshot.Sections) < 6 || len(snapshot.Sections) > 9 {
		return fmt.Errorf("fundamentals snapshot has %d sections, expected six indicator groups and up to three statement groups", len(snapshot.Sections))
	}
	allowed := map[string]bool{
		"profitability": true, "operating": true, "growth": true,
		"solvency": true, "cash_flow": true, "dupont": true,
		"income_statement": true, "balance_sheet": true, "cash_flow_statement": true,
	}
	standardCategories := []string{"profitability", "operating", "growth", "solvency", "cash_flow", "dupont"}
	seen := make(map[string]bool, len(snapshot.Sections))
	hasData, allValid := false, true
	today := now.In(marketLocation()).Format("2006-01-02")
	for _, section := range snapshot.Sections {
		if !allowed[section.Category] || seen[section.Category] {
			return fmt.Errorf("unsupported or duplicate fundamentals section %q", section.Category)
		}
		seen[section.Category] = true
		if (strings.TrimSpace(section.Source) == "") != (strings.TrimSpace(section.SourceVersion) == "") {
			return fmt.Errorf("fundamentals section %s has incomplete source attribution", section.Category)
		}
		if section.SourceVersion != "" && !hasIdentifiableSourceVersion(section.SourceVersion) {
			return fmt.Errorf("fundamentals section %s has invalid source_version", section.Category)
		}
		if validateAudit {
			if section.FetchedAt != nil && section.FetchedAt.After(now.Add(time.Minute)) {
				return fmt.Errorf("fundamentals section %s fetched_at is in the future", section.Category)
			}
			if section.SystemObservedAt != nil && section.SystemObservedAt.After(now.Add(time.Minute)) {
				return fmt.Errorf("fundamentals section %s system_observed_at is in the future", section.Category)
			}
			if section.FetchedAt != nil && section.SystemObservedAt != nil &&
				section.SystemObservedAt.Before(*section.FetchedAt) {
				return fmt.Errorf("fundamentals section %s was observed before it was fetched", section.Category)
			}
		}
		if len(section.Versions) > 0 {
			sectionSource, sectionSourceVersion := fundamentalSectionSource(snapshot, section)
			if sectionSource == "" || sectionSourceVersion == "" || !hasIdentifiableSourceVersion(sectionSourceVersion) {
				return fmt.Errorf("fundamentals section %s statement versions require identifiable source attribution", section.Category)
			}
		}
		sectionHasData := len(section.Metrics) > 0
		for _, version := range section.Versions {
			if len(version.Metrics) > 0 {
				sectionHasData = true
			}
		}
		if section.HasData != sectionHasData {
			return fmt.Errorf("fundamentals section %s has inconsistent has_data/metrics/versions", section.Category)
		}
		if section.QualityStatus != model.QualityValid && section.QualityStatus != model.QualityDegraded && section.QualityStatus != model.QualityUnknown {
			return fmt.Errorf("fundamentals section %s has unsupported quality %q", section.Category, section.QualityStatus)
		}
		if section.HasData {
			hasData = true
			if section.ReportDate != fundamentalPeriodEnd(year, quarter) {
				return fmt.Errorf("fundamentals section %s report date mismatches requested period", section.Category)
			}
			if section.ReportDate > today {
				return fmt.Errorf("fundamentals section %s report period is in the future", section.Category)
			}
			if section.PublicationDate == "" {
				if section.AvailableAt == nil && section.QualityStatus == model.QualityValid {
					return fmt.Errorf("fundamentals section %s cannot be valid without publication_date or available_at", section.Category)
				}
			} else {
				publicationDate, dateErr := time.Parse("2006-01-02", section.PublicationDate)
				if dateErr != nil || publicationDate.Format("2006-01-02") != section.PublicationDate {
					return fmt.Errorf("fundamentals section %s has invalid publication date", section.Category)
				}
				if section.PublicationDate < section.ReportDate {
					return fmt.Errorf("fundamentals section %s publication date precedes the report period end", section.Category)
				}
				if section.PublicationDate > today {
					return fmt.Errorf("fundamentals section %s publication date is in the future", section.Category)
				}
			}
			if section.AvailableAt != nil {
				if section.AvailableAt.IsZero() || section.AvailableAt.After(now.UTC()) {
					return fmt.Errorf("fundamentals section %s has invalid or future available_at", section.Category)
				}
				availableDate := section.AvailableAt.In(marketLocation()).Format("2006-01-02")
				if availableDate < section.ReportDate || (section.PublicationDate != "" && availableDate != section.PublicationDate) {
					return fmt.Errorf("fundamentals section %s available_at conflicts with report/publication date", section.Category)
				}
			}

			if section.QualityStatus != model.QualityValid {
				allValid = false
			}
		} else {
			allValid = false
		}
		if len(section.Versions) > 0 {
			if !isFundamentalStatementCategory(section.Category) ||
				section.ReportDate != fundamentalPeriodEnd(year, quarter) || section.ReportDate > today {
				return fmt.Errorf("fundamentals section %s has statement versions with invalid category/report date", section.Category)
			}
			if err := validateFundamentalStatementVersions(section, today); err != nil {
				return err
			}
		}
		seenMetricKeys := make(map[string]struct{}, len(section.Metrics))
		for _, metric := range section.Metrics {
			key := strings.TrimSpace(metric.Key)
			if key == "" || strings.TrimSpace(metric.Name) == "" || strings.TrimSpace(metric.Unit) == "" ||
				strings.TrimSpace(metric.SourceField) == "" || math.IsNaN(metric.Value) || math.IsInf(metric.Value, 0) {
				return fmt.Errorf("fundamentals section %s has invalid metric metadata/value", section.Category)
			}
			if _, exists := seenMetricKeys[key]; exists {
				return fmt.Errorf("fundamentals section %s has duplicate metric key %q", section.Category, key)
			}
			seenMetricKeys[key] = struct{}{}
		}
	}
	for _, category := range standardCategories {
		if !seen[category] {
			return fmt.Errorf("fundamentals snapshot is missing required indicator section %q", category)
		}
	}
	if snapshot.HasData != hasData {
		return errors.New("fundamentals snapshot has inconsistent has_data")
	}
	if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded && snapshot.QualityStatus != model.QualityUnknown {
		return fmt.Errorf("fundamentals snapshot has unsupported quality %q", snapshot.QualityStatus)
	}
	if snapshot.QualityStatus == model.QualityValid && (!hasData || !allValid) {
		return errors.New("fundamentals snapshot cannot be valid with missing/incomplete sections")
	}
	return nil
}

func isFundamentalStatementCategory(category string) bool {
	switch category {
	case "income_statement", "balance_sheet", "cash_flow_statement":
		return true
	default:
		return false
	}
}

func validateFundamentalStatementVersions(section model.FundamentalSection, today string) error {
	for _, version := range section.Versions {
		if !validFundamentalStatementReportType(version.ReportType) || strings.TrimSpace(version.VersionKey) == "" ||
			len(version.ContentHash) != 64 {
			return fmt.Errorf("fundamentals section %s has invalid statement version identity", section.Category)
		}
		if version.QualityStatus != model.QualityValid && version.QualityStatus != model.QualityDegraded && version.QualityStatus != model.QualityUnknown {
			return fmt.Errorf("fundamentals section %s statement version has unsupported quality %q", section.Category, version.QualityStatus)
		}
		for _, dateValue := range []struct{ name, value string }{
			{name: "announcement_date", value: version.AnnouncementDate},
			{name: "actual_announcement_date", value: version.ActualAnnouncementDate},
			{name: "publication_date", value: version.PublicationDate},
		} {
			if dateValue.value == "" {
				continue
			}
			parsed, dateErr := time.Parse("2006-01-02", dateValue.value)
			if dateErr != nil || parsed.Format("2006-01-02") != dateValue.value ||
				dateValue.value < section.ReportDate || dateValue.value > today {
				return fmt.Errorf("fundamentals section %s statement version has invalid %s", section.Category, dateValue.name)
			}
		}
		wantPublicationDate := version.ActualAnnouncementDate
		if wantPublicationDate == "" {
			wantPublicationDate = version.AnnouncementDate
		}
		if version.PublicationDate != wantPublicationDate {
			return fmt.Errorf("fundamentals section %s statement version publication date conflicts with source announcement dates", section.Category)
		}
		if version.PublicationDate == "" && version.QualityStatus == model.QualityValid {
			return fmt.Errorf("fundamentals section %s statement version cannot be valid without publication date", section.Category)
		}
		seenVersionMetricKeys := make(map[string]struct{}, len(version.Metrics))
		for _, metric := range version.Metrics {
			key := strings.TrimSpace(metric.Key)
			if key == "" || strings.TrimSpace(metric.Name) == "" || strings.TrimSpace(metric.Unit) == "" ||
				strings.TrimSpace(metric.SourceField) == "" || math.IsNaN(metric.Value) || math.IsInf(metric.Value, 0) {
				return fmt.Errorf("fundamentals section %s statement version has invalid metric metadata/value", section.Category)
			}
			if _, exists := seenVersionMetricKeys[key]; exists {
				return fmt.Errorf("fundamentals section %s statement version has duplicate metric key %q", section.Category, key)
			}
			seenVersionMetricKeys[key] = struct{}{}
		}
	}
	return nil
}

func fundamentalSectionHasUsableData(section model.FundamentalSection) bool {
	if len(section.Metrics) > 0 {
		return true
	}
	for _, version := range section.Versions {
		if len(version.Metrics) > 0 {
			return true
		}
	}
	return false
}

func validFundamentalStatementReportType(value string) bool {
	switch value {
	case "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12":
		return true
	default:
		return false
	}
}

func stampFundamentalSectionObservation(snapshot *model.FundamentalsSnapshot, observedAt time.Time) {
	if snapshot == nil || observedAt.IsZero() {
		return
	}
	for index := range snapshot.Sections {
		section := &snapshot.Sections[index]
		if strings.TrimSpace(section.Source) == "" && len(section.Versions) == 0 {
			continue
		}
		if section.FetchedAt == nil || section.FetchedAt.IsZero() {
			fetchedAt := observedAt.UTC()
			section.FetchedAt = &fetchedAt
		}
		if section.SystemObservedAt == nil || section.SystemObservedAt.IsZero() {
			observed := observedAt.UTC()
			section.SystemObservedAt = &observed
		}
	}
}

func fundamentalStatementSectionsFromSnapshot(snapshot *model.FundamentalsSnapshot, source string) []model.FundamentalSection {
	if snapshot == nil {
		return nil
	}
	sections := make([]model.FundamentalSection, 0, 3)
	for _, section := range snapshot.Sections {
		if !isFundamentalStatementCategory(section.Category) {
			continue
		}
		sectionSource, _ := fundamentalSectionSource(snapshot, section)
		if sectionSource == source {
			sections = append(sections, section)
		}
	}
	return sections
}

func hasFundamentalStatementProviderAttempt(snapshot *model.FundamentalsSnapshot, source string) bool {
	if snapshot == nil {
		return false
	}
	marker := "fundamental_statements_provider_attempted:" + source
	for _, reason := range snapshot.QualityReasons {
		if reason == marker {
			return true
		}
	}
	sections := fundamentalStatementSectionsFromSnapshot(snapshot, source)
	return len(sections) == 3
}

// attachFundamentalStatements 将独立报表 Provider 的版本并入已选 Fundamentals 快照。
// 六类指标仍遵循原 Provider 优先级；三大报表按自己的来源字段保留，不冒充快照主来源。
func (s *DataService) attachFundamentalStatements(
	ctx context.Context,
	snapshot *model.FundamentalsSnapshot,
	collected map[string][]model.FundamentalSection,
) error {
	if s == nil || snapshot == nil || len(s.fundamentalStatementProviders) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, statementProvider := range s.fundamentalStatementProviders {
		if err := ctx.Err(); err != nil {
			return err
		}
		source := statementProvider.Name()
		if hasFundamentalStatementProviderAttempt(snapshot, source) {
			continue
		}
		snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "fundamental_statements_provider_attempted:"+source)
		sections, found := collected[source]
		if !found {
			var err error
			sections, err = statementProvider.FetchFundamentalStatements(ctx, snapshot.Symbol, snapshot.Year, snapshot.Quarter)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				snapshot.QualityStatus = model.QualityDegraded
				snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "fundamental_statements_provider_failed:"+source)
				if s.logger != nil {
					s.logger.Warn("fundamental statements provider failed", "provider", source, "symbol", snapshot.Symbol,
						"year", snapshot.Year, "quarter", snapshot.Quarter, "error", err)
				}
				continue
			}
		}
		if len(sections) != 3 {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "fundamental_statements_provider_incomplete:"+source)
			continue
		}
		seenStatementCategories := make(map[string]struct{}, 3)
		invalidReason := ""
		expectedReportDate := fundamentalPeriodEnd(snapshot.Year, snapshot.Quarter)
		for _, statementSection := range sections {
			if !isFundamentalStatementCategory(statementSection.Category) {
				invalidReason = "unsupported_category"
				break
			}
			if _, duplicate := seenStatementCategories[statementSection.Category]; duplicate {
				invalidReason = "duplicate_category"
				break
			}
			seenStatementCategories[statementSection.Category] = struct{}{}
			if strings.TrimSpace(statementSection.Source) != source ||
				!hasIdentifiableSourceVersion(statementSection.SourceVersion) {
				invalidReason = "invalid_source_attribution"
				break
			}
			if statementSection.ReportDate != expectedReportDate {
				invalidReason = "unexpected_report_date"
				break
			}
		}
		if invalidReason == "" && len(seenStatementCategories) != 3 {
			invalidReason = "missing_statement_category"
		}
		if invalidReason != "" {
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "fundamental_statements_provider_invalid_response:"+source+":"+invalidReason)
			continue
		}
		before := *snapshot
		before.Sections = append([]model.FundamentalSection(nil), snapshot.Sections...)
		before.QualityReasons = append([]string(nil), snapshot.QualityReasons...)
		observedAt := s.nowUTC()
		for _, statementSection := range sections {
			if statementSection.FetchedAt == nil || statementSection.FetchedAt.IsZero() {
				fetchedAt := observedAt
				statementSection.FetchedAt = &fetchedAt
			}
			observed := observedAt
			statementSection.SystemObservedAt = &observed
			for _, sectionReason := range statementSection.QualityReasons {
				snapshot.QualityReasons = appendReason(snapshot.QualityReasons,
					"fundamental_statement_provider:"+source+":"+statementSection.Category+":"+sectionReason)
			}
			if len(statementSection.Versions) == 0 {
				snapshot.QualityStatus = model.QualityDegraded
				snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "fundamental_statement_section_unavailable:"+source+":"+statementSection.Category)
				if !hasSectionCategory(snapshot.Sections, statementSection.Category) {
					snapshot.Sections = append(snapshot.Sections, statementSection)
				}
				continue
			}
			replaced := false
			for index := range snapshot.Sections {
				if snapshot.Sections[index].Category == statementSection.Category {
					snapshot.Sections[index] = statementSection
					replaced = true
					break
				}
			}
			if !replaced {
				snapshot.Sections = append(snapshot.Sections, statementSection)
			}
			if statementSection.QualityStatus != model.QualityValid {
				snapshot.QualityStatus = model.QualityDegraded
			}
			if statementSection.HasData {
				snapshot.HasData = true
			}
		}
		if err := validateFundamentalsSnapshotAt(snapshot.Symbol, snapshot.Year, snapshot.Quarter, snapshot, s.nowUTC()); err != nil {
			*snapshot = before
			snapshot.QualityStatus = model.QualityDegraded
			snapshot.QualityReasons = appendReason(snapshot.QualityReasons, "fundamental_statements_provider_invalid_snapshot:"+source)
			if s.logger != nil {
				s.logger.Warn("fundamental statements snapshot rejected", "provider", source, "symbol", snapshot.Symbol,
					"year", snapshot.Year, "quarter", snapshot.Quarter, "error", err)
			}
			continue
		}
		if snapshot.QualityStatus == model.QualityUnknown && snapshot.HasData {
			snapshot.QualityStatus = model.QualityDegraded
		}
	}
	return nil
}

func hasSectionCategory(sections []model.FundamentalSection, category string) bool {
	for _, section := range sections {
		if section.Category == category {
			return true
		}
	}
	return false
}

func fundamentalsCacheTTL(snapshot *model.FundamentalsSnapshot) time.Duration {
	if snapshot == nil || !snapshot.HasData || snapshot.QualityStatus == model.QualityUnknown {
		return 5 * time.Minute
	}
	if snapshot.QualityStatus == model.QualityDegraded {
		return time.Hour
	}
	return 12 * time.Hour
}

// betterUnknownFundamentalsSnapshot 在回退耗尽后优先保留已填充分区与指标更多的财务候选；同覆盖时保留先注册的来源。
func betterUnknownFundamentalsSnapshot(candidate, current *model.FundamentalsSnapshot) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	if candidate.HasData != current.HasData {
		return candidate.HasData
	}
	type coverage struct {
		dataSections     int
		metricCount      int
		publicationDates int
	}
	score := func(snapshot *model.FundamentalsSnapshot) coverage {
		result := coverage{}
		for _, section := range snapshot.Sections {
			if section.HasData {
				result.dataSections++
			}
			result.metricCount += len(section.Metrics)
			if strings.TrimSpace(section.PublicationDate) != "" {
				result.publicationDates++
			}
		}
		return result
	}
	left, right := score(candidate), score(current)
	if left.dataSections != right.dataSections {
		return left.dataSections > right.dataSections
	}
	if left.metricCount != right.metricCount {
		return left.metricCount > right.metricCount
	}
	if left.publicationDates != right.publicationDates {
		return left.publicationDates > right.publicationDates
	}
	return false
}

func (s *DataService) Fundamentals(ctx context.Context, rawSymbol string, year, quarter int) (*model.FundamentalsSnapshot, bool, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, false, err
	}
	if year < 2007 || year > s.nowUTC().Year() {
		return nil, false, fmt.Errorf("fundamental year must be between 2007 and %d", s.nowUTC().Year())
	}
	if quarter < 1 || quarter > 4 {
		return nil, false, errors.New("fundamental quarter must be between 1 and 4")
	}
	periodEnd := fundamentalPeriodEnd(year, quarter)
	if periodEnd > s.nowUTC().In(marketLocation()).Format("2006-01-02") {
		return nil, false, errors.New("fundamental report period must not be in the future")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	key := fmt.Sprintf("md:v2:fundamentals:%s:%d:%d", symbol, year, quarter)
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.FundamentalsSnapshot
		if json.Unmarshal(data, &cached) == nil {
			cached.NormalizeInstantsUTC()
			if validateFundamentalsSnapshotAt(symbol, year, quarter, &cached, s.nowUTC()) == nil && !cached.FetchedAt.After(s.nowUTC()) {
				ttl := fundamentalsCacheTTL(&cached)
				cacheEligible := cached.QualityStatus != model.QualityUnknown
				if cached.QualityStatus == model.QualityUnknown {
					fallbackExhausted := false
					for _, reason := range cached.QualityReasons {
						if reason == "fundamentals_fallback_exhausted_without_confirmed_data" ||
							reason == "fundamentals_fallback_exhausted_without_usable_quality" {
							fallbackExhausted = true
							break
						}
					}
					// 多 Provider 场景忽略未记录回退耗尽标记的 unknown 缓存，让更可靠来源有机会刷新结果。
					cacheEligible = fallbackExhausted || len(s.fundamentalsProviders) <= 1
				}
				if cacheEligible && cacheEntryWithinTTL(cached.FetchedAt, ttl, s.nowUTC()) {
					needsStatementEnrichment := false
					for _, statementProvider := range s.fundamentalStatementProviders {
						if !hasFundamentalStatementProviderAttempt(&cached, statementProvider.Name()) {
							needsStatementEnrichment = true
							break
						}
					}
					if needsStatementEnrichment {
						if err := s.attachFundamentalStatements(ctx, &cached, nil); err != nil {
							return nil, false, err
						}
						if err := validateFundamentalsSnapshotAt(symbol, year, quarter, &cached, s.nowUTC()); err != nil {
							return nil, false, err
						}
						s.saveFundamentalsRevision(ctx, &cached)
						if payload, marshalErr := json.Marshal(cached); marshalErr == nil {
							if cacheErr := s.cache.Set(ctx, key, payload, fundamentalsCacheTTL(&cached)); cacheErr != nil {
								s.logger.Warn("fundamentals cache refresh failed", "symbol", symbol, "year", year, "quarter", quarter, "error", cacheErr)
							}
						}
					}
					return &cached, true, nil
				}
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("fundamentals cache read failed", "symbol", symbol, "year", year, "quarter", quarter, "error", cacheErr)
	}
	if len(s.fundamentalsProviders) == 0 {
		return nil, false, errors.New("no enabled fundamentals provider")
	}
	var failures []string
	var degradedCandidate *model.FundamentalsSnapshot
	var unknownCandidate *model.FundamentalsSnapshot
	collectedStatementSections := make(map[string][]model.FundamentalSection)
	for _, p := range s.fundamentalsProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		snapshot, fetchErr := p.FetchFundamentals(ctx, symbol, year, quarter)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot != nil && strings.TrimSpace(snapshot.Source) != "" && snapshot.Source != p.Name() {
			failures = append(failures, p.Name()+": fundamentals source does not match Provider.Name()")
			continue
		}
		if snapshot != nil {
			// fetched_at 是本服务收到 Provider 回包的时间，不能沿用上游传入值。
			snapshot.FetchedAt = s.nowUTC()
			snapshot.NormalizeInstantsUTC()
			stampFundamentalSectionObservation(snapshot, s.nowUTC())
		}
		if err := validateFundamentalsSnapshotAt(symbol, year, quarter, snapshot, s.nowUTC()); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if statementSections := fundamentalStatementSectionsFromSnapshot(snapshot, p.Name()); len(statementSections) > 0 {
			collectedStatementSections[p.Name()] = statementSections
		}
		if !snapshot.HasData || snapshot.QualityStatus == model.QualityUnknown {
			// Unknown-quality metrics may lack a provable publication date; keep them as a final candidate,
			// but allow later providers to return a point-in-time safer snapshot first.
			if betterUnknownFundamentalsSnapshot(snapshot, unknownCandidate) {
				unknownCandidate = snapshot
			}
			if !snapshot.HasData {
				failures = append(failures, p.Name()+": no report-period metrics")
			} else {
				failures = append(failures, p.Name()+": fundamentals quality is unknown")
			}
			continue
		}
		if snapshot.QualityStatus == model.QualityDegraded {
			// 降级快照仅作为兜底候选；继续尝试后续 Provider，优先取得 PIT 证据更完整的 valid 快照。
			if betterUnknownFundamentalsSnapshot(snapshot, degradedCandidate) {
				degradedCandidate = snapshot
			}
			failures = append(failures, p.Name()+": fundamentals quality is degraded")
			continue
		}
		if err := s.attachFundamentalStatements(ctx, snapshot, collectedStatementSections); err != nil {
			return nil, false, err
		}
		if err := validateFundamentalsSnapshotAt(symbol, year, quarter, snapshot, s.nowUTC()); err != nil {
			return nil, false, err
		}
		s.saveFundamentalsRevision(ctx, snapshot)
		payload, err := json.Marshal(snapshot)
		if err != nil {
			s.logger.Warn("fundamentals cache encode failed", "symbol", symbol, "year", year, "quarter", quarter, "error", err)
		} else {
			ttl := fundamentalsCacheTTL(snapshot)
			if cacheErr := s.cache.Set(ctx, key, payload, ttl); cacheErr != nil {
				s.logger.Warn("fundamentals cache write failed", "symbol", symbol, "year", year, "quarter", quarter, "error", cacheErr)
			}
		}
		return snapshot, false, nil
	}
	if degradedCandidate != nil {
		if err := s.attachFundamentalStatements(ctx, degradedCandidate, collectedStatementSections); err != nil {
			return nil, false, err
		}
		if err := validateFundamentalsSnapshotAt(symbol, year, quarter, degradedCandidate, s.nowUTC()); err != nil {
			return nil, false, err
		}
		s.saveFundamentalsRevision(ctx, degradedCandidate)
		if payload, err := json.Marshal(degradedCandidate); err == nil {
			if cacheErr := s.cache.Set(ctx, key, payload, fundamentalsCacheTTL(degradedCandidate)); cacheErr != nil {
				s.logger.Warn("fundamentals degraded cache write failed", "symbol", symbol, "year", year, "quarter", quarter, "error", cacheErr)
			}
		}
		return degradedCandidate, false, nil
	}
	if unknownCandidate != nil {
		unknownCandidate.QualityStatus = model.QualityUnknown
		if unknownCandidate.HasData {
			unknownCandidate.QualityReasons = appendReason(unknownCandidate.QualityReasons, "fundamentals_fallback_exhausted_without_usable_quality")
		} else {
			unknownCandidate.QualityReasons = appendReason(unknownCandidate.QualityReasons, "fundamentals_fallback_exhausted_without_confirmed_data")
		}
		if err := s.attachFundamentalStatements(ctx, unknownCandidate, collectedStatementSections); err != nil {
			return nil, false, err
		}
		if err := validateFundamentalsSnapshotAt(symbol, year, quarter, unknownCandidate, s.nowUTC()); err != nil {
			return nil, false, err
		}
		s.saveFundamentalsRevision(ctx, unknownCandidate)
		if payload, err := json.Marshal(unknownCandidate); err == nil {
			if cacheErr := s.cache.Set(ctx, key, payload, fundamentalsCacheTTL(unknownCandidate)); cacheErr != nil {
				s.logger.Warn("fundamentals unknown cache write failed", "symbol", symbol, "year", year, "quarter", quarter, "error", cacheErr)
			}
		}
		return unknownCandidate, false, nil
	}
	return nil, false, fmt.Errorf("all fundamentals providers failed: %s", strings.Join(failures, "; "))
}

var (
	ErrFundamentalsAsOfUnavailable = errors.New("fundamentals point-in-time storage is not enabled")
	ErrFundamentalsAsOfNotFound    = errors.New("no usable fundamentals revision was available by the requested research cutoff")
	ErrFundamentalsAsOfAmbiguous   = errors.New("fundamentals source revision is ambiguous at the requested research cutoff")
)

func (s *DataService) saveFundamentalsRevision(ctx context.Context, snapshot *model.FundamentalsSnapshot) {
	if s == nil || s.store == nil || snapshot == nil {
		return
	}
	if err := s.store.SaveFundamentals(ctx, snapshot); err != nil && s.logger != nil {
		s.logger.Warn("fundamentals revision write failed", "symbol", snapshot.Symbol, "year", snapshot.Year,
			"quarter", snapshot.Quarter, "source", snapshot.Source, "error", err)
	}
}

// FundamentalsAsOf 只读取本地修订记录，不调用实时 Provider。
// FetchedAt/SystemObservedAt/recorded_at 仅作审计；历史准入和版本优先级按各财务分区的来源业务可用时间判断。
func (s *DataService) FundamentalsAsOf(ctx context.Context, rawSymbol string, year, quarter int, asOf time.Time) (*model.FundamentalsSnapshot, error) {
	// 先检查接收者，避免 nil 服务在调用 nowUTC 等方法时触发 panic。
	if s == nil {
		return nil, ErrFundamentalsAsOfUnavailable
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if year < 2007 || year > s.nowUTC().Year() || quarter < 1 || quarter > 4 {
		return nil, errors.New("fundamental report year/quarter is invalid")
	}
	if asOf.IsZero() || asOf.After(s.nowUTC()) {
		return nil, errors.New("fundamentals as_of must be a valid non-future timestamp")
	}
	asOf = asOf.UTC()
	if fundamentalPeriodEnd(year, quarter) > s.nowUTC().In(marketLocation()).Format("2006-01-02") {
		return nil, errors.New("fundamental report period must not be in the future")
	}
	if s.store == nil {
		return nil, ErrFundamentalsAsOfUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	snapshots, err := s.store.ListFundamentalsAsOf(ctx, symbol, year, quarter, asOf)
	if err != nil {
		return nil, wrapPITStorageFailure(err)
	}
	// 同一来源后续采集可能不再返回早期公告行；把 append-only 快照中曾保存的报表版本合并后再按 cutoff 过滤。
	statementVersionConflicts := mergeFundamentalStatementVersions(snapshots, symbol, year, quarter, s.nowUTC())
	var best *model.FundamentalsSnapshot
	bestScore := -1
	var bestAvailableAt time.Time
	var bestSectionsFingerprint string
	ambiguousBest := false
	// 同一来源任何有效修订中缺少业务时间的分区，都不能从该来源的旧版本回填；
	// 先汇总受影响分区，再对该来源的每个候选版本统一屏蔽这些分区。
	unknownSectionsBySource := make(map[string]map[string]struct{})
	for index := range snapshots {
		candidate := &snapshots[index]
		candidate.NormalizeInstantsUTC()
		if validateFundamentalsSnapshotForPITAt(symbol, year, quarter, candidate, s.nowUTC()) != nil || !candidate.HasData {
			continue
		}
		for _, section := range candidate.Sections {
			if !section.HasData {
				continue
			}
			sectionSource, sectionSourceVersion := fundamentalSectionSource(candidate, section)
			sectionKey := sectionSource + "\x00" + sectionSourceVersion + "\x00" + section.Category
			if statementVersionConflicts[sectionKey] {
				blocked := unknownSectionsBySource[sectionSource]
				if blocked == nil {
					blocked = make(map[string]struct{})
					unknownSectionsBySource[sectionSource] = blocked
				}
				blocked[section.Category] = struct{}{}
				continue
			}
			unknownStatementVersion := false
			for _, version := range section.Versions {
				if len(version.Metrics) > 0 && strings.TrimSpace(version.PublicationDate) == "" {
					unknownStatementVersion = true
					break
				}
			}
			if unknownStatementVersion {
				blocked := unknownSectionsBySource[sectionSource]
				if blocked == nil {
					blocked = make(map[string]struct{})
					unknownSectionsBySource[sectionSource] = blocked
				}
				// 同一报表类别存在公开日期未知的内容版本时，不允许从该来源更早版本回退。
				blocked[section.Category] = struct{}{}
				continue
			}
			hasPublicationTime := section.AvailableAt != nil || strings.TrimSpace(section.PublicationDate) != ""
			if len(section.Versions) > 0 {
				// 多版本报表的来源日期逐条保存在 Versions；主展示类型缺失不代表来源日期未知。
				hasPublicationTime = true
			}
			// 有些来源虽然返回 pubDate，但接口只保留修正后的最新内容，pubDate 并非该内容版本的更正时间。
			// 这种分区必须与完全缺少发布时间的分区一样，阻止同来源旧版本回填。
			if hasPublicationTime && !fundamentalsSectionRevisionTimeUnknown(section) {
				continue
			}
			blocked := unknownSectionsBySource[sectionSource]
			if blocked == nil {
				blocked = make(map[string]struct{})
				unknownSectionsBySource[sectionSource] = blocked
			}
			blocked[section.Category] = struct{}{}
		}
	}
	for index := range snapshots {
		candidate := &snapshots[index]
		candidate.NormalizeInstantsUTC()
		// SystemObservedAt/RecordedAt 是本地审计信息；缺失或晚于 cutoff 都不能改变来源业务时间准入。
		if validateFundamentalsSnapshotForPITAt(symbol, year, quarter, candidate, s.nowUTC()) != nil ||
			!candidate.HasData ||
			candidate.QualityStatus == model.QualityUnknown {
			continue
		}
		filtered, _ := filterFundamentalsSnapshotAsOf(candidate, asOf)
		if filtered == nil {
			continue
		}
		filtered.HasData = false
		unknownSourceExcluded := false
		for sectionIndex := range filtered.Sections {
			section := &filtered.Sections[sectionIndex]
			sectionSource, _ := fundamentalSectionSource(candidate, *section)
			if blocked := unknownSectionsBySource[sectionSource]; len(blocked) > 0 {
				if _, unavailable := blocked[section.Category]; unavailable {
					section.HasData = false
					section.Metrics = []model.FundamentalMetric{}
					section.Versions = nil
					section.QualityStatus = model.QualityUnknown
					section.QualityReasons = appendReason(section.QualityReasons, "pit_section_excluded_source_revision_time_unknown")
					unknownSourceExcluded = true
				}
			}
			if section.HasData && fundamentalSectionHasUsableData(*section) {
				filtered.HasData = true
			}
		}
		if filtered.HasData && unknownSourceExcluded {
			filtered.QualityStatus = model.QualityDegraded
			filtered.QualityReasons = appendReason(filtered.QualityReasons, "pit_excluded_source_revision_time_unknown_sections")
		}
		if !filtered.HasData {
			continue
		}
		availableAt, hasBusinessTime := fundamentalsSnapshotBusinessAvailableAt(filtered)
		if !hasBusinessTime {
			continue
		}
		score := 0
		if filtered.QualityStatus == model.QualityValid {
			score = 2
		} else if filtered.QualityStatus == model.QualityDegraded {
			score = 1
		}
		sectionsFingerprint := fundamentalsBusinessFingerprint(filtered.Sections)
		currentSource := ""
		if best != nil {
			currentSource = best.Source
		}
		// 同一来源的版本必须先按来源业务可用时间排序，质量等级不能让旧版本覆盖新修订。
		if preferPITSourceRevision(candidate.Source, availableAt, score, currentSource, bestAvailableAt, bestScore) {
			best, bestScore = filtered, score
			bestAvailableAt = availableAt
			bestSectionsFingerprint = sectionsFingerprint
			ambiguousBest = false
			continue
		}
		// 同一来源同一业务时间，或不同来源同质量/同业务时间，都是并列候选。
		// 内容不同则不能让 Repository 的 recorded_at 排序替我们选版本。
		if best == nil || !samePITSourceRevisionPriority(candidate.Source, availableAt, score,
			best.Source, bestAvailableAt, bestScore) {
			continue
		}
		if sectionsFingerprint != bestSectionsFingerprint {
			ambiguousBest = true
			continue
		}
		// 内容相同时只用质量和稳定来源名消除展示差异，不把入库先后变成业务优先级。
		if (candidate.Source == best.Source && score > bestScore) ||
			(candidate.Source != best.Source && candidate.Source < best.Source) {
			best, bestScore, bestAvailableAt = filtered, score, availableAt
			bestSectionsFingerprint = sectionsFingerprint
		}
	}
	if ambiguousBest {
		return nil, ErrFundamentalsAsOfAmbiguous
	}
	if best == nil {
		if len(unknownSectionsBySource) > 0 {
			return nil, fmt.Errorf("%w: source_business_available_time_unknown", ErrFundamentalsAsOfAmbiguous)
		}
		return nil, ErrFundamentalsAsOfNotFound
	}
	return best, nil
}

// fundamentalsBusinessFingerprint 只比较财务业务内容与来源业务时间，不把质量标签当作内容修订。
func fundamentalSectionSource(snapshot *model.FundamentalsSnapshot, section model.FundamentalSection) (string, string) {
	source := strings.TrimSpace(section.Source)
	sourceVersion := strings.TrimSpace(section.SourceVersion)
	if source == "" && snapshot != nil {
		source = strings.TrimSpace(snapshot.Source)
	}
	if sourceVersion == "" && snapshot != nil {
		sourceVersion = strings.TrimSpace(snapshot.SourceVersion)
	}
	return source, sourceVersion
}

// mergeFundamentalStatementVersions 将 append-only 本地快照中曾经观察到的来源报表行合并到每个候选快照。
//
// Tushare 当前接口可能只返回某个 report_type 的当前行；后续抓取不能抹掉本地已保存的早期来源行。
// 同一复合来源身份出现不同内容时不按本地 RecordedAt 选择，整类报表在 PIT 中失败关闭。
func mergeFundamentalStatementVersions(
	snapshots []model.FundamentalsSnapshot,
	symbol string,
	year, quarter int,
	now time.Time,
) map[string]bool {
	versionsBySection := make(map[string]map[string]model.FundamentalStatementVersion)
	conflicts := make(map[string]bool)
	for index := range snapshots {
		candidate := &snapshots[index]
		candidate.NormalizeInstantsUTC()
		if validateFundamentalsSnapshotForPITAt(symbol, year, quarter, candidate, now) != nil {
			continue
		}
		for _, section := range candidate.Sections {
			if len(section.Versions) == 0 {
				continue
			}
			sectionSource, sectionSourceVersion := fundamentalSectionSource(candidate, section)
			sectionKey := sectionSource + "\x00" + sectionSourceVersion + "\x00" + section.Category
			versions := versionsBySection[sectionKey]
			if versions == nil {
				versions = make(map[string]model.FundamentalStatementVersion)
				versionsBySection[sectionKey] = versions
			}
			for _, version := range section.Versions {
				if version.VersionKey == "" {
					conflicts[sectionKey] = true
					continue
				}
				if previous, exists := versions[version.VersionKey]; exists {
					if previous.ContentHash != version.ContentHash {
						conflicts[sectionKey] = true
					}
					continue
				}
				versions[version.VersionKey] = version
			}
		}
	}
	for index := range snapshots {
		candidate := &snapshots[index]
		for sectionIndex := range candidate.Sections {
			section := &candidate.Sections[sectionIndex]
			sectionSource, sectionSourceVersion := fundamentalSectionSource(candidate, *section)
			sectionKey := sectionSource + "\x00" + sectionSourceVersion + "\x00" + section.Category
			versions := versionsBySection[sectionKey]
			if len(versions) == 0 {
				continue
			}
			merged := make([]model.FundamentalStatementVersion, 0, len(versions))
			section.HasData = false
			for _, version := range versions {
				merged = append(merged, version)
				if len(version.Metrics) > 0 {
					section.HasData = true
				}
			}
			sort.Slice(merged, func(i, j int) bool {
				if merged[i].ReportType != merged[j].ReportType {
					return merged[i].ReportType < merged[j].ReportType
				}
				if merged[i].PublicationDate != merged[j].PublicationDate {
					return merged[i].PublicationDate < merged[j].PublicationDate
				}
				return merged[i].VersionKey < merged[j].VersionKey
			})
			section.Versions = merged
		}
	}
	return conflicts
}

func fundamentalsBusinessFingerprint(sections []model.FundamentalSection) string {
	type metricBusinessValue struct {
		Key   string  `json:"key"`
		Value float64 `json:"value"`
		Unit  string  `json:"unit"`
	}
	type sectionBusinessValue struct {
		Category        string                              `json:"category"`
		ReportDate      string                              `json:"report_date"`
		PublicationDate string                              `json:"publication_date"`
		AvailableAt     *time.Time                          `json:"available_at,omitempty"`
		HasData         bool                                `json:"has_data"`
		Metrics         []metricBusinessValue               `json:"metrics"`
		Versions        []model.FundamentalStatementVersion `json:"versions,omitempty"`
	}
	normalized := make([]sectionBusinessValue, 0, len(sections))
	for _, section := range sections {
		value := sectionBusinessValue{
			Category: section.Category, ReportDate: section.ReportDate,
			PublicationDate: section.PublicationDate, AvailableAt: section.AvailableAt,
			HasData: section.HasData, Metrics: make([]metricBusinessValue, 0, len(section.Metrics)),
			Versions: append([]model.FundamentalStatementVersion(nil), section.Versions...),
		}
		for _, metric := range section.Metrics {
			value.Metrics = append(value.Metrics, metricBusinessValue{Key: metric.Key, Value: metric.Value, Unit: metric.Unit})
		}
		sort.Slice(value.Metrics, func(i, j int) bool { return value.Metrics[i].Key < value.Metrics[j].Key })
		normalized = append(normalized, value)
	}
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].Category < normalized[j].Category })
	payload, err := json.Marshal(normalized)
	if err != nil {
		return "invalid-fundamentals-business-payload"
	}
	return string(payload)
}

// fundamentalsSnapshotBusinessAvailableAt 返回已过滤财务分区中最晚的来源业务可用时间。
// 精确 AvailableAt 优先；只有披露日期时采用当日收盘边界，绝不使用 FetchedAt/recorded_at。
// fundamentalsSectionRevisionTimeUnknown 判断来源是否明确声明无法证明当前内容版本的公开时间。
func fundamentalsSectionRevisionTimeUnknown(section model.FundamentalSection) bool {
	for _, reason := range section.QualityReasons {
		if reason == "source_revision_time_unknown" {
			return true
		}
	}
	return false
}

func fundamentalsSnapshotBusinessAvailableAt(snapshot *model.FundamentalsSnapshot) (time.Time, bool) {
	if snapshot == nil {
		return time.Time{}, false
	}
	var latest time.Time
	for _, section := range snapshot.Sections {
		if !section.HasData {
			continue
		}
		if len(section.Versions) > 0 {
			for _, version := range section.Versions {
				if len(version.Metrics) == 0 {
					continue
				}
				date, err := time.Parse("2006-01-02", strings.TrimSpace(version.PublicationDate))
				if err != nil {
					return time.Time{}, false
				}
				available := time.Date(date.Year(), date.Month(), date.Day(), 23, 59, 59, 0, marketLocation()).UTC()
				if latest.IsZero() || available.After(latest) {
					latest = available
				}
			}
			continue
		}
		var available time.Time
		if section.AvailableAt != nil && !section.AvailableAt.IsZero() {
			available = section.AvailableAt.UTC()
		} else {
			date, err := time.Parse("2006-01-02", strings.TrimSpace(section.PublicationDate))
			if err != nil {
				return time.Time{}, false
			}
			available = time.Date(date.Year(), date.Month(), date.Day(), 23, 59, 59, 0, marketLocation()).UTC()
		}
		if latest.IsZero() || available.After(latest) {
			latest = available
		}
	}
	return latest, !latest.IsZero()
}

func filterFundamentalsSnapshotAsOf(snapshot *model.FundamentalsSnapshot, asOf time.Time) (*model.FundamentalsSnapshot, bool) {
	if snapshot == nil || asOf.IsZero() {
		return nil, false
	}
	asOfDate := asOf.In(marketLocation()).Format("2006-01-02")
	endOfDay := asOf.In(marketLocation()).Format("15:04:05") == "23:59:59"
	filtered := *snapshot
	filtered.Sections = make([]model.FundamentalSection, 0, len(snapshot.Sections))
	hasUsableData, excludedSection := false, false
	for _, original := range snapshot.Sections {
		section := original
		if len(section.Versions) > 0 {
			eligible := make([]model.FundamentalStatementVersion, 0, len(section.Versions))
			for _, version := range section.Versions {
				publicationDate := strings.TrimSpace(version.PublicationDate)
				if publicationDate == "" {
					if len(version.Metrics) > 0 {
						excludedSection = true
					}
					continue
				}
				// 截止点之后的版本属于正常 PIT 排除，不应反向降低截止点前有效版本的质量。
				if publicationDate > asOfDate || (publicationDate == asOfDate && !endOfDay) {
					continue
				}
				eligible = append(eligible, version)
			}
			section.Versions = eligible
			section.Metrics = []model.FundamentalMetric{}
			section.ReportType, section.CompanyType, section.EndType = "", "", ""
			section.AnnouncementDate, section.ActualAnnouncementDate, section.PublicationDate, section.VersionKey = "", "", "", ""
			section.HasData = false
			section.QualityStatus = model.QualityValid
			section.QualityReasons = nil
			for _, version := range eligible {
				if version.QualityStatus != model.QualityValid {
					section.QualityStatus = model.QualityDegraded
				}
				for _, reason := range version.QualityReasons {
					section.QualityReasons = appendReason(section.QualityReasons, reason)
				}
			}
			var selected *model.FundamentalStatementVersion
			ambiguousPreferred := false
			for index := range eligible {
				version := &eligible[index]
				if len(version.Metrics) == 0 {
					continue
				}
				section.HasData = true
				if version.ReportType != section.PreferredReportType {
					continue
				}
				if selected == nil || version.PublicationDate > selected.PublicationDate {
					selected = version
					ambiguousPreferred = false
					continue
				}
				if version.PublicationDate == selected.PublicationDate && version.ContentHash != selected.ContentHash {
					ambiguousPreferred = true
				}
			}
			if selected != nil && !ambiguousPreferred {
				section.ReportType = selected.ReportType
				section.CompanyType = selected.CompanyType
				section.EndType = selected.EndType
				section.AnnouncementDate = selected.AnnouncementDate
				section.ActualAnnouncementDate = selected.ActualAnnouncementDate
				section.PublicationDate = selected.PublicationDate
				section.VersionKey = selected.VersionKey
				section.Metrics = append([]model.FundamentalMetric(nil), selected.Metrics...)
			} else if ambiguousPreferred {
				section.QualityStatus = model.QualityDegraded
				section.QualityReasons = appendReason(section.QualityReasons, "pit_statement_preferred_version_ambiguous")
				excludedSection = true
			} else if section.HasData {
				section.QualityStatus = model.QualityDegraded
				section.QualityReasons = appendReason(section.QualityReasons, "pit_statement_preferred_report_type_not_available")
				excludedSection = true
			}
			if !section.HasData {
				section.QualityStatus = model.QualityUnknown
				section.QualityReasons = appendReason(section.QualityReasons, "pit_no_statement_version_available")
			}
			if section.HasData {
				hasUsableData = true
			}
			filtered.Sections = append(filtered.Sections, section)
			continue
		}
		if section.HasData {
			availableBeforeAsOf := false
			if section.AvailableAt != nil && !section.AvailableAt.IsZero() {
				// 精确披露时间允许同一自然日内进行 PIT 判断，边界采用闭区间。
				availableBeforeAsOf = !section.AvailableAt.After(asOf)
			} else {
				// 日期精度只能在明确的收盘后截止点纳入同日披露，盘中不得推测公开时刻。
				publicationDate := strings.TrimSpace(section.PublicationDate)
				availableBeforeAsOf = publicationDate != "" && (publicationDate < asOfDate || (endOfDay && publicationDate == asOfDate))
			}
			if !availableBeforeAsOf {
				section.HasData = false
				section.Metrics = []model.FundamentalMetric{}
				section.QualityStatus = model.QualityUnknown
				section.QualityReasons = appendReason(section.QualityReasons, "pit_section_excluded_available_at_not_proven_before_as_of")
				excludedSection = true
			}
		}
		if section.HasData && fundamentalSectionHasUsableData(section) {
			hasUsableData = true
		}
		filtered.Sections = append(filtered.Sections, section)
	}
	filtered.HasData = hasUsableData
	if excludedSection {
		filtered.QualityStatus = model.QualityDegraded
		filtered.QualityReasons = appendReason(filtered.QualityReasons, "pit_excluded_undated_or_not_yet_proven_publication_section")
	}
	return &filtered, hasUsableData
}
