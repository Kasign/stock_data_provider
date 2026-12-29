package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

type DailyBarsBacktestSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

// DailyBarsBacktestSnapshotCreator 在同一 Run PIT 截止时间下读取正式与预热行情，再构建不可变快照并签发授权。
type DailyBarsBacktestSnapshotCreator struct {
	reader         app.DailyBarsV2Reader
	calendarReader app.TradingCalendarReader
	repository     snapshotport.DailyBarsBacktestSnapshotRepository
	owner          *DataAuthorizationOwner
}

func NewDailyBarsBacktestSnapshotCreator(reader app.DailyBarsV2Reader, repository snapshotport.DailyBarsBacktestSnapshotRepository, owner *DataAuthorizationOwner) (*DailyBarsBacktestSnapshotCreator, error) {
	if reader == nil || repository == nil || owner == nil {
		return nil, errors.New("daily-bars backtest snapshot creator unavailable")
	}
	calendarReader, _ := reader.(app.TradingCalendarReader)
	return &DailyBarsBacktestSnapshotCreator{
		reader: reader, calendarReader: calendarReader, repository: repository, owner: owner,
	}, nil
}
func (c *DailyBarsBacktestSnapshotCreator) Create(ctx context.Context, query app.DailyBarsQuery, purpose string) (DailyBarsBacktestSnapshotReferences, error) {
	if c == nil || c.reader == nil || c.repository == nil || c.owner == nil || ctx == nil {
		return DailyBarsBacktestSnapshotReferences{}, errors.New("daily-bars backtest snapshot creator unavailable")
	}
	_, caller, _, err := trustedDataPrincipal(ctx)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, err
	}
	read, err := c.reader.GetDailyBarsV2(ctx, query)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("read PIT daily bars for backtest: %w", classifyDailyBarsReadError(err))
	}
	input, err := app.BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("build full daily-bars backtest input: %w", err)
	}
	// 正式区间缺少交易日日线时，也必须切断指标历史，不能把缺口前后的收盘价拼成连续样本。
	c.recordMissingFormalTradingDays(ctx, query, &input.Payload)
	// 预热独立读取并保存；任何预热失败都只降低指标可评估性，不阻断正式回测。
	input.Payload.Warmup = c.buildWarmup(ctx, query, input.Payload.Bars[0].TradeDate)
	snapshot, err := app.BuildDailyBarsBacktestSnapshot(input, caller, purpose)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("build daily-bars backtest snapshot: %w", err)
	}
	if err = c.repository.SaveDailyBarsBacktestSnapshot(ctx, snapshot); err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("persist daily-bars backtest snapshot: %w", err)
	}
	authRef, err := c.owner.Issue(ctx, snapshot.Manifest.SnapshotRef, purpose)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("snapshot persisted but authorization was not issued: %w", err)
	}
	return DailyBarsBacktestSnapshotReferences{SnapshotRef: snapshot.Manifest.SnapshotRef, AuthorizationRef: authRef}, nil
}

// recordMissingFormalTradingDays 用同一 PIT 日历找出正式区间内完全缺失的交易日日线。
func (c *DailyBarsBacktestSnapshotCreator) recordMissingFormalTradingDays(
	ctx context.Context, query app.DailyBarsQuery, payload *app.DailyBarsBacktestPayload,
) {
	if payload == nil || len(payload.Bars) == 0 {
		return
	}
	addWarning := func(warning string) {
		payload.Warnings = append(payload.Warnings, warning)
		sort.Strings(payload.Warnings)
		payload.Warnings = uniqueBacktestWarmupDates(payload.Warnings)
		payload.QualityStatus = app.QualityDegraded
	}
	if c.calendarReader == nil || query.SystemObservedAtCutoff == nil || query.SystemObservedAtCutoff.IsZero() {
		addWarning("formal_trading_calendar_gap_check_unavailable")
		return
	}
	calendar, err := c.calendarReader.GetTradingCalendarAsOf(
		ctx, query.StartDate, query.EndDate, *query.SystemObservedAtCutoff,
	)
	if err != nil || calendar.CalendarRef != payload.TradingCalendarRef ||
		calendar.StartDate != query.StartDate || calendar.EndDate != query.EndDate ||
		len(calendar.TradingDates) == 0 {
		addWarning("formal_trading_calendar_gap_check_unavailable")
		return
	}
	if calendar.QualityStatus != app.QualityValid {
		addWarning("formal_trading_calendar_quality_degraded")
	}
	firstDate := payload.Bars[0].TradeDate
	barDates := make(map[string]bool, len(payload.Bars))
	for _, bar := range payload.Bars {
		barDates[bar.TradeDate] = true
	}
	excludedDates := make(map[string]bool, len(payload.ExcludedBars))
	for _, excluded := range payload.ExcludedBars {
		if excluded.TradeDate != "" {
			excludedDates[excluded.TradeDate] = true
		}
	}
	missing := make([]string, 0)
	for _, date := range calendar.TradingDates {
		parsed, parseErr := time.Parse("2006-01-02", date)
		if parseErr != nil || parsed.Format("2006-01-02") != date {
			addWarning("formal_trading_calendar_gap_check_unavailable")
			return
		}
		if date < firstDate || date > query.EndDate || barDates[date] || excludedDates[date] {
			continue
		}
		missing = append(missing, date)
	}
	sort.Strings(missing)
	missing = uniqueBacktestWarmupDates(missing)
	for _, date := range missing {
		payload.ExcludedBars = append(payload.ExcludedBars, app.DailyBarsBacktestExcludedBar{
			TradeDate: date, Reason: "missing_trading_day_bar_absent",
		})
	}
	if len(missing) > 0 {
		addWarning("formal_trading_days_missing_daily_bars")
	}
}

func (c *DailyBarsBacktestSnapshotCreator) buildWarmup(ctx context.Context, query app.DailyBarsQuery, firstBacktestDate string) app.DailyBarsBacktestWarmup {
	cutoff := query.SystemObservedAtCutoff
	warmup := app.DailyBarsBacktestWarmup{
		Status: "unavailable", CalendarQualityStatus: app.QualityUnknown,
		CalendarQualityReasons: []string{}, TradingDates: []string{},
		CoverageEvidence: app.DailyBarsBacktestCoverage{CalendarQualityStatus: app.QualityUnknown, Warnings: []string{}},
		Sources:          []app.DailyBarsBacktestSource{}, Bars: []app.DailyBarsBacktestBar{},
		ExcludedBars: []app.DailyBarsBacktestExcludedBar{}, Warnings: []string{},
	}
	if c.calendarReader == nil {
		warmup.Warnings = append(warmup.Warnings, "warmup_trading_calendar_reader_unavailable")
		return warmup
	}
	if cutoff == nil || cutoff.IsZero() {
		warmup.Warnings = append(warmup.Warnings, "warmup_pit_cutoff_unavailable")
		return warmup
	}
	start, err := time.Parse("2006-01-02", firstBacktestDate)
	if err != nil {
		warmup.Warnings = append(warmup.Warnings, "warmup_start_date_invalid")
		return warmup
	}
	end := start.AddDate(0, 0, -1)
	spanDays := 45
	var calendar app.TradingCalendarSnapshot
	foundCalendar := false
	for spanDays <= 365 {
		rangeStart := end.AddDate(0, 0, -spanDays+1).Format("2006-01-02")
		candidate, readErr := c.calendarReader.GetTradingCalendarAsOf(ctx, rangeStart, end.Format("2006-01-02"), *cutoff)
		if readErr != nil {
			warmup.Warnings = append(warmup.Warnings, "warmup_trading_calendar_unavailable: "+readErr.Error())
			break
		}
		if candidate.CalendarRef == "" || candidate.StartDate != rangeStart ||
			candidate.EndDate != end.Format("2006-01-02") {
			warmup.Warnings = append(warmup.Warnings, "warmup_trading_calendar_identity_mismatch")
			break
		}
		calendar = candidate
		foundCalendar = true
		dates := make([]string, 0, len(candidate.TradingDates))
		for _, date := range candidate.TradingDates {
			parsed, parseErr := time.Parse("2006-01-02", date)
			if parseErr == nil && parsed.Format("2006-01-02") == date && date < firstBacktestDate && date >= rangeStart && date <= end.Format("2006-01-02") {
				dates = append(dates, date)
			}
		}
		sort.Strings(dates)
		dates = uniqueBacktestWarmupDates(dates)
		if len(dates) >= 20 || spanDays == 365 {
			warmup.TradingDates = append([]string(nil), dates...)
			if len(warmup.TradingDates) > 20 {
				warmup.TradingDates = warmup.TradingDates[len(warmup.TradingDates)-20:]
			}
			break
		}
		spanDays *= 2
		if spanDays > 365 {
			spanDays = 365
		}
	}
	if !foundCalendar || len(warmup.TradingDates) == 0 {
		warmup.Warnings = append(warmup.Warnings, "warmup_trading_days_unavailable")
		return warmup
	}
	warmup.TradingCalendarRef = calendar.CalendarRef
	warmup.CalendarQualityStatus = calendar.QualityStatus
	if warmup.CalendarQualityStatus == "" {
		warmup.CalendarQualityStatus = app.QualityUnknown
	}
	warmup.CalendarQualityReasons = append([]string{}, calendar.QualityReasons...)
	warmup.StartDate = warmup.TradingDates[0]
	warmup.EndDate = warmup.TradingDates[len(warmup.TradingDates)-1]
	warmup.CoverageEvidence = app.DailyBarsBacktestCoverage{
		CalendarQualityStatus: calendar.QualityStatus,
		ExpectedTradingDays:   len(warmup.TradingDates), RequestedLimit: len(warmup.TradingDates),
		MinimumRequiredBars: 1, CoverageBasis: "exchange_calendar",
		CoverageSufficient: false, Warnings: []string{},
	}
	if len(warmup.TradingDates) < 20 {
		warmup.Warnings = append(warmup.Warnings, "warmup_history_contains_fewer_than_20_trading_days")
	}
	if calendar.QualityStatus != app.QualityValid {
		warmup.Warnings = append(warmup.Warnings, "warmup_trading_calendar_quality_degraded")
	}
	warmupQuery := app.DailyBarsQuery{
		Symbol: query.Symbol, StartDate: warmup.StartDate, EndDate: warmup.EndDate,
		Limit: len(warmup.TradingDates), AdjustmentBasis: query.AdjustmentBasis,
		SystemObservedAtCutoff: cutoff,
		AllowedProviderCodes:   append([]string(nil), query.AllowedProviderCodes...),
	}
	read, readErr := c.reader.GetDailyBarsV2(ctx, warmupQuery)
	if readErr != nil {
		warmup.Status = "insufficient"
		warmup.Warnings = append(warmup.Warnings, "warmup_daily_bars_unavailable: "+readErr.Error())
		return warmup
	}
	if read.TradingCalendarRef != nil {
		warmup.CoverageTradingCalendarRef = *read.TradingCalendarRef
	}
	coverageCalendarQuality := read.CoverageEvidence.CalendarQualityStatus
	if coverageCalendarQuality == "" {
		coverageCalendarQuality = app.QualityUnknown
	}
	coverageBasis := read.CoverageEvidence.CoverageBasis
	if coverageBasis == "" {
		coverageBasis = "not_evaluated"
	}
	warmup.CoverageEvidence = app.DailyBarsBacktestCoverage{
		CalendarQualityStatus: coverageCalendarQuality,
		ExpectedTradingDays:   read.CoverageEvidence.ExpectedTradingDays,
		RequestedLimit:        len(warmup.TradingDates),
		MinimumRequiredBars:   read.CoverageEvidence.MinimumRequiredBars,
		CoverageBasis:         coverageBasis,
		CoverageSufficient:    read.CoverageEvidence.CoverageSufficient,
		Warnings:              append([]string{}, read.CoverageEvidence.Warnings...),
	}
	if len(read.Bars) == 0 {
		warmup.Status = "insufficient"
		warmup.Warnings = append(warmup.Warnings, "warmup_daily_bars_empty")
		return warmup
	}
	// 预热历史可能不足 20 根，但仍可能满足较短指标窗口；不要因覆盖门槛高于实际读取数量而丢弃可用日线。
	buildQuery := warmupQuery
	if read.CoverageEvidence.MinimumRequiredBars > buildQuery.Limit &&
		read.CoverageEvidence.MinimumRequiredBars <= 1000 {
		buildQuery.Limit = read.CoverageEvidence.MinimumRequiredBars
	}
	warmupInput, buildErr := app.BuildDailyBarsBacktestInput(buildQuery, read)
	if buildErr != nil {
		warmup.Status = "insufficient"
		warmup.Warnings = append(warmup.Warnings, "warmup_daily_bars_not_usable: "+buildErr.Error())
		return warmup
	}
	warmup.Bars = warmupInput.Payload.Bars
	warmup.ExcludedBars = warmupInput.Payload.ExcludedBars
	warmup.Sources = warmupInput.Sources
	warmup.Warnings = append(warmup.Warnings, warmupInput.Payload.Warnings...)
	warmup.Warnings = append(warmup.Warnings, warmupInput.Payload.CoverageEvidence.Warnings...)
	selectedDates := make(map[string]bool, len(warmup.TradingDates))
	for _, date := range warmup.TradingDates {
		selectedDates[date] = true
	}
	calendarMismatch := false
	for _, bar := range warmup.Bars {
		if !selectedDates[bar.TradeDate] {
			calendarMismatch = true
			break
		}
	}
	if calendarMismatch {
		warmup.Warnings = append(warmup.Warnings, "warmup_daily_bars_calendar_date_mismatch")
	}
	if len(warmup.TradingDates) < 20 {
		warmup.Status = "insufficient"
	} else if len(warmup.Bars) == len(warmup.TradingDates) &&
		len(warmup.ExcludedBars) == 0 && !calendarMismatch &&
		warmupInput.Payload.QualityStatus == app.QualityValid &&
		warmup.CoverageEvidence.ExpectedTradingDays == len(warmup.TradingDates) &&
		warmup.CoverageEvidence.CoverageSufficient &&
		warmup.CalendarQualityStatus == app.QualityValid &&
		warmup.CoverageEvidence.CalendarQualityStatus == app.QualityValid {
		warmup.Status = "available"
	} else {
		warmup.Status = "degraded"
		warmup.Warnings = append(warmup.Warnings, "warmup_bars_or_coverage_incomplete")
	}
	return warmup
}

func uniqueBacktestWarmupDates(dates []string) []string {
	if len(dates) < 2 {
		return dates
	}
	out := dates[:1]
	for _, date := range dates[1:] {
		if date != out[len(out)-1] {
			out = append(out, date)
		}
	}
	return out
}

var ErrAuthorizedDailyBarsBacktestSnapshotUnavailable = errors.New("authorized daily-bars backtest snapshot reader unavailable")

// AuthorizedDailyBarsBacktestSnapshotReader 在 Repository 的同一事务快照上完成授权复核。
type AuthorizedDailyBarsBacktestSnapshotReader struct {
	repository app.DataAuthorizedDailyBarsBacktestRepository
	now        func() time.Time
}

func NewAuthorizedDailyBarsBacktestSnapshotReader(repository app.DataAuthorizedDailyBarsBacktestRepository) (*AuthorizedDailyBarsBacktestSnapshotReader, error) {
	if repository == nil {
		return nil, ErrAuthorizedDailyBarsBacktestSnapshotUnavailable
	}
	return &AuthorizedDailyBarsBacktestSnapshotReader{repository: repository, now: func() time.Time { return time.Now().UTC() }}, nil
}
func (r *AuthorizedDailyBarsBacktestSnapshotReader) Read(ctx context.Context, snapshotRef, authorizationRef, purpose string) (app.DailyBarsBacktestSnapshot, error) {
	if r == nil || r.repository == nil || ctx == nil {
		return app.DailyBarsBacktestSnapshot{}, ErrAuthorizedDailyBarsBacktestSnapshotUnavailable
	}
	_, subject, scopes, err := trustedDataPrincipal(ctx)
	if err != nil {
		return app.DailyBarsBacktestSnapshot{}, err
	}
	decision, snapshot, current, err := r.repository.ReadDataAuthorizedDailyBarsBacktestSnapshot(ctx, authorizationRef, snapshotRef)
	if err != nil {
		return app.DailyBarsBacktestSnapshot{}, err
	}
	var ref dataAuthorizationRef
	if json.Unmarshal(decision.AuthorizationRef, &ref) != nil {
		return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationInvalid
	}
	var policySnapshot authorizedDataPolicySnapshot
	if json.Unmarshal(decision.PolicySnapshot, &policySnapshot) != nil {
		return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationInvalid
	}
	if ref.SchemaVersion != "1.0.0" || ref.AuthorizationRef != authorizationRef || ref.PolicyOwner != "data" ||
		ref.Decision != "allowed" || ref.ContentLevel != "full" || ref.SubjectRef != subject || ref.ResourceRef != snapshotRef ||
		ref.PurposeCode != purpose || len(ref.Conditions) != 0 || ref.PolicyVersion != current.Version.PolicyVersion ||
		policySnapshot.SchemaVersion != "1.0.0" || policySnapshot.SnapshotRef != ref.PolicyVersion ||
		len(policySnapshot.Policies) != 1 || policySnapshot.Policies[0].PolicyType != authorization.DataAccessPolicyType ||
		policySnapshot.Policies[0].PolicyRef != authorization.DailyBarsV2PolicyRef ||
		policySnapshot.Policies[0].PolicyVersion != current.Version.PolicyVersion || snapshot.Manifest.SnapshotRef != snapshotRef {
		return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationDenied
	}
	now := r.now().UTC()
	if ref.ExpiresAt != nil {
		expiry, parseErr := time.Parse(time.RFC3339Nano, *ref.ExpiresAt)
		if parseErr != nil || !now.Before(expiry) {
			return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationDenied
		}
	}
	if err := authorization.Evaluate(current.Policy, authorization.AccessRequest{SubjectRef: subject, PurposeCode: purpose, Scopes: scopes, Now: now}); err != nil {
		return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationDenied
	}
	return snapshot, nil
}
