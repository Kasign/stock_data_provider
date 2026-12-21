package application

import (
	"errors"
	"math/big"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/quant/registry"
)

// 本文件抽出 SMA20 与首批 Decimal Factor 共用的 Close Series Snapshot 门禁。
// 身份、来源绑定、PIT/质量证据与覆盖率口径属于 Data Snapshot 的公开语义，
// 不应在两个 Application 用例里各复制一份；各用例只保留自己的错误类型映射。
var (
	ErrInvalidCloseSeriesSnapshot = errors.New("invalid Quant Close Series input snapshot")
	ErrCloseSeriesSnapshotQuality = errors.New("Quant Close Series input snapshot does not satisfy the registered quality policy")
)

// closeSeriesValidationPolicy 是调用方用例对同一份 Snapshot 的差异化期望。
// purpose 与覆盖率诊断阈值由用例装配固定注入；来源不在这里固定，改由请求 allowlist
// 与 Snapshot 自己声明的来源逐条比对。覆盖率阈值不再作为 Stage 的阻断条件。
type closeSeriesValidationPolicy struct {
	purposeCode     string
	minimumCoverage float64
}

// validateAuthorizedCloseSeriesSnapshot 校验 Data 已授权 Snapshot 的身份、Provider 绑定、
// PIT 与必要结构。覆盖率分母是 min(整个区间交易日数, 请求样本上限)，只用于质量诊断，
// 因为 Limit 表示最多取多少根最近样本，不代表要求覆盖整个自然日期窗口。授权判定仍由 Data Owner Reader 完成，
// 本函数只校验返回投影与调用请求的绑定关系，不重新判定授权。
func validateAuthorizedCloseSeriesSnapshot(
	snapshot CloseSeriesSnapshot,
	requestSnapshotRef string,
	requestSystemAsOf time.Time,
	allowedProviderCodes []string,
	policy closeSeriesValidationPolicy,
	trustedNow time.Time,
) (time.Time, error) {
	// 第一段只做身份/结构完整性：任何一项不成立说明 Snapshot 本身不自洽，
	// 与"输入质量不达标"是两类问题，不能合并成同一个错误。
	if snapshot.SnapshotRef != requestSnapshotRef ||
		snapshot.ManifestSchemaVersion != "2.0.0" || snapshot.PayloadSchemaVersion != "1.5.0" ||
		snapshot.PayloadKind != "daily_bars_close_series" || strings.TrimSpace(snapshot.CallerRef) == "" ||
		snapshot.PurposeCode != policy.purposeCode ||
		!validCloseSeriesProviderSources(snapshot.Sources, allowedProviderCodes) ||
		strings.TrimSpace(snapshot.Symbol) == "" ||
		!validCloseSeriesISODate(snapshot.StartDate) || !validCloseSeriesISODate(snapshot.EndDate) ||
		snapshot.StartDate > snapshot.EndDate ||
		snapshot.AdjustmentBasis != "none" || snapshot.Interval != "1d" ||
		strings.TrimSpace(snapshot.TradingCalendarRef) == "" || len(snapshot.Bars) == 0 ||
		snapshot.Coverage.ExpectedTradingDays <= 0 || snapshot.Coverage.RequestedLimit <= 0 || snapshot.Coverage.RequestedLimit > 1000 ||
		len(snapshot.Bars) > snapshot.Coverage.RequestedLimit {
		return time.Time{}, ErrInvalidCloseSeriesSnapshot
	}
	barQualities := make([]string, 0, len(snapshot.Bars))
	var previousDate string
	for index, bar := range snapshot.Bars {
		if !validCloseSeriesISODate(bar.TradeDate) || bar.TradeDate < snapshot.StartDate ||
			bar.TradeDate > snapshot.EndDate || (index > 0 && bar.TradeDate <= previousDate) ||
			strings.TrimSpace(bar.Close) == "" {
			return time.Time{}, ErrInvalidCloseSeriesSnapshot
		}
		previousDate = bar.TradeDate
		barQualities = append(barQualities, bar.QualityStatus)
	}

	// 第二段把 Data 记录的质量事实交给封闭映射表；普通日线 PIT 由 Run cutoff 与
	// 行情所属交易日期决定。系统采集/归一化/入库/观察时间不参与此判断。
	systemAsOf, systemAsOfErr := parseCanonicalCloseSeriesUTC(snapshot.SystemAsOf)
	trustedNowValid := !trustedNow.IsZero() && trustedNow.Location() == time.UTC
	pitAvailable := systemAsOfErr == nil && trustedNowValid && systemAsOf.Equal(requestSystemAsOf) &&
		!trustedNow.Before(systemAsOf)
	// 行情日期不能晚于研究截止日；事后采集不改变历史日线所属的交易日期。
	if pitAvailable {
		cutoffTradeDate := systemAsOf.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02")
		if snapshot.EndDate > cutoffTradeDate {
			pitAvailable = false
		}
		for _, bar := range snapshot.Bars {
			if bar.TradeDate > cutoffTradeDate {
				pitAvailable = false
				break
			}
		}
	}
	expectedSampleBars := snapshot.Coverage.ExpectedTradingDays
	if snapshot.Coverage.RequestedLimit < expectedSampleBars {
		expectedSampleBars = snapshot.Coverage.RequestedLimit
	}
	coverageAtOrAbovePolicy := false
	actualCoverage := float64(0)
	if expectedSampleBars > 0 {
		coverage := new(big.Rat).SetFrac(
			big.NewInt(int64(len(snapshot.Bars))),
			big.NewInt(int64(expectedSampleBars)),
		)
		actualCoverage, _ = coverage.Float64()
		if minimumCoverage := new(big.Rat).SetFloat64(policy.minimumCoverage); minimumCoverage != nil {
			coverageAtOrAbovePolicy = coverage.Cmp(minimumCoverage) >= 0
		}
	}
	facts := InputQualityFacts{
		PITEvidenceAvailable:    pitAvailable,
		SnapshotQuality:         snapshot.QualityStatus,
		CalendarQuality:         snapshot.Coverage.CalendarQualityStatus,
		CoverageSufficient:      snapshot.Coverage.CoverageSufficient,
		ObservedBars:            len(snapshot.Bars),
		MinimumRequiredBars:     snapshot.Coverage.MinimumRequiredBars,
		ExpectedTradingDays:     snapshot.Coverage.ExpectedTradingDays,
		RequestedLimit:          snapshot.Coverage.RequestedLimit,
		ExpectedSampleBars:      expectedSampleBars,
		ActualCoverage:          actualCoverage,
		MinimumCoverage:         policy.minimumCoverage,
		CoverageAtOrAbovePolicy: coverageAtOrAbovePolicy,
		BarQualities:            barQualities,
		Symbol:                  snapshot.Symbol,
		SnapshotRef:             snapshot.SnapshotRef,
		StartDate:               snapshot.StartDate,
		EndDate:                 snapshot.EndDate,
		SystemAsOf:              snapshot.SystemAsOf,
		TradingCalendarRef:      snapshot.TradingCalendarRef,
	}
	if applicable, reasonCode := EvaluateInputApplicability(facts); !applicable {
		return time.Time{}, &InputNotApplicableError{ReasonCode: reasonCode, Details: &facts}
	}
	return systemAsOf, nil
}

// closeSeriesValidationPolicyFromEntry 从活动 Registry Entry 读取覆盖率诊断阈值与输入要求，
// 避免 Facade 自行硬编码质量策略；purpose 仍由用例装配固定注入。
func closeSeriesValidationPolicyFromEntry(entry registry.Entry, purposeCode string) (closeSeriesValidationPolicy, error) {
	if len(entry.InputRequirements) != 1 {
		return closeSeriesValidationPolicy{}, ErrInvalidCloseSeriesSnapshot
	}
	requirement := entry.InputRequirements[0]
	if len(requirement.Fields) != 1 || requirement.Fields[0] != "close" ||
		requirement.Interval != "1d" || requirement.Adjustment != "none" ||
		!requirement.PIT || !requirement.RequiresSnapshot ||
		!containsString(requirement.Quality, "valid") ||
		!containsString(entry.QualityPolicy.QualityStates, "valid") ||
		!containsString(entry.QualityPolicy.UnavailableConditions, "insufficient_data") {
		return closeSeriesValidationPolicy{}, ErrInvalidCloseSeriesSnapshot
	}
	return closeSeriesValidationPolicy{
		purposeCode:     purposeCode,
		minimumCoverage: entry.QualityPolicy.MinimumCoverage,
	}, nil
}

func parseCanonicalCloseSeriesUTC(value string) (time.Time, error) {
	if !strings.HasSuffix(value, "Z") {
		return time.Time{}, ErrInvalidCloseSeriesSnapshot
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || parsed.Location() != time.UTC || parsed.UTC().Format(time.RFC3339Nano) != value {
		return time.Time{}, ErrInvalidCloseSeriesSnapshot
	}
	return parsed, nil
}

func validCloseSeriesISODate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

// validCloseSeriesProviderSources 要求 Snapshot 声明的每个来源都在请求 allowlist 内，
// 并带可追溯的 Provider 接口版本；来源数量不设上限，混合来源序列同样合法。
func validCloseSeriesProviderSources(sources []CloseSeriesSource, allowedProviderCodes []string) bool {
	if len(sources) == 0 || len(allowedProviderCodes) == 0 {
		return false
	}
	seen := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		if _, duplicate := seen[source.SourceRef]; duplicate {
			return false
		}
		seen[source.SourceRef] = struct{}{}
		if strings.TrimSpace(source.SourceRef) == "" ||
			strings.TrimSpace(source.ProviderInterfaceVersion) == "" ||
			source.SourceVersion != nil ||
			!containsSortedUnique(allowedProviderCodes, source.SourceRef) {
			return false
		}
	}
	return true
}

// canonicalProviderCodeSet 要求 allowlist 非空、无空白且严格升序。
// 具体包含哪些 Provider 由 Data inventory 与 ResourcePolicy 决定，Facade 不固定来源。
func canonicalProviderCodeSet(values []string) bool {
	if len(values) == 0 {
		return false
	}
	for index, value := range values {
		if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) ||
			(index > 0 && values[index-1] >= value) {
			return false
		}
	}
	return true
}
