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
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

func (s *DataService) SetMarketCapitalFlowProviders(providers []provider.MarketCapitalFlowProvider) {
	s.marketCapitalFlowProviders = append([]provider.MarketCapitalFlowProvider(nil), providers...)
}

func (s *DataService) MarketCapitalFlowProviders() []provider.MarketCapitalFlowProvider {
	return append([]provider.MarketCapitalFlowProvider(nil), s.marketCapitalFlowProviders...)
}

// MarketCapitalFlow returns provider-reported market-wide capital-flow history.
// It never derives a market total by summing a partial set of individual stocks.
func (s *DataService) MarketCapitalFlow(ctx context.Context, startDate, endDate string) (*model.MarketCapitalFlowSnapshot, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	start, err := time.Parse("2006-01-02", startDate)
	if err != nil || start.Format("2006-01-02") != startDate {
		return nil, false, errors.New("market-capital-flow start must use YYYY-MM-DD")
	}
	end, err := time.Parse("2006-01-02", endDate)
	if err != nil || end.Format("2006-01-02") != endDate || end.Before(start) {
		return nil, false, errors.New("market-capital-flow end must use YYYY-MM-DD and not precede start")
	}
	providers := s.MarketCapitalFlowProviders()
	activeProviders := make([]provider.MarketCapitalFlowProvider, 0, len(providers))
	providerNames := make([]string, 0, len(providers))
	for _, p := range providers {
		if p == nil {
			continue
		}
		activeProviders = append(activeProviders, p)
		providerNames = append(providerNames, p.Name())
	}
	if len(activeProviders) == 0 {
		return nil, false, errors.New("no market-capital-flow provider enabled")
	}
	// Provider chain changes must not reuse a snapshot cached under a previous source configuration.
	key := fmt.Sprintf("md:v2:market-capital-flow:%s:%s:%s", strings.Join(providerNames, ","), startDate, endDate)
	if data, ok, cacheErr := s.cache.Get(ctx, key); cacheErr == nil && ok {
		var cached model.MarketCapitalFlowSnapshot
		if json.Unmarshal(data, &cached) == nil && validateMarketCapitalFlowSnapshotAt(startDate, endDate, &cached, s.nowUTC()) == nil && cacheEntryWithinTTL(cached.FetchedAt, 15*time.Minute, s.nowUTC()) {
			return &cached, true, nil
		}
	}
	failures := make([]string, 0, len(providers))
	var degradedCandidate *model.MarketCapitalFlowSnapshot
	for _, p := range activeProviders {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		snapshot, fetchErr := p.FetchMarketCapitalFlow(ctx, startDate, endDate)
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if snapshot != nil && snapshot.Source != p.Name() {
			failures = append(failures, p.Name()+": provider source does not match configured provider")
			continue
		}
		if validateErr := validateMarketCapitalFlowSnapshotAt(startDate, endDate, snapshot, s.nowUTC()); validateErr != nil {
			failures = append(failures, p.Name()+": "+validateErr.Error())
			continue
		}
		if snapshot.QualityStatus == model.QualityValid {
			// valid 优先返回；只有更高质量结果才能提前结束 Provider 回退。
			if data, marshalErr := json.Marshal(snapshot); marshalErr == nil {
				if cacheErr := s.cache.Set(ctx, key, data, 15*time.Minute); cacheErr != nil && s.logger != nil {
					s.logger.Warn("cache market capital flow failed", "provider", p.Name(), "error", cacheErr)
				}
			}
			return snapshot, false, nil
		}
		// degraded 保留为候选，继续检查后续来源是否有更完整的市场观测。
		if betterMarketCapitalFlowSnapshot(snapshot, degradedCandidate) {
			degradedCandidate = snapshot
		}
	}
	if degradedCandidate != nil {
		if data, marshalErr := json.Marshal(degradedCandidate); marshalErr == nil {
			if cacheErr := s.cache.Set(ctx, key, data, 15*time.Minute); cacheErr != nil && s.logger != nil {
				s.logger.Warn("cache degraded market capital flow failed", "provider", degradedCandidate.Source, "error", cacheErr)
			}
		}
		return degradedCandidate, false, nil
	}
	if len(failures) == 0 {
		return nil, false, errors.New("no market-capital-flow provider is available")
	}
	return nil, false, fmt.Errorf("all market-capital-flow providers failed: %s", strings.Join(failures, "; "))
}

func betterMarketCapitalFlowSnapshot(candidate, current *model.MarketCapitalFlowSnapshot) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	candidateLatest, currentLatest := "", ""
	if len(candidate.Items) > 0 {
		candidateLatest = candidate.Items[len(candidate.Items)-1].TradeDate
	}
	if len(current.Items) > 0 {
		currentLatest = current.Items[len(current.Items)-1].TradeDate
	}
	// 先保证结果覆盖到更近的交易日，再比较区间长度和字段完整度。
	if candidateLatest != currentLatest {
		return candidateLatest > currentLatest
	}
	if candidate.Total != current.Total {
		return candidate.Total > current.Total
	}
	coverage := func(snapshot *model.MarketCapitalFlowSnapshot) int {
		count := 0
		for _, item := range snapshot.Items {
			for _, value := range []*float64{
				item.CloseSH, item.ChangePercentSH, item.CloseSZ, item.ChangePercentSZ,
				item.NetAmountCNY, item.NetAmountRatePercent, item.ExtraLargeNetInflowCNY,
				item.ExtraLargeNetInflowRatePct, item.LargeNetInflowCNY, item.LargeNetInflowRatePercent,
				item.MediumNetInflowCNY, item.MediumNetInflowRatePercent, item.SmallNetInflowCNY,
				item.SmallNetInflowRatePercent,
			} {
				if value != nil {
					count++
				}
			}
		}
		return count
	}
	if candidateCoverage, currentCoverage := coverage(candidate), coverage(current); candidateCoverage != currentCoverage {
		return candidateCoverage > currentCoverage
	}
	return candidate.FetchedAt.After(current.FetchedAt)
}

func validateMarketCapitalFlowSnapshot(startDate, endDate string, snapshot *model.MarketCapitalFlowSnapshot) error {
	return validateMarketCapitalFlowSnapshotAt(startDate, endDate, snapshot, platformtime.SystemClock{}.Now())
}

func validateMarketCapitalFlowSnapshotAt(startDate, endDate string, snapshot *model.MarketCapitalFlowSnapshot, now time.Time) error {
	if snapshot == nil {
		return errors.New("market-capital-flow provider returned an empty response")
	}
	if snapshot.StartDate != startDate || snapshot.EndDate != endDate {
		return errors.New("market-capital-flow date range mismatch")
	}
	if strings.TrimSpace(snapshot.Source) == "" || !hasIdentifiableSourceVersion(snapshot.SourceVersion) || snapshot.FetchedAt.IsZero() {
		return errors.New("market-capital-flow source, source_version or fetched_at is missing")
	}
	if snapshot.FetchedAt.After(now.UTC().Add(5 * time.Minute)) {
		return errors.New("market-capital-flow fetched_at is in the future")
	}
	if snapshot.QualityStatus != model.QualityValid && snapshot.QualityStatus != model.QualityDegraded {
		return fmt.Errorf("market-capital-flow quality %q is unsupported", snapshot.QualityStatus)
	}
	if snapshot.Total != len(snapshot.Items) || snapshot.Total <= 0 {
		return errors.New("market-capital-flow total does not match returned observations")
	}
	seen := make(map[string]bool, len(snapshot.Items))
	previousDate := ""
	hasUsableFlowMetric := false
	for _, item := range snapshot.Items {
		parsed, err := time.Parse("2006-01-02", item.TradeDate)
		if err != nil || parsed.Format("2006-01-02") != item.TradeDate || item.TradeDate < startDate || item.TradeDate > endDate {
			return fmt.Errorf("market-capital-flow contains an invalid/out-of-range trade date %q", item.TradeDate)
		}
		if seen[item.TradeDate] || (previousDate != "" && item.TradeDate <= previousDate) {
			return fmt.Errorf("market-capital-flow trade dates are duplicated or not ascending at %s", item.TradeDate)
		}
		seen[item.TradeDate] = true
		previousDate = item.TradeDate
		for _, value := range []*float64{
			item.CloseSH, item.ChangePercentSH, item.CloseSZ, item.ChangePercentSZ,
			item.NetAmountCNY, item.NetAmountRatePercent, item.ExtraLargeNetInflowCNY,
			item.ExtraLargeNetInflowRatePct, item.LargeNetInflowCNY, item.LargeNetInflowRatePercent,
			item.MediumNetInflowCNY, item.MediumNetInflowRatePercent, item.SmallNetInflowCNY,
			item.SmallNetInflowRatePercent,
		} {
			if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0)) {
				return fmt.Errorf("market-capital-flow row %s contains a non-finite value", item.TradeDate)
			}
		}
		for _, value := range []*float64{
			item.NetAmountCNY, item.NetAmountRatePercent,
			item.ExtraLargeNetInflowCNY, item.ExtraLargeNetInflowRatePct,
			item.LargeNetInflowCNY, item.LargeNetInflowRatePercent,
			item.MediumNetInflowCNY, item.MediumNetInflowRatePercent,
			item.SmallNetInflowCNY, item.SmallNetInflowRatePercent,
		} {
			if value != nil {
				hasUsableFlowMetric = true
				break
			}
		}
	}
	if !hasUsableFlowMetric {
		return errors.New("market-capital-flow snapshot contains no usable capital-flow metrics")
	}
	return nil
}
