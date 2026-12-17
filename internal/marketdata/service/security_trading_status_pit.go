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
	sawUnknownAvailability := false
	sawFutureAvailability := false
	for index := range revisions {
		candidate := &revisions[index]
		if candidate.Source == "" || candidate.AvailableAt == nil || candidate.AvailableAt.IsZero() ||
			candidate.SystemObservedAt == nil || candidate.SystemObservedAt.IsZero() ||
			!serviceTimestampIsSane(*candidate.SystemObservedAt, now.UTC()) {
			sawUnknownAvailability = true
			continue
		}
		availableAt := candidate.AvailableAt.UTC()
		if availableAt.After(asOf) {
			sawFutureAvailability = true
			continue
		}
		if err := validateSecurityTradingStatusSnapshotAt(symbol, tradeDate, candidate.Source, candidate, now); err != nil {
			continue
		}
		score := securityTradingStatusEvidenceScore(candidate)
		fingerprintCandidate := *candidate
		fingerprintCandidate.FetchedAt = time.Time{}
		fingerprintCandidate.SystemObservedAt = nil
		fingerprintCandidate.RecordedAt = nil
		fingerprintBytes, _ := json.Marshal(fingerprintCandidate)
		fingerprint := string(fingerprintBytes)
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
		if best != nil && candidate.Source == best.Source && availableAt.Equal(bestAvailableAt) &&
			fingerprint != bestFingerprint {
			ambiguousBest = true
		}
	}
	if ambiguousBest {
		return nil, fmt.Errorf("%w: source_business_available_time_conflict", ErrSecurityTradingStatusAsOfNotFound)
	}
	if best != nil {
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
	if asOf.IsZero() || asOf.After(s.nowUTC()) {
		return nil, errors.New("security-trading-status as_of must be a valid non-future timestamp")
	}
	if date > s.nowUTC().In(marketLocation()).Format("2006-01-02") {
		return nil, errors.New("trade date must not be in the future in Asia/Shanghai")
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
	best, selectErr := selectSecurityTradingStatusAsOf(revisions, symbol, date, asOf, s.nowUTC())
	if selectErr != nil {
		return nil, selectErr
	}
	return best, nil
}
