package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

// SecurityTradingStatus loads historical name/risk-warning and suspension evidence for a date.
// It does not infer an absent ST marker when the provider cannot prove which name was effective.
func (s *DataService) SecurityTradingStatus(ctx context.Context, rawSymbol, rawTradeDate string) (*model.SecurityTradingStatusSnapshot, error) {
	if s == nil {
		return nil, errors.New("security-trading-status service is unavailable")
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	parsedDate, err := time.Parse("2006-01-02", strings.TrimSpace(rawTradeDate))
	if err != nil || parsedDate.Format("2006-01-02") != strings.TrimSpace(rawTradeDate) {
		return nil, fmt.Errorf("invalid trade date %q", rawTradeDate)
	}
	tradeDate := parsedDate.Format("2006-01-02")
	now := s.nowUTC()
	if tradeDate > now.In(marketLocation()).Format("2006-01-02") {
		return nil, errors.New("trade date must not be in the future in Asia/Shanghai")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 已结束的历史交易日优先复用本地 PIT 版本，避免每次创建 Run 都重新请求
	// stock_basic、namechange、trade_cal、stock_st 与 suspend_d。
	// 当前交易日仍实时刷新，避免盘中停复牌状态被旧快照遮蔽。
	if tradeDate < now.In(marketLocation()).Format("2006-01-02") && s.store != nil {
		revisions, readErr := s.store.ListSecurityTradingStatusAsOf(ctx, symbol, tradeDate, now)
		if readErr != nil {
			return nil, fmt.Errorf("read reusable historical security-trading-status revisions: %w", readErr)
		}
		if cached := reusableHistoricalSecurityTradingStatus(revisions, symbol, tradeDate, now); cached != nil {
			return cached, nil
		}
	}
	if len(s.securityTradingStatusProviders) == 0 {
		return nil, errors.New("no enabled security-trading-status provider")
	}
	var failures []string
	var best *model.SecurityTradingStatusSnapshot
	bestScore := -1
	for _, p := range s.securityTradingStatusProviders {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		candidate, fetchErr := p.FetchSecurityTradingStatus(ctx, symbol, tradeDate)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if err := validateSecurityTradingStatusSnapshotAt(symbol, tradeDate, p.Name(), candidate, s.nowUTC()); err != nil {
			failures = append(failures, p.Name()+": "+err.Error())
			continue
		}
		if s.store != nil {
			if saveErr := s.store.SaveSecurityTradingStatus(ctx, candidate); saveErr != nil {
				candidate.QualityStatus = model.QualityDegraded
				candidate.QualityReasons = appendReason(candidate.QualityReasons, "security_trading_status_revision_persistence_failed")
				if s.logger != nil {
					s.logger.Warn("security-trading-status revision write failed", "symbol", symbol, "trade_date", tradeDate, "source", p.Name(), "error", saveErr)
				}
			} else if revisions, readErr := s.store.ListSecurityTradingStatusAsOf(ctx, symbol, tradeDate, s.nowUTC()); readErr == nil {
				// SystemObservedAt/RecordedAt 仅回填审计信息；缺失审计时间不能降低来源事实的业务质量。
				for index := range revisions {
					if revisions[index].Source == p.Name() {
						candidate.SystemObservedAt = revisions[index].SystemObservedAt
						candidate.RecordedAt = revisions[index].RecordedAt
						break
					}
				}
			} else if s.logger != nil {
				s.logger.Warn("security-trading-status audit metadata lookup failed", "symbol", symbol, "trade_date", tradeDate, "source", p.Name(), "error", readErr)
			}
		}
		score := securityTradingStatusEvidenceScore(candidate)
		if score > bestScore {
			best, bestScore = candidate, score
		}
		if score >= 100 {
			return candidate, nil
		}
	}
	if best != nil {
		return best, nil
	}
	if len(failures) == 0 {
		return nil, errors.New("all security-trading-status providers returned no usable data")
	}
	return nil, fmt.Errorf("all security-trading-status providers failed: %s", strings.Join(failures, "; "))
}

// reusableHistoricalSecurityTradingStatus 只复用已持久化且核心交易事实完整的历史版本。
// 缺少风险警示、停牌、上市或交易日事实时继续请求 Provider，避免把暂时缺失永久缓存。
func reusableHistoricalSecurityTradingStatus(
	revisions []model.SecurityTradingStatusSnapshot,
	symbol, tradeDate string,
	now time.Time,
) *model.SecurityTradingStatusSnapshot {
	var best *model.SecurityTradingStatusSnapshot
	bestScore := -1
	for index := range revisions {
		candidate := &revisions[index]
		if candidate.AvailableAt == nil || candidate.AvailableAt.IsZero() || candidate.AvailableAt.After(now) ||
			candidate.FetchedAt.IsZero() || candidate.FetchedAt.After(now) ||
			(candidate.QualityStatus != model.QualityValid && candidate.QualityStatus != model.QualityDegraded) ||
			candidate.RiskWarningStatus == model.RiskWarningUnknown ||
			candidate.SuspensionStatus == model.SuspensionStatusUnknown ||
			!candidate.TradingDayKnown || !candidate.ListingStatusKnown {
			continue
		}
		if err := validateSecurityTradingStatusSnapshotAt(symbol, tradeDate, candidate.Source, candidate, now); err != nil {
			continue
		}
		score := securityTradingStatusEvidenceScore(candidate)
		if best == nil || score > bestScore ||
			(score == bestScore && best.AvailableAt != nil && candidate.AvailableAt.After(*best.AvailableAt)) {
			copy := *candidate
			copy.QualityReasons = append([]string(nil), candidate.QualityReasons...)
			copy.QualityDiagnostics = append([]model.SecurityTradingStatusQualityDiagnostic(nil), candidate.QualityDiagnostics...)
			best, bestScore = &copy, score
		}
	}
	return best
}

func validateSecurityTradingStatusSnapshot(symbol, tradeDate, providerName string, snapshot *model.SecurityTradingStatusSnapshot) error {
	return validateSecurityTradingStatusSnapshotAt(symbol, tradeDate, providerName, snapshot, platformtime.SystemClock{}.Now())
}

func validateSecurityTradingStatusSnapshotAt(symbol, tradeDate, providerName string, snapshot *model.SecurityTradingStatusSnapshot, now time.Time) error {
	return validateSecurityTradingStatusSnapshotWithAuditAt(symbol, tradeDate, providerName, snapshot, now, true)
}

// validateSecurityTradingStatusSnapshotForPITAt 不用本地采集时间判断历史交易状态是否有效。
func validateSecurityTradingStatusSnapshotForPITAt(symbol, tradeDate, providerName string, snapshot *model.SecurityTradingStatusSnapshot, now time.Time) error {
	return validateSecurityTradingStatusSnapshotWithAuditAt(symbol, tradeDate, providerName, snapshot, now, false)
}

func validateSecurityTradingStatusSnapshotWithAuditAt(
	symbol, tradeDate, providerName string, snapshot *model.SecurityTradingStatusSnapshot, now time.Time, validateAudit bool,
) error {
	if snapshot == nil {
		return errors.New("security-trading-status provider returned an empty snapshot")
	}
	returnedSymbol, err := normalize.NormalizeSymbol(snapshot.Symbol)
	if err != nil || returnedSymbol != symbol || snapshot.TradeDate != tradeDate {
		return fmt.Errorf("security-trading-status identity mismatch: requested %s/%s, got %q/%s", symbol, tradeDate, snapshot.Symbol, snapshot.TradeDate)
	}
	if strings.TrimSpace(snapshot.Source) == "" || snapshot.Source != providerName ||
		!hasIdentifiableSourceVersion(snapshot.SourceVersion) ||
		(validateAudit && !serviceTimestampIsSane(snapshot.FetchedAt, now.UTC())) {
		return errors.New("security-trading-status source, version or required fetched_at is missing/invalid")
	}
	if (strings.TrimSpace(snapshot.RiskWarningSource) == "") != (strings.TrimSpace(snapshot.RiskWarningSourceVersion) == "") ||
		(snapshot.RiskWarningSourceVersion != "" && !hasIdentifiableSourceVersion(snapshot.RiskWarningSourceVersion)) {
		return errors.New("risk-warning source and source version must be provided together")
	}
	if (strings.TrimSpace(snapshot.SecurityNameSource) == "") != (strings.TrimSpace(snapshot.SecurityNameSourceVersion) == "") ||
		(snapshot.SecurityNameSourceVersion != "" && !hasIdentifiableSourceVersion(snapshot.SecurityNameSourceVersion)) {
		return errors.New("security-name source and source version must be provided together")
	}
	if strings.TrimSpace(snapshot.SecurityName) != "" && snapshot.NameEffectiveFrom == "" &&
		(snapshot.SecurityNameSource == "" || !hasIdentifiableSourceVersion(snapshot.SecurityNameSourceVersion)) {
		return errors.New("exact-date security name requires independent source provenance")
	}
	switch snapshot.DelistingStatus {
	case model.DelistingStatusUnknown:
		if snapshot.QualityStatus == model.QualityValid {
			return errors.New("unknown delisting status cannot be marked valid")
		}
	case model.DelistingStatusNormal, model.DelistingStatusDelistingRisk, model.DelistingStatusDelistingPeriod:
	default:
		return fmt.Errorf("unsupported delisting status %q", snapshot.DelistingStatus)
	}
	switch snapshot.RiskWarningStatus {
	case model.RiskWarningUnknown:
		if snapshot.QualityStatus == model.QualityValid {
			return errors.New("unknown risk-warning status cannot be marked valid")
		}
	case model.RiskWarningNormal, model.RiskWarningApplied:
		if strings.TrimSpace(snapshot.SecurityName) == "" {
			if strings.TrimSpace(snapshot.RiskWarningSource) == "" || !hasIdentifiableSourceVersion(snapshot.RiskWarningSourceVersion) {
				return errors.New("known risk-warning status requires either an effective historical name or independent dated source provenance")
			}
		} else if snapshot.NameEffectiveFrom != "" {
			start, parseErr := time.Parse("2006-01-02", snapshot.NameEffectiveFrom)
			if parseErr != nil || start.Format("2006-01-02") != snapshot.NameEffectiveFrom || snapshot.NameEffectiveFrom > tradeDate {
				return errors.New("effective historical name does not prove its start date")
			}
			if snapshot.NameEffectiveTo != "" {
				end, endErr := time.Parse("2006-01-02", snapshot.NameEffectiveTo)
				if endErr != nil || end.Format("2006-01-02") != snapshot.NameEffectiveTo || snapshot.NameEffectiveTo < tradeDate {
					return errors.New("effective historical name does not cover requested date")
				}
			}
		} else if snapshot.SecurityNameSource == "" || !hasIdentifiableSourceVersion(snapshot.SecurityNameSourceVersion) {
			return errors.New("exact-date historical name requires source provenance")
		}
	default:
		return fmt.Errorf("unsupported risk-warning status %q", snapshot.RiskWarningStatus)
	}
	if snapshot.TradingDayKnown {
		if snapshot.SuspensionStatus == model.SuspensionStatusNotTradingDay && snapshot.IsTradingDay {
			return errors.New("non-trading-day suspension state conflicts with trading calendar")
		}
		if !snapshot.IsTradingDay && snapshot.SuspensionStatus != model.SuspensionStatusNotTradingDay &&
			snapshot.SuspensionStatus != model.SuspensionStatusUnknown {
			return errors.New("suspension state conflicts with non-trading date")
		}
		switch snapshot.SuspensionStatus {
		case model.SuspensionStatusNotTradingDay, model.SuspensionStatusNoEvent,
			model.SuspensionStatusSuspended, model.SuspensionStatusIntraday,
			model.SuspensionStatusResumed, model.SuspensionStatusUnknown:
		default:
			return fmt.Errorf("unsupported suspension status %q", snapshot.SuspensionStatus)
		}
	} else if snapshot.SuspensionStatus != model.SuspensionStatusUnknown {
		return errors.New("suspension status cannot be known without a verified trading-calendar status")
	}
	if snapshot.ListingStatusKnown {
		listingDate, parseErr := time.Parse("2006-01-02", snapshot.ListingDate)
		if parseErr != nil || listingDate.Format("2006-01-02") != snapshot.ListingDate {
			return errors.New("listing date is invalid")
		}
		requestedDate := parsedDateOrZero(tradeDate)
		if listingDate.After(requestedDate) {
			if snapshot.ListingTradingDayNumber != 0 {
				return errors.New("pre-listing status must have a zero listing trading-day number")
			}
		} else if snapshot.ListingTradingDayNumber < 1 {
			return errors.New("listed security must have a positive listing trading-day number")
		}
	}
	switch snapshot.QualityStatus {
	case model.QualityValid, model.QualityDegraded, model.QualityUnknown:
	default:
		return fmt.Errorf("unsupported security-trading-status quality %q", snapshot.QualityStatus)
	}
	if (strings.TrimSpace(snapshot.SuspensionSource) != "" && strings.TrimSpace(snapshot.SuspensionSourceVersion) == "") ||
		(strings.TrimSpace(snapshot.SuspensionSource) == "" && strings.TrimSpace(snapshot.SuspensionSourceVersion) != "") {
		return errors.New("suspension source and source version must be provided together")
	}
	if snapshot.SuspensionStatus != model.SuspensionStatusUnknown &&
		snapshot.SuspensionSource != "" && !hasIdentifiableSourceVersion(snapshot.SuspensionSourceVersion) {
		return errors.New("known suspension status has an invalid source version")
	}
	if snapshot.RiskWarningStatus == model.RiskWarningUnknown ||
		snapshot.DelistingStatus == model.DelistingStatusUnknown ||
		!snapshot.TradingDayKnown || snapshot.SuspensionStatus == model.SuspensionStatusUnknown ||
		!snapshot.ListingStatusKnown {
		if snapshot.QualityStatus == model.QualityValid {
			return errors.New("incomplete historical security status cannot be marked valid")
		}
	}
	return nil
}

func parsedDateOrZero(value string) time.Time {
	parsed, _ := time.Parse("2006-01-02", value)
	return parsed
}

func securityTradingStatusEvidenceScore(snapshot *model.SecurityTradingStatusSnapshot) int {
	if snapshot == nil {
		return -1
	}
	score := 0
	switch snapshot.QualityStatus {
	case model.QualityValid:
		score += 100
	case model.QualityDegraded:
		score += 40
	case model.QualityUnknown:
		score += 10
	}
	if snapshot.RiskWarningStatus != model.RiskWarningUnknown {
		score += 10
	}
	if snapshot.TradingDayKnown {
		score += 10
	}
	if snapshot.SuspensionStatus != model.SuspensionStatusUnknown {
		score += 10
	}
	if snapshot.ListingStatusKnown {
		score += 5
	}
	return score
}
