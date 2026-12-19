package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

func (s *DataService) SetValuationProviders(providers []provider.ValuationProvider) {
	s.valuationProviders = append([]provider.ValuationProvider(nil), providers...)
}

func (s *DataService) ValuationProviders() []provider.ValuationProvider {
	return append([]provider.ValuationProvider(nil), s.valuationProviders...)
}

func validateValuationSnapshot(requested []string, snapshot *model.ValuationSnapshot) error {
	return validateValuationSnapshotAt(requested, snapshot, platformtime.SystemClock{}.Now())
}

func validateValuationSnapshotAt(requested []string, snapshot *model.ValuationSnapshot, now time.Time) error {
	return validateValuationSnapshotWithAuditAt(requested, snapshot, now, true)
}

// validateValuationSnapshotForPITAt 只校验来源业务时间与估值内容，不让本地采集审计字段阻断历史读取。
func validateValuationSnapshotForPITAt(requested []string, snapshot *model.ValuationSnapshot, now time.Time) error {
	return validateValuationSnapshotWithAuditAt(requested, snapshot, now, false)
}

func validateValuationSnapshotWithAuditAt(requested []string, snapshot *model.ValuationSnapshot, now time.Time, validateAudit bool) error {
	if snapshot == nil {
		return errors.New("valuation provider returned an empty snapshot")
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) ||
		(validateAudit && snapshot.FetchedAt.IsZero()) {
		return errors.New("valuation snapshot source, source_version or required fetched_at is missing")
	}
	if validateAudit && snapshot.FetchedAt.After(now.Add(5*time.Minute)) {
		return errors.New("valuation snapshot fetched_at is in the future")
	}
	if snapshot.ProviderReportDate != "" {
		reportDate, dateErr := time.Parse("2006-01-02", snapshot.ProviderReportDate)
		if dateErr != nil || reportDate.Format("2006-01-02") != snapshot.ProviderReportDate {
			return errors.New("valuation snapshot provider_report_date is invalid")
		}
		today := now.In(marketLocation()).Format("2006-01-02")
		if snapshot.ProviderReportDate > today {
			return fmt.Errorf("valuation snapshot provider_report_date %s is in the future (China market date %s)", snapshot.ProviderReportDate, today)
		}
	}
	if snapshot.ProviderTimestamp != nil {
		if snapshot.ProviderTimestamp.IsZero() {
			return errors.New("valuation snapshot provider_timestamp is zero")
		}
		if snapshot.ProviderTimestamp.After(now.Add(60 * time.Second)) {
			return errors.New("valuation snapshot provider_timestamp is in the future")
		}
	}
	// ProviderReportDate 是来源业务日期；精确更新时间不能早于它，否则不能用该时间戳提前放行历史快照。
	if snapshot.ProviderTimestamp != nil && snapshot.ProviderReportDate != "" &&
		snapshot.ProviderTimestamp.In(marketLocation()).Format("2006-01-02") < snapshot.ProviderReportDate {
		return errors.New("valuation snapshot provider_timestamp precedes provider_report_date")
	}
	if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded && snapshot.QualityStatus != model.QualityUnknown {
		return fmt.Errorf("valuation snapshot quality %q is unsupported", snapshot.QualityStatus)
	}
	if snapshot.Total != len(snapshot.Items) {
		return errors.New("valuation snapshot total does not match items")
	}
	if len(snapshot.RequestedSymbols) != len(requested) {
		return errors.New("valuation snapshot requested-symbol count mismatch")
	}
	expected := make(map[string]struct{}, len(requested))
	for index, symbol := range requested {
		expected[symbol] = struct{}{}
		if snapshot.RequestedSymbols[index] != symbol {
			return errors.New("valuation snapshot request order/identity mismatch")
		}
	}
	seen := make(map[string]struct{}, len(snapshot.Items))
	hasDegradation := len(snapshot.MissingSymbols) > 0 || snapshot.ProviderTimestamp == nil || snapshot.ProviderReportDate == ""
	for _, item := range snapshot.Items {
		symbol, err := normalize.NormalizeSymbol(item.Symbol)
		if err != nil || symbol != item.Symbol {
			return fmt.Errorf("valuation item has invalid/noncanonical symbol %q", item.Symbol)
		}
		if _, ok := expected[symbol]; !ok {
			return fmt.Errorf("valuation provider returned unrequested symbol %q", symbol)
		}
		if _, duplicate := seen[symbol]; duplicate {
			return fmt.Errorf("valuation provider returned duplicate symbol %q", symbol)
		}
		seen[symbol] = struct{}{}
		if item.Code != strings.Split(symbol, ".")[0] || strings.TrimSpace(item.Source) == "" ||
			item.Source != snapshot.Source || item.SourceVersion != snapshot.SourceVersion ||
			(validateAudit && item.FetchedAt.IsZero()) {
			return fmt.Errorf("valuation item %s has inconsistent identity/source/version metadata", symbol)
		}
		if validateAudit && item.FetchedAt.After(now.Add(5*time.Minute)) {
			return fmt.Errorf("valuation item %s fetched_at is in the future", symbol)
		}
		if item.QualityStatus != model.QualityValid && item.QualityStatus != model.QualityDegraded {
			return fmt.Errorf("valuation item %s has unsupported quality %q", symbol, item.QualityStatus)
		}
		for _, value := range []*float64{
			item.PETTM, item.PEMRQ, item.PEStatic, item.PBMRQ, item.PSTTM, item.PCFTTM,
			item.TurnoverRatePercent, item.FloatTurnoverRatePercent, item.VolumeRatio,
			item.DividendYieldPercent, item.DividendYieldTTMPercent,
		} {
			if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
				return fmt.Errorf("valuation item %s has non-finite metric", symbol)
			}
		}

		// 比例类估值字段按经济含义只能是非负数；PE/PB 等估值倍数不在此列。
		for _, metric := range []struct {
			name  string
			value *float64
		}{
			{name: "turnover_rate", value: item.TurnoverRatePercent},
			{name: "turnover_rate_f", value: item.FloatTurnoverRatePercent},
			{name: "volume_ratio", value: item.VolumeRatio},
			{name: "dv_ratio", value: item.DividendYieldPercent},
			{name: "dv_ttm", value: item.DividendYieldTTMPercent},
		} {
			if metric.value != nil && *metric.value < 0 {
				return fmt.Errorf("valuation item %s has negative %s", symbol, metric.name)
			}
		}
		if item.QualityStatus != model.QualityValid {
			hasDegradation = true
		}
	}
	missing := make(map[string]struct{}, len(snapshot.MissingSymbols))
	for _, symbol := range snapshot.MissingSymbols {
		if _, ok := expected[symbol]; !ok {
			return fmt.Errorf("valuation snapshot marks unrequested symbol %q as missing", symbol)
		}
		if _, alsoReturned := seen[symbol]; alsoReturned {
			return fmt.Errorf("valuation snapshot both returned and marked missing symbol %q", symbol)
		}
		if _, duplicate := missing[symbol]; duplicate {
			return fmt.Errorf("valuation snapshot has duplicate missing symbol %q", symbol)
		}
		missing[symbol] = struct{}{}
	}
	if len(seen)+len(missing) != len(requested) {
		return errors.New("valuation snapshot returned/missing symbol count does not match request")
	}
	if hasDegradation && snapshot.QualityStatus == model.QualityValid {
		return errors.New("valuation snapshot claims valid quality despite missing/stale fields")
	}
	return nil
}

// betterUnknownValuationSnapshot 判断哪个未知质量快照保留的信息更多；同覆盖时优先较早的 Provider。
func betterUnknownValuationSnapshot(candidate, current *model.ValuationSnapshot) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	if len(candidate.Items) != len(current.Items) {
		return len(candidate.Items) > len(current.Items)
	}
	metricCount := func(snapshot *model.ValuationSnapshot) int {
		count := 0
		for _, item := range snapshot.Items {
			for _, value := range []*float64{
				item.PETTM, item.PEMRQ, item.PEStatic, item.PBMRQ, item.PSTTM, item.PCFTTM,
				item.TurnoverRatePercent, item.FloatTurnoverRatePercent, item.VolumeRatio,
				item.DividendYieldPercent, item.DividendYieldTTMPercent,
			} {
				if value != nil {
					count++
				}
			}
		}
		return count
	}
	return metricCount(candidate) > metricCount(current)
}

func normalizeValuationSymbols(rawSymbols []string) ([]string, error) {
	if len(rawSymbols) == 0 || len(rawSymbols) > 100 {
		return nil, errors.New("valuation request must contain 1..100 raw symbol tokens")
	}
	symbols := make([]string, 0, len(rawSymbols))
	seen := make(map[string]struct{}, len(rawSymbols))
	for _, rawSymbol := range rawSymbols {
		symbol, err := normalize.NormalizeSymbol(strings.TrimSpace(rawSymbol))
		if err != nil {
			return nil, err
		}
		parts := strings.Split(symbol, ".")
		if len(parts) != 2 || (parts[1] != "SH" && parts[1] != "SZ" && parts[1] != "BJ") || len(parts[0]) != 6 {
			return nil, fmt.Errorf("valuation only supports six-digit A-share symbols with SH/SZ/BJ suffix: %q", rawSymbol)
		}
		for _, digit := range parts[0] {
			if digit < '0' || digit > '9' {
				return nil, fmt.Errorf("valuation symbol must use six numeric digits: %q", rawSymbol)
			}
		}
		if _, duplicate := seen[symbol]; duplicate {
			continue
		}
		seen[symbol] = struct{}{}
		symbols = append(symbols, symbol)
	}
	if len(symbols) == 0 {
		return nil, errors.New("valuation request has no valid symbols")
	}
	return symbols, nil
}

var (
	ErrValuationsAsOfUnavailable = errors.New("valuation point-in-time storage is not enabled")
	ErrValuationsAsOfNotFound    = errors.New("no valuation snapshot was available by the requested research cutoff")
	ErrValuationsAsOfAmbiguous   = errors.New("valuation source revision is ambiguous at the requested research cutoff")
)

func (s *DataService) saveValuationRevision(ctx context.Context, snapshot *model.ValuationSnapshot) {
	if s == nil || s.store == nil || snapshot == nil {
		return
	}
	if err := s.store.SaveValuations(ctx, snapshot); err != nil {
		s.logger.Warn("persist valuation revision failed", "source", snapshot.Source, "error", err)
	}
}

// ValuationsAsOf 只读取本地估值修订，不回源实时 Provider；历史准入按来源业务时间判断，采集/入库时间只作审计。
func valuationSnapshotEligibleAsOf(symbols []string, candidate *model.ValuationSnapshot, asOf, now time.Time) bool {
	// SystemObservedAt/FetchedAt 仅保留采集审计，不作为历史业务可用性门槛。
	if candidate == nil || asOf.IsZero() || validateValuationSnapshotForPITAt(symbols, candidate, now) != nil {
		return false
	}
	// ProviderTimestamp 是五项估值指标中最新的来源更新时间：它不表示每项指标都在该时刻更新，
	// 但作为最大更新时间上界，可保守证明所有指标均不晚于该时刻。
	// FetchedAt/SystemObservedAt 只作采集审计。
	if candidate.ProviderTimestamp != nil && candidate.ProviderTimestamp.After(asOf) {
		return false
	}
	if candidate.ProviderReportDate != "" {
		cutoffDate := asOf.In(marketLocation()).Format("2006-01-02")
		if candidate.ProviderReportDate > cutoffDate {
			return false
		}
		// 日期精度无法证明同日盘中已可用；只有明确的收盘后截止点才接受日期粒度。
		if candidate.ProviderReportDate == cutoffDate && candidate.ProviderTimestamp == nil &&
			asOf.In(marketLocation()).Format("15:04:05") != "23:59:59" {
			return false
		}
	}
	_, ok := valuationSnapshotBusinessAvailableAt(candidate)
	return ok
}

func valuationSnapshotBusinessAvailableAt(snapshot *model.ValuationSnapshot) (time.Time, bool) {
	if snapshot == nil {
		return time.Time{}, false
	}
	// ProviderTimestamp 是各估值指标更新时间的最大值；可作为整份快照的保守可用上界。
	if snapshot.ProviderTimestamp != nil && !snapshot.ProviderTimestamp.IsZero() {
		return snapshot.ProviderTimestamp.UTC(), true
	}
	date, err := time.Parse("2006-01-02", strings.TrimSpace(snapshot.ProviderReportDate))
	if err != nil {
		return time.Time{}, false
	}
	// 日期粒度的 ProviderReportDate 只在当日收盘边界表达可用性。
	return time.Date(date.Year(), date.Month(), date.Day(), 23, 59, 59, 0, marketLocation()).UTC(), true
}

// valuationBusinessFingerprint 排除采集/入库时间、Provider 适配器版本和质量标签，比较真实估值内容。
func valuationBusinessFingerprint(snapshot *model.ValuationSnapshot) string {
	if snapshot == nil {
		return "nil-valuation-snapshot"
	}
	fingerprint := *snapshot
	fingerprint.Source = ""
	fingerprint.SourceVersion = ""
	fingerprint.FetchedAt = time.Time{}
	fingerprint.SystemObservedAt = nil
	fingerprint.RecordedAt = nil
	fingerprint.QualityStatus = ""
	fingerprint.QualityReasons = nil
	fingerprint.Items = append([]model.ValuationItem(nil), snapshot.Items...)
	for index := range fingerprint.Items {
		item := &fingerprint.Items[index]
		item.Source = ""
		item.SourceVersion = ""
		item.FetchedAt = time.Time{}
		item.QualityStatus = ""
		item.QualityReasons = nil
	}
	payload, err := json.Marshal(fingerprint)
	if err != nil {
		return "invalid-valuation-business-payload"
	}
	return string(payload)
}

// valuationSourceHasUnknownAvailabilityRevision 防止同一来源存在来源时间未知的有效修订时，
// 仍把可证明的旧估值当作该来源在历史截止点的确定结果。
func valuationSourceHasUnknownAvailabilityRevision(
	revisions []model.ValuationSnapshot, source string, symbols []string, now time.Time,
) bool {
	for index := range revisions {
		candidate := &revisions[index]
		if candidate.Source != source || candidate.Total <= 0 ||
			(candidate.QualityStatus != model.QualityValid && candidate.QualityStatus != model.QualityDegraded) ||
			candidate.ProviderTimestamp != nil || candidate.ProviderReportDate != "" {
			continue
		}
		if validateValuationSnapshotForPITAt(symbols, candidate, now) == nil {
			return true
		}
	}
	return false
}

func (s *DataService) ValuationsAsOf(ctx context.Context, rawSymbols []string, asOf time.Time) (*model.ValuationSnapshot, error) {
	// nil 服务没有可读取的本地修订存储，必须先返回明确错误，不能继续访问服务时钟。
	if s == nil {
		return nil, ErrValuationsAsOfUnavailable
	}
	symbols, err := normalizeValuationSymbols(rawSymbols)
	if err != nil {
		return nil, err
	}
	if asOf.IsZero() || asOf.After(s.nowUTC()) {
		return nil, errors.New("valuation as_of must be a valid non-future timestamp")
	}
	if s == nil || s.store == nil {
		return nil, ErrValuationsAsOfUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	revisions, err := s.store.ListValuationsAsOf(ctx, symbols, asOf)
	if err != nil {
		return nil, wrapPITStorageFailure(err)
	}
	var best *model.ValuationSnapshot
	bestRank := 0
	var bestAvailableAt time.Time
	var bestItemsFingerprint string
	ambiguousBest := false
	for index := range revisions {
		candidate := &revisions[index]
		if !valuationSnapshotEligibleAsOf(symbols, candidate, asOf, s.nowUTC()) {
			continue
		}
		rank := 0
		switch candidate.QualityStatus {
		case model.QualityValid:
			rank = 2
		case model.QualityDegraded:
			rank = 1
		default:
			continue
		}
		availableAt, _ := valuationSnapshotBusinessAvailableAt(candidate)
		itemsFingerprint := valuationBusinessFingerprint(candidate)
		currentSource := ""
		if best != nil {
			currentSource = best.Source
		}
		// 同一来源的版本必须先按来源业务可用时间排序，质量等级不能让旧版本覆盖新修订。
		if preferPITSourceRevision(candidate.Source, availableAt, rank, currentSource, bestAvailableAt, bestRank) {
			copySnapshot := *candidate
			best = &copySnapshot
			bestRank = rank
			bestAvailableAt = availableAt
			bestItemsFingerprint = itemsFingerprint
			ambiguousBest = false
			continue
		}
		// 同一来源同一业务时间，或不同来源同质量/同业务时间，都是并列候选。
		// 不同内容必须明确报歧义，不能由 Repository 的 recorded_at 排序决定胜者。
		if best == nil || !samePITSourceRevisionPriority(candidate.Source, availableAt, rank,
			best.Source, bestAvailableAt, bestRank) {
			continue
		}
		if itemsFingerprint != bestItemsFingerprint {
			ambiguousBest = true
			continue
		}
		// 业务内容相同时，质量更高者优先；同质量跨来源用稳定来源名决定展示来源。
		if (candidate.Source == best.Source && rank > bestRank) ||
			(candidate.Source != best.Source && candidate.Source < best.Source) {
			copySnapshot := *candidate
			best = &copySnapshot
			bestRank = rank
			bestAvailableAt = availableAt
			bestItemsFingerprint = itemsFingerprint
		}
	}
	if ambiguousBest {
		return nil, ErrValuationsAsOfAmbiguous
	}
	if best == nil {
		return nil, ErrValuationsAsOfNotFound
	}
	if valuationSourceHasUnknownAvailabilityRevision(revisions, best.Source, symbols, s.nowUTC()) {
		return nil, fmt.Errorf("%w: source_business_available_time_unknown_for_selected_source", ErrValuationsAsOfAmbiguous)
	}
	return best, nil
}

func (s *DataService) Valuations(ctx context.Context, rawSymbols []string) (*model.ValuationSnapshot, bool, error) {
	symbols, err := normalizeValuationSymbols(rawSymbols)
	if err != nil {
		return nil, false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}

	cacheKey := "md:v1:valuations:" + strings.Join(symbols, ",")
	if data, ok, cacheErr := s.cache.Get(ctx, cacheKey); cacheErr == nil && ok {
		var cached model.ValuationSnapshot
		if json.Unmarshal(data, &cached) == nil && validateValuationSnapshotAt(symbols, &cached, s.nowUTC()) == nil && !cached.FetchedAt.After(s.nowUTC()) {
			ttl := 5 * time.Minute
			if cached.QualityStatus == model.QualityDegraded {
				ttl = time.Minute
			} else if cached.QualityStatus == model.QualityUnknown {
				ttl = 10 * time.Second
			}
			cacheEligible := cached.QualityStatus != model.QualityUnknown
			if !cacheEligible {
				fallbackExhausted := false
				for _, reason := range cached.QualityReasons {
					if reason == "valuations_fallback_exhausted_without_confirmed_data" ||
						reason == "valuations_fallback_exhausted_without_usable_quality" {
						fallbackExhausted = true
						break
					}
				}
				cacheEligible = fallbackExhausted || len(s.valuationProviders) <= 1
			}
			if cacheEligible && cacheEntryWithinTTL(cached.FetchedAt, ttl, s.nowUTC()) {
				s.saveValuationRevision(ctx, &cached)
				return &cached, true, nil
			}
		}
	} else if cacheErr != nil {
		s.logger.Warn("valuation cache read failed", "symbols", strings.Join(symbols, ","), "error", cacheErr)
	}
	if len(s.valuationProviders) == 0 {
		return nil, false, errors.New("no enabled valuation provider")
	}
	var failures []string
	var degradedSnapshot *model.ValuationSnapshot
	var unknownSnapshot *model.ValuationSnapshot
	for _, p := range s.valuationProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		snapshot, fetchErr := p.FetchValuations(ctx, symbols)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot != nil && strings.TrimSpace(snapshot.Source) != "" && snapshot.Source != p.Name() {
			failures = append(failures, p.Name()+": valuation source does not match Provider.Name()")
			continue
		}
		if err := validateValuationSnapshotAt(symbols, snapshot, s.nowUTC()); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if snapshot.QualityStatus == model.QualityUnknown {
			if betterUnknownValuationSnapshot(snapshot, unknownSnapshot) {
				unknownSnapshot = snapshot
			}
			failures = append(failures, p.Name()+": valuation snapshot quality is unknown")
			continue
		}
		if snapshot.QualityStatus == model.QualityDegraded {
			// 降级快照保留为首选兜底候选，继续尝试后续 Provider 寻找 valid。
			if degradedSnapshot == nil {
				degradedSnapshot = snapshot
			}
			failures = append(failures, p.Name()+": valuation snapshot quality is degraded")
			continue
		}
		payload, marshalErr := json.Marshal(snapshot)
		if marshalErr != nil {
			s.logger.Warn("valuation cache encode failed", "symbols", strings.Join(symbols, ","), "error", marshalErr)
		} else {
			ttl := 5 * time.Minute
			if snapshot.QualityStatus == model.QualityDegraded {
				ttl = time.Minute
			} else if snapshot.QualityStatus == model.QualityUnknown {
				ttl = 10 * time.Second
			}
			if cacheErr := s.cache.Set(ctx, cacheKey, payload, ttl); cacheErr != nil {
				s.logger.Warn("valuation cache write failed", "symbols", strings.Join(symbols, ","), "error", cacheErr)
			}
		}
		s.saveValuationRevision(ctx, snapshot)
		return snapshot, false, nil
	}
	if degradedSnapshot != nil {
		if payload, err := json.Marshal(degradedSnapshot); err == nil {
			if cacheErr := s.cache.Set(ctx, cacheKey, payload, time.Minute); cacheErr != nil {
				s.logger.Warn("valuation degraded cache write failed", "symbols", strings.Join(symbols, ","), "error", cacheErr)
			}
		}
		s.saveValuationRevision(ctx, degradedSnapshot)
		return degradedSnapshot, false, nil
	}
	if unknownSnapshot != nil {
		reason := "valuations_fallback_exhausted_without_usable_quality"
		if len(unknownSnapshot.Items) == 0 {
			reason = "valuations_fallback_exhausted_without_confirmed_data"
		}
		unknownSnapshot.QualityReasons = appendReason(unknownSnapshot.QualityReasons, reason)
		if payload, err := json.Marshal(unknownSnapshot); err == nil {
			if cacheErr := s.cache.Set(ctx, cacheKey, payload, 10*time.Second); cacheErr != nil {
				s.logger.Warn("valuation unknown cache write failed", "symbols", strings.Join(symbols, ","), "error", cacheErr)
			}
		}
		s.saveValuationRevision(ctx, unknownSnapshot)
		return unknownSnapshot, false, nil
	}
	return nil, false, fmt.Errorf("all valuation providers failed: %s", strings.Join(failures, "; "))
}
