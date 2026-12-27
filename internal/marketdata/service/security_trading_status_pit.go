package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
)

var (
	ErrSecurityTradingStatusAsOfUnavailable = errors.New("security-trading-status point-in-time storage is not enabled")
	// ErrSecurityTradingStatusAsOfNotFound 是输入缺口哨兵，权威定义在 app 包：
	// Application 层据此把"缺 PIT 交易状态"分类成输入不可用。
	ErrSecurityTradingStatusAsOfNotFound = app.ErrTradingStatusPITNotFound
)

// securityTradingStatusBusinessFingerprint 只比较业务事实和来源业务时间，排除本地审计及质量诊断字段。
func securityTradingStatusBusinessFingerprint(snapshot *model.SecurityTradingStatusSnapshot) string {
	if snapshot == nil {
		return "nil-security-trading-status"
	}
	fingerprint := *snapshot
	fingerprint.Source = ""
	fingerprint.SourceVersion = ""
	fingerprint.SecurityNameSource = ""
	fingerprint.SecurityNameSourceVersion = ""
	fingerprint.RiskWarningSource = ""
	fingerprint.RiskWarningSourceVersion = ""
	fingerprint.ListingDateSource = ""
	fingerprint.ListingDateSourceVersion = ""
	fingerprint.SuspensionSource = ""
	fingerprint.SuspensionSourceVersion = ""
	fingerprint.FetchedAt = time.Time{}
	fingerprint.SystemObservedAt = nil
	fingerprint.RecordedAt = nil
	fingerprint.QualityStatus = ""
	fingerprint.QualityReasons = nil
	fingerprint.QualityDiagnostics = nil
	payload, err := json.Marshal(fingerprint)
	if err != nil {
		return "invalid-security-trading-status-business-payload"
	}
	return string(payload)
}

func selectSecurityTradingStatusAsOf(
	revisions []model.SecurityTradingStatusSnapshot,
	symbol, tradeDate string,
	asOf, now time.Time,
) (*model.SecurityTradingStatusSnapshot, error) {
	var best *model.SecurityTradingStatusSnapshot
	bestScore := -1
	var bestAvailableAt time.Time
	var bestFingerprint string
	ambiguousBest := false
	unknownAvailabilitySources := make(map[string]struct{})
	sawUnknownAvailability := false
	sawFutureAvailability := false
	for index := range revisions {
		candidate := &revisions[index]
		if candidate.Source == "" {
			continue
		}
		if err := validateSecurityTradingStatusSnapshotForPITAt(symbol, tradeDate, candidate.Source, candidate, now); err != nil {
			continue
		}
		if candidate.AvailableAt == nil || candidate.AvailableAt.IsZero() {
			sawUnknownAvailability = true
			unknownAvailabilitySources[candidate.Source] = struct{}{}
			continue
		}
		availableAt := candidate.AvailableAt.UTC()
		if availableAt.After(asOf) {
			sawFutureAvailability = true
			continue
		}
		score := securityTradingStatusEvidenceScore(candidate)
		fingerprint := securityTradingStatusBusinessFingerprint(candidate)
		currentSource := ""
		if best != nil {
			currentSource = best.Source
		}
		// 同一来源的版本必须先按来源业务可用时间排序，质量等级不能让旧版本覆盖新修订。
		if preferPITSourceRevision(candidate.Source, availableAt, score, currentSource, bestAvailableAt, bestScore) {
			copy := *candidate
			copy.QualityReasons = append([]string(nil), candidate.QualityReasons...)
			copy.QualityDiagnostics = append([]model.SecurityTradingStatusQualityDiagnostic(nil), candidate.QualityDiagnostics...)
			best, bestScore, bestAvailableAt = &copy, score, availableAt
			bestFingerprint = fingerprint
			ambiguousBest = false
			continue
		}
		// 同一来源同一业务时间，或不同来源同质量/同业务时间，都是并列候选。
		if best == nil || !samePITSourceRevisionPriority(candidate.Source, availableAt, score,
			best.Source, bestAvailableAt, bestScore) {
			continue
		}
		if fingerprint != bestFingerprint {
			ambiguousBest = true
			continue
		}
		if (candidate.Source == best.Source && score > bestScore) ||
			(candidate.Source != best.Source && candidate.Source < best.Source) {
			copy := *candidate
			copy.QualityReasons = append([]string(nil), candidate.QualityReasons...)
			copy.QualityDiagnostics = append([]model.SecurityTradingStatusQualityDiagnostic(nil), candidate.QualityDiagnostics...)
			best, bestScore, bestAvailableAt = &copy, score, availableAt
			bestFingerprint = fingerprint
		}
	}
	if ambiguousBest {
		return nil, fmt.Errorf("%w: source_business_available_time_conflict", ErrSecurityTradingStatusAsOfNotFound)
	}
	if best != nil {
		if _, hasUnknownRevision := unknownAvailabilitySources[best.Source]; hasUnknownRevision {
			return nil, fmt.Errorf("%w: source_business_available_time_unknown_for_selected_source", ErrSecurityTradingStatusAsOfNotFound)
		}
		return best, nil
	}
	if sawUnknownAvailability {
		return nil, fmt.Errorf("%w: source_business_available_time_unknown", ErrSecurityTradingStatusAsOfNotFound)
	}
	if sawFutureAvailability {
		return nil, fmt.Errorf("%w: source_business_available_time_after_research_cutoff", ErrSecurityTradingStatusAsOfNotFound)
	}
	return nil, ErrSecurityTradingStatusAsOfNotFound
}

// SecurityTradingStatusAsOf only reads the append-only local revision table.
// It never calls live Providers or substitutes a currently fetched historical record.
func (s *DataService) SecurityTradingStatusAsOf(ctx context.Context, rawSymbol, rawTradeDate string, asOf time.Time) (*model.SecurityTradingStatusSnapshot, error) {
	if s == nil {
		return nil, ErrSecurityTradingStatusAsOfUnavailable
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	date := strings.TrimSpace(rawTradeDate)
	parsedDate, err := time.Parse("2006-01-02", date)
	if err != nil || parsedDate.Format("2006-01-02") != date {
		return nil, fmt.Errorf("invalid trade date %q", rawTradeDate)
	}
	if asOf.IsZero() {
		return nil, errors.New("security-trading-status as_of timestamp is required")
	}
	// 目标交易日必须不晚于本次研究截止日，而不是不晚于 Data 进程自己的当前日期。
	// 这样 Risk 的历史交易日查询不会受数据库时钟与应用时钟的轻微偏差影响。
	if date > asOf.In(marketLocation()).Format("2006-01-02") {
		return nil, errors.New("trade date must not be after the research cutoff date in Asia/Shanghai")
	}
	if s.store == nil {
		return nil, ErrSecurityTradingStatusAsOfUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	revisions, err := s.store.ListSecurityTradingStatusAsOf(ctx, symbol, date, asOf)
	if err != nil {
		return nil, wrapPITStorageFailure(err)
	}
	best, selectErr := selectSecurityTradingStatusAsOf(revisions, symbol, date, asOf, asOf)
	if selectErr != nil {
		return nil, selectErr
	}
	return best, nil
}
