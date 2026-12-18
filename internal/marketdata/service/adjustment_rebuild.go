package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

type adjustmentFactorRebuildMode uint8

const (
	adjustmentFactorRebuildCurrent adjustmentFactorRebuildMode = iota + 1
	adjustmentFactorRebuildPIT
)

// rebuildAdjustedDailyBars 保留历史调用语义：严格按 PIT 规则筛选因子。
func rebuildAdjustedDailyBars(raw []model.DailyBar, factors []model.AdjustmentFactor, basis model.AdjustmentBasis, requestedReferenceDate string) ([]model.DailyBar, error) {
	return rebuildAdjustedDailyBarsPIT(raw, factors, basis, requestedReferenceDate)
}

// rebuildAdjustedDailyBarsPIT 只使用来源可用时间已核验的因子；本地采集和观察时间仅作审计。
func rebuildAdjustedDailyBarsPIT(raw []model.DailyBar, factors []model.AdjustmentFactor, basis model.AdjustmentBasis, requestedReferenceDate string) ([]model.DailyBar, error) {
	return rebuildAdjustedDailyBarsWithMode(raw, factors, basis, requestedReferenceDate, adjustmentFactorRebuildPIT)
}

// rebuildAdjustedDailyBarsCurrent 用于当前数据重建，可使用系统已观察但 Provider AvailableAt 未知的因子。
// 该入口不得用于任何历史 PIT 查询；SystemObservedAt 仍是必要条件，防止消费未持久化的 Provider 临时结果。
func rebuildAdjustedDailyBarsCurrent(raw []model.DailyBar, factors []model.AdjustmentFactor, basis model.AdjustmentBasis, requestedReferenceDate string) ([]model.DailyBar, error) {
	return rebuildAdjustedDailyBarsWithMode(raw, factors, basis, requestedReferenceDate, adjustmentFactorRebuildCurrent)
}

func rebuildAdjustedDailyBarsWithMode(raw []model.DailyBar, factors []model.AdjustmentFactor, basis model.AdjustmentBasis, requestedReferenceDate string, mode adjustmentFactorRebuildMode) ([]model.DailyBar, error) {
	return rebuildAdjustedDailyBarsWithModeAt(raw, factors, basis, requestedReferenceDate, mode, platformtime.SystemClock{}.Now())
}

// rebuildAdjustedDailyBarsWithModeAt 使用指定时刻筛选已观察且可用的复权因子。
func rebuildAdjustedDailyBarsWithModeAt(raw []model.DailyBar, factors []model.AdjustmentFactor, basis model.AdjustmentBasis, requestedReferenceDate string, mode adjustmentFactorRebuildMode, now time.Time) ([]model.DailyBar, error) {
	if mode != adjustmentFactorRebuildCurrent && mode != adjustmentFactorRebuildPIT {
		return nil, errors.New("unsupported adjustment factor rebuild mode")
	}
	if basis != model.AdjustmentForward && basis != model.AdjustmentBackward {
		return nil, errors.New("adjustment rebuild requires forward or backward basis")
	}
	if len(raw) == 0 || len(factors) == 0 {
		return nil, errors.New("raw bars or adjustment factors are empty")
	}

	// A factor series is only valid for raw bars from the exact same security,
	// Provider and source version. Cross-Provider factor application is forbidden.
	rawSymbol := strings.TrimSpace(raw[0].Symbol)
	rawSource := strings.TrimSpace(raw[0].Source)
	rawSourceVersion := strings.TrimSpace(raw[0].SourceVersion)
	if rawSymbol == "" || rawSource == "" || !hasIdentifiableSourceVersion(rawSourceVersion) {
		return nil, errors.New("raw bars must identify symbol, source and source_version before adjustment rebuild")
	}
	previousTradeDate := ""
	for index, bar := range raw {
		tradeDate, err := time.Parse("2006-01-02", bar.TradeDate)
		if err != nil || tradeDate.Format("2006-01-02") != bar.TradeDate {
			return nil, fmt.Errorf("raw bar %d has invalid trade date %q", index, bar.TradeDate)
		}
		if strings.TrimSpace(bar.Symbol) != rawSymbol || strings.TrimSpace(bar.Source) != rawSource ||
			strings.TrimSpace(bar.SourceVersion) != rawSourceVersion {
			return nil, errors.New("raw bars contain mixed symbol, source or source_version")
		}
		if bar.AdjustmentBasis != model.AdjustmentNone {
			return nil, errors.New("adjustment rebuild requires unadjusted raw bars")
		}
		if previousTradeDate != "" && bar.TradeDate <= previousTradeDate {
			return nil, errors.New("raw bars must have unique trade dates in ascending order")
		}
		previousTradeDate = bar.TradeDate
	}
	if requestedReferenceDate != "" {
		parsed, err := time.Parse("2006-01-02", requestedReferenceDate)
		if err != nil || parsed.Format("2006-01-02") != requestedReferenceDate {
			return nil, fmt.Errorf("invalid adjustment reference date %q", requestedReferenceDate)
		}
	}
	if basis == model.AdjustmentForward {
		if requestedReferenceDate == "" || requestedReferenceDate < previousTradeDate {
			return nil, errors.New("forward adjustment reference date must not precede the latest raw bar")
		}
	}

	now = now.UTC()
	type factorKey struct {
		source  string
		version string
		basis   model.AdjustmentFactorBasis
	}
	groups := make(map[factorKey]map[string]model.AdjustmentFactor)
	for _, factor := range factors {
		if strings.TrimSpace(factor.Symbol) != rawSymbol ||
			strings.TrimSpace(factor.Source) != rawSource ||
			strings.TrimSpace(factor.SourceVersion) != rawSourceVersion {
			continue
		}
		factorDate, dateErr := time.Parse("2006-01-02", factor.TradeDate)
		if dateErr != nil || factorDate.Format("2006-01-02") != factor.TradeDate ||
			factor.Factor <= 0 || math.IsNaN(factor.Factor) || math.IsInf(factor.Factor, 0) ||
			(factor.PriceOffsetCNY != nil && (math.IsNaN(*factor.PriceOffsetCNY) || math.IsInf(*factor.PriceOffsetCNY, 0))) ||
			(factor.QualityStatus != model.QualityValid && factor.QualityStatus != model.QualityDegraded) {
			continue
		}
		// 当前重建依赖本地持久化观察记录；历史 PIT 只看来源 AvailableAt，审计时间缺失或晚采集不能阻断历史事实。
		if mode == adjustmentFactorRebuildCurrent &&
			(factor.FetchedAt.IsZero() || factor.FetchedAt.After(now) ||
				factor.SystemObservedAt == nil || factor.SystemObservedAt.IsZero() ||
				factor.SystemObservedAt.After(now) || factor.FetchedAt.After(*factor.SystemObservedAt)) {
			continue
		}
		if factor.AvailableAt != nil && (factor.AvailableAt.IsZero() || factor.AvailableAt.After(now) ||
			(mode == adjustmentFactorRebuildCurrent && factor.AvailableAt.After(factor.FetchedAt))) {
			continue
		}
		if factor.AvailableAt == nil {
			if mode == adjustmentFactorRebuildPIT {
				continue
			}
			// Current reconstruction may consume a persisted factor with unknown
			// Provider availability, but it must never report that result as valid.
			factor.QualityStatus = model.QualityDegraded
			appendReasonOnce(&factor.QualityReasons, "provider_available_at_unknown")
		}
		factorBasis := model.NormalizeAdjustmentFactorBasis(factor.Basis)
		if factorBasis != model.AdjustmentFactorShared && factorBasis != model.AdjustmentFactorForward && factorBasis != model.AdjustmentFactorBackward {
			continue
		}
		if factorBasis != model.AdjustmentFactorShared && factorBasis != factorBasisForAdjustment(basis) {
			continue
		}
		key := factorKey{source: rawSource, version: rawSourceVersion, basis: factorBasis}
		if groups[key] == nil {
			groups[key] = make(map[string]model.AdjustmentFactor)
		}
		previous, exists := groups[key][factor.TradeDate]
		if !exists {
			groups[key][factor.TradeDate] = factor
			continue
		}
		if mode == adjustmentFactorRebuildPIT {
			// PIT 版本顺序只能由来源业务可用时间决定；本地观察时间不能替代来源修订时间。
			previousAvailable := previous.AvailableAt
			if previousAvailable == nil || factor.AvailableAt.After(*previousAvailable) {
				groups[key][factor.TradeDate] = factor
				continue
			}
			if factor.AvailableAt.Equal(*previousAvailable) && !sameAdjustmentFactorObservation(previous, factor) {
				return nil, fmt.Errorf("ambiguous adjustment-factor revisions for %s on %s share available_at", factor.Symbol, factor.TradeDate)
			}
			continue
		}
		previousObserved := previous.SystemObservedAt
		if previousObserved == nil || factor.SystemObservedAt.After(*previousObserved) {
			groups[key][factor.TradeDate] = factor
			continue
		}
		if factor.SystemObservedAt.Equal(*previousObserved) && !sameAdjustmentFactorObservation(previous, factor) {
			return nil, fmt.Errorf("ambiguous current adjustment-factor revisions for %s on %s share system_observed_at", factor.Symbol, factor.TradeDate)
		}
	}

	keys := make([]factorKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].basis != keys[j].basis {
			return keys[i].basis == factorBasisForAdjustment(basis)
		}
		return keys[i].version < keys[j].version
	})

	var selected map[string]model.AdjustmentFactor
	var selectedBasis model.AdjustmentFactorBasis
	var reference model.AdjustmentFactor
	for _, key := range keys {
		series := groups[key]
		candidateBars := make(map[string]model.AdjustmentFactor, len(raw))
		complete := true
		for _, bar := range raw {
			var candidate model.AdjustmentFactor
			for _, factor := range series {
				if factor.TradeDate <= bar.TradeDate &&
					(candidate.TradeDate == "" || factor.TradeDate > candidate.TradeDate) {
					candidate = factor
				}
			}
			if candidate.TradeDate == "" {
				complete = false
				break
			}
			candidateBars[bar.TradeDate] = candidate
		}
		if !complete {
			continue
		}

		var referenceCandidate model.AdjustmentFactor
		// Shared factors (for example Tushare adj_factor) need normalization
		// against the reference-date factor. Direction-specific factors (BaoStock
		// fore/back) are already direct multipliers and must not be divided again.
		needsReferenceFactor := basis == model.AdjustmentForward && key.basis == model.AdjustmentFactorShared
		if needsReferenceFactor {
			for _, factor := range series {
				if factor.TradeDate <= requestedReferenceDate &&
					(referenceCandidate.TradeDate == "" || factor.TradeDate > referenceCandidate.TradeDate) {
					referenceCandidate = factor
				}
			}
			if referenceCandidate.TradeDate == "" {
				continue
			}
		}
		selected = candidateBars
		selectedBasis = key.basis
		reference = referenceCandidate
		break
	}
	if selected == nil {
		detail := ""
		if basis == model.AdjustmentForward {
			detail = " and the forward reference date"
		}
		return nil, fmt.Errorf("no same-security/source/version factor series covers every raw bar%s", detail)
	}
	factorSetHash, err := adjustmentFactorSetFingerprint(selected, reference)
	if err != nil {
		return nil, fmt.Errorf("fingerprint selected adjustment factor set: %w", err)
	}
	referenceRevisionHash := ""
	if reference.TradeDate != "" {
		referenceRevisionHash, err = adjustmentFactorFingerprint(reference)
		if err != nil {
			return nil, fmt.Errorf("fingerprint adjustment reference factor: %w", err)
		}
	}

	out := make([]model.DailyBar, len(raw))
	for i, bar := range raw {
		factor := selected[bar.TradeDate]
		scale := factor.Factor
		offset := adjustmentFactorPriceOffset(factor)
		if basis == model.AdjustmentForward && selectedBasis == model.AdjustmentFactorShared {
			referenceOffset := adjustmentFactorPriceOffset(reference)
			offset = (offset - referenceOffset) / reference.Factor
			scale /= reference.Factor
		}
		bar.Open = bar.Open*scale + offset
		bar.High = bar.High*scale + offset
		bar.Low = bar.Low*scale + offset
		bar.Close = bar.Close*scale + offset
		bar.AdjustmentPriceScale = scale
		bar.AdjustmentPriceOffsetCNY = offset
		// 原始均线与涨跌幅不能直接复用到复权价格序列，避免混合口径。
		bar.MA5 = nil
		bar.MA20 = nil
		bar.MA120 = nil
		bar.MA250 = nil
		bar.ChangePercent = nil
		bar.AdjustmentBasis = basis
		bar.AdjustmentMethod = "cumulative_affine_adjustment_v2"
		if basis == model.AdjustmentForward {
			// AdjustmentRefDate 是价格序列的参考锚点；reference.TradeDate 是内部命中的最近因子事件日，两者不能混为一谈。
			bar.AdjustmentRefDate = requestedReferenceDate
		} else {
			bar.AdjustmentRefDate = ""
		}
		bar.AdjustmentFactorSource = factor.Source
		bar.AdjustmentFactorSourceVersion = factor.SourceVersion
		bar.AdjustmentFactorRevisionHash, err = adjustmentFactorFingerprint(factor)
		if err != nil {
			return nil, fmt.Errorf("fingerprint adjustment factor for %s: %w", bar.TradeDate, err)
		}
		bar.AdjustmentFactorSetHash = factorSetHash
		bar.AdjustmentFactorReferenceRevisionHash = referenceRevisionHash
		bar.AdjustmentAlgorithmVersion = "cumulative_affine_adjustment_v2"
		applyAdjustmentFactorQuality(&bar, factor, "bar")
		// 观察时间是可选审计信息；缺失时保留 nil，不得反过来否决已通过来源 AvailableAt 的 PIT 因子。
		var observed *time.Time
		if factor.SystemObservedAt != nil && !factor.SystemObservedAt.IsZero() {
			value := factor.SystemObservedAt.UTC()
			observed = &value
		}
		if basis == model.AdjustmentForward && selectedBasis == model.AdjustmentFactorShared {
			applyAdjustmentFactorQuality(&bar, reference, "reference")
			if reference.SystemObservedAt != nil && !reference.SystemObservedAt.IsZero() &&
				(observed == nil || reference.SystemObservedAt.After(*observed)) {
				value := reference.SystemObservedAt.UTC()
				observed = &value
			}
		}
		bar.AdjustmentFactorSystemObservedAt = observed
		out[i] = bar
	}
	for i := 1; i < len(out); i++ {
		if out[i-1].Close > 0 {
			change := (out[i].Close/out[i-1].Close - 1) * 100
			out[i].ChangePercent = &change
		}
	}
	return out, nil
}

func adjustmentFactorPriceOffset(value model.AdjustmentFactor) float64 {
	if value.PriceOffsetCNY == nil {
		return 0
	}
	return *value.PriceOffsetCNY
}

func adjustmentFactorFingerprint(value model.AdjustmentFactor) (string, error) {
	value.Basis = model.NormalizeAdjustmentFactorBasis(value.Basis)
	value.SystemObservedAt = nil
	value.RecordedAt = nil
	value.FetchedAt = time.Time{}
	value.ProviderTime = canonicalFactorTime(value.ProviderTime)
	value.AvailableAt = canonicalFactorTime(value.AvailableAt)
	payload, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func canonicalFactorTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	canonical := value.UTC()
	return &canonical
}

func adjustmentFactorSetFingerprint(selected map[string]model.AdjustmentFactor, reference model.AdjustmentFactor) (string, error) {
	dates := make([]string, 0, len(selected))
	for date := range selected {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	type member struct {
		TradeDate string `json:"trade_date"`
		Revision  string `json:"revision_hash"`
		Role      string `json:"role"`
	}
	members := make([]member, 0, len(dates)+1)
	for _, date := range dates {
		hash, err := adjustmentFactorFingerprint(selected[date])
		if err != nil {
			return "", err
		}
		members = append(members, member{TradeDate: date, Revision: hash, Role: "bar"})
	}
	if reference.TradeDate != "" {
		hash, err := adjustmentFactorFingerprint(reference)
		if err != nil {
			return "", err
		}
		members = append(members, member{TradeDate: reference.TradeDate, Revision: hash, Role: "reference"})
	}
	payload, err := json.Marshal(members)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func sameAdjustmentFactorObservation(left, right model.AdjustmentFactor) bool {
	left.FetchedAt, right.FetchedAt = time.Time{}, time.Time{}
	left.SystemObservedAt, right.SystemObservedAt = nil, nil
	left.RecordedAt, right.RecordedAt = nil, nil
	if left.ProviderTime != nil {
		value := left.ProviderTime.UTC()
		left.ProviderTime = &value
	}
	if right.ProviderTime != nil {
		value := right.ProviderTime.UTC()
		right.ProviderTime = &value
	}
	if left.AvailableAt != nil {
		value := left.AvailableAt.UTC()
		left.AvailableAt = &value
	}
	if right.AvailableAt != nil {
		value := right.AvailableAt.UTC()
		right.AvailableAt = &value
	}
	return reflect.DeepEqual(left, right)
}

func factorBasisForAdjustment(basis model.AdjustmentBasis) model.AdjustmentFactorBasis {
	if basis == model.AdjustmentForward {
		return model.AdjustmentFactorForward
	}
	return model.AdjustmentFactorBackward
}

func applyAdjustmentFactorQuality(bar *model.DailyBar, factor model.AdjustmentFactor, role string) {
	if bar == nil || factor.QualityStatus != model.QualityDegraded {
		return
	}
	degradeQualityStatus(&bar.QualityStatus)
	appendReasonOnce(&bar.QualityReasons, "adjustment_factor_"+role+"_quality_degraded")
	for _, reason := range factor.QualityReasons {
		if reason != "" {
			appendReasonOnce(&bar.QualityReasons, "adjustment_factor_"+role+":"+reason)
		}
	}
}
