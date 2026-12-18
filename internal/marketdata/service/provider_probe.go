package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/freshness"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

// ErrProviderProbePersistence 表示探测结果历史写入失败。
var ErrProviderProbePersistence = errors.New("provider-probe persistence failed")

var (
	probeHTTPStatusPattern = regexp.MustCompile(`(?i)\bHTTP(?:\s+status)?\s*[:=]?\s*(\d{3})\b`)
	probeURLQueryPattern   = regexp.MustCompile(`(?i)(https?://[^\s"'?]+)\?[^\s"' ]*`)
	probeSecretPattern     = regexp.MustCompile(`(?i)(token|api[_-]?key|apikey|cookie|authorization)(["'=:\s]+)([^&\s,;"']+)`)
)

type providerProbeFunc func(context.Context) (model.QualityStatus, string, []string, error)
type providerProbeJob struct {
	provider        string
	capability      string
	adjustmentBasis model.AdjustmentBasis
	run             providerProbeFunc
}

type providerProbeEvidenceContextKey struct{}

type providerProbeEvidence struct {
	sampleSymbol       string
	sampleMarket       string
	sampleDate         string
	rowsReturned       int
	rowsValidated      int
	coverageTotal      *int
	coveragePopulation string
	coverageSource     string
	coverageReturned   *int
	coverageValidated  *int
	coverageMissing    *int
	coverageExcluded   *int
	coverageRatio      *float64
	coverageDimensions []model.ProviderProbeCoverageDimension
	providerTime       *time.Time
	providerTimeType   string
	fetchedAt          *time.Time
	dailySnapshot      *provider.CrossProviderDailySnapshot
	validationReport   validation.Report
}

func recordProviderProbeCoverage(ctx context.Context, coverage float64) {
	evidence, ok := ctx.Value(providerProbeEvidenceContextKey{}).(*providerProbeEvidence)
	if !ok || evidence == nil || math.IsNaN(coverage) || math.IsInf(coverage, 0) || coverage < 0 || coverage > 1 {
		return
	}
	evidence.coverageRatio = &coverage
}

func recordProviderProbeCoverageCounts(ctx context.Context, total, returned, validated, missing, excluded int, population, source string) {
	evidence, ok := ctx.Value(providerProbeEvidenceContextKey{}).(*providerProbeEvidence)
	if !ok || evidence == nil || total <= 0 || returned < 0 || validated < 0 || missing < 0 || excluded < 0 ||
		returned > total || validated > returned || returned != validated+excluded || total != validated+missing+excluded ||
		strings.TrimSpace(population) == "" || strings.TrimSpace(source) == "" {
		return
	}
	ratio := float64(validated) / float64(total)
	evidence.coverageTotal = &total
	evidence.coveragePopulation = population
	evidence.coverageSource = source
	evidence.coverageReturned = &returned
	evidence.coverageValidated = &validated
	evidence.coverageMissing = &missing
	evidence.coverageExcluded = &excluded
	evidence.coverageRatio = &ratio
}

func buildMarketBreadthCoverageDimensions(snapshot *model.MarketBreadthSnapshot) []model.ProviderProbeCoverageDimension {
	if snapshot == nil || snapshot.TotalSecurities <= 0 ||
		snapshot.CoveredSecurities < 0 || snapshot.CoveredSecurities > snapshot.TotalSecurities ||
		snapshot.UnclassifiedCount < 0 || snapshot.UnclassifiedCount > snapshot.CoveredSecurities ||
		snapshot.QuoteTimestampCoverageCount < 0 || snapshot.QuoteTimestampCoverageCount > snapshot.CoveredSecurities ||
		snapshot.AmountCoverageCount < 0 || snapshot.AmountCoverageCount > snapshot.CoveredSecurities {
		return nil
	}

	total, returned := snapshot.TotalSecurities, snapshot.CoveredSecurities
	build := func(dimension, source string, validated, excluded int) model.ProviderProbeCoverageDimension {
		missing := total - returned
		return model.ProviderProbeCoverageDimension{
			Dimension: dimension, Population: "provider_universe", Source: source,
			Total: total, Returned: returned, Validated: validated,
			Missing: missing, Excluded: excluded, Ratio: float64(validated) / float64(total),
		}
	}
	return []model.ProviderProbeCoverageDimension{
		build("quote_response", "market_breadth.covered_securities", returned, 0),
		build("price_classification", "market_breadth.unclassified_count", returned-snapshot.UnclassifiedCount, snapshot.UnclassifiedCount),
		build("quote_timestamp", "market_breadth.quote_timestamp_coverage_count", snapshot.QuoteTimestampCoverageCount, returned-snapshot.QuoteTimestampCoverageCount),
		build("amount", "market_breadth.amount_coverage_count", snapshot.AmountCoverageCount, returned-snapshot.AmountCoverageCount),
	}
}

func recordProviderProbeCoverageDimensions(ctx context.Context, dimensions []model.ProviderProbeCoverageDimension) {
	evidence, ok := ctx.Value(providerProbeEvidenceContextKey{}).(*providerProbeEvidence)
	if !ok || evidence == nil || len(dimensions) == 0 {
		return
	}
	evidence.coverageDimensions = append([]model.ProviderProbeCoverageDimension(nil), dimensions...)
}

func recordProviderProbeTimeSemantics(ctx context.Context, semantics string) {
	evidence, ok := ctx.Value(providerProbeEvidenceContextKey{}).(*providerProbeEvidence)
	if !ok || evidence == nil {
		return
	}
	evidence.providerTimeType = strings.TrimSpace(semantics)
}

func recordProviderProbeFetchedAt(ctx context.Context, fetchedAt time.Time) {
	evidence, ok := ctx.Value(providerProbeEvidenceContextKey{}).(*providerProbeEvidence)
	if !ok || evidence == nil || fetchedAt.IsZero() {
		return
	}
	value := fetchedAt
	evidence.fetchedAt = &value
}

func recordProviderProbeDailySnapshot(ctx context.Context, snapshot *provider.CrossProviderDailySnapshot) {
	evidence, ok := ctx.Value(providerProbeEvidenceContextKey{}).(*providerProbeEvidence)
	if !ok || evidence == nil || snapshot == nil {
		return
	}
	evidence.dailySnapshot = snapshot
}

func recordProviderProbeEvidence(ctx context.Context, symbol, sampleDate string, rowsReturned, rowsValidated int, providerTime *time.Time) {
	evidence, ok := ctx.Value(providerProbeEvidenceContextKey{}).(*providerProbeEvidence)
	if !ok || evidence == nil {
		return
	}
	evidence.sampleSymbol = symbol
	if separator := strings.LastIndex(symbol, "."); separator >= 0 && separator+1 < len(symbol) {
		market := strings.ToUpper(symbol[separator+1:])
		if market == "SH" || market == "SZ" || market == "BJ" {
			evidence.sampleMarket = market
		}
	}
	if sampleDate == "" && providerTime != nil && !providerTime.IsZero() {
		sampleDate = providerTime.In(marketLocation()).Format("2006-01-02")
	}
	evidence.sampleDate = sampleDate
	evidence.rowsReturned = rowsReturned
	evidence.rowsValidated = rowsValidated
	evidence.providerTime = providerTime
}

// ProviderProbeOptions 控制主动诊断的执行范围和单项超时。
// ProviderProbeOptions 保留 service 包兼容名，定义统一归属 Data model。
type ProviderProbeOptions = model.ProviderProbeOptions

// normalizeDailyBarProbeRange 校验显式历史日 K 探测窗口；日期按 Asia/Shanghai 交易日解释。
func normalizeDailyBarProbeRange(startText, endText string) (string, string, error) {
	return normalizeDailyBarProbeRangeAt(startText, endText, platformtime.SystemClock{}.Now())
}

func normalizeDailyBarProbeRangeAt(startText, endText string, now time.Time) (string, string, error) {
	startText = strings.TrimSpace(startText)
	endText = strings.TrimSpace(endText)
	if startText == "" && endText == "" {
		return "", "", nil
	}
	if startText == "" || endText == "" {
		return "", "", errors.New("provider-probe daily_bar_start_date and daily_bar_end_date must be provided together")
	}
	start, err := time.ParseInLocation("2006-01-02", startText, marketLocation())
	if err != nil {
		return "", "", fmt.Errorf("provider-probe daily_bar_start_date must use YYYY-MM-DD: %w", err)
	}
	end, err := time.ParseInLocation("2006-01-02", endText, marketLocation())
	if err != nil {
		return "", "", fmt.Errorf("provider-probe daily_bar_end_date must use YYYY-MM-DD: %w", err)
	}
	if start.After(end) {
		return "", "", errors.New("provider-probe daily_bar_start_date must not be after daily_bar_end_date")
	}
	if end.Format("2006-01-02") > now.In(marketLocation()).Format("2006-01-02") {
		return "", "", errors.New("provider-probe daily_bar_end_date must not be after today in Asia/Shanghai")
	}
	// 最多 31 个自然日（首尾均包含），限制历史 Probe 的 Provider 请求成本。
	if end.Sub(start) > 30*24*time.Hour {
		return "", "", errors.New("provider-probe daily-bar date range must not exceed 31 calendar days")
	}
	return start.Format("2006-01-02"), end.Format("2006-01-02"), nil
}

// ProbeProviderCapabilities 保留旧调用方式，默认执行全部诊断能力。
func (s *DataService) ProbeProviderCapabilities(ctx context.Context) (*model.ProviderProbeRun, error) {
	return s.ProbeProviderCapabilitiesWithOptions(ctx, ProviderProbeOptions{Scope: "all", TimeoutSeconds: 12})
}

// fundamentalsProbePeriod 选择已过半年度报告披露截止期的 Q2 样本，避免年初探测未来报告期。
func fundamentalsProbePeriod(now time.Time) (int, int) {
	local := now.In(marketLocation())
	year := local.Year()
	if local.Month() < time.September {
		year--
	}
	return year, 2
}

// validateFundamentalsProbeSnapshot 对同一请求期复用字段级 Reporter 与 Service 业务校验。
// 两层校验必须使用 Provider 实际请求的 year/quarter，不能重新推导当前自然年。
func validateFundamentalsProbeSnapshot(
	ctx context.Context,
	symbol string,
	year, quarter int,
	snapshot *model.FundamentalsSnapshot,
	now time.Time,
) error {
	report := validation.ValidateFundamentalsSnapshotAt(snapshot, symbol, year, quarter, now)
	validation.AddContextReport(ctx, report)
	if report.HasErrors() {
		return errors.New("fundamentals field validation failed")
	}
	return validateFundamentalsSnapshot(symbol, year, quarter, snapshot)
}

// ProbeProviderCapabilitiesWithOptions 主动探测已启用 Provider 的能力。
// 每个探测直接调用对应 Provider，不经过业务请求的熔断统计；单项超时和并发均受限。
func (s *DataService) ProbeProviderCapabilitiesWithOptions(ctx context.Context, options ProviderProbeOptions) (*model.ProviderProbeRun, error) {
	ctx, request, err := s.normalizeProviderProbeRequest(ctx, options)
	if err != nil {
		return nil, err
	}
	options = request.options
	selectedChecks := request.selectedChecks
	requestedChecks := request.requestedChecks
	selected := request.selectedCapabilities
	probeSymbol := request.probeSymbol
	selectedMarket := request.selectedMarket
	run := request.run
	jobs := s.buildProviderProbeJobs(ctx, options, selected, probeSymbol)
	// 固定核心能力清单：未注册 Provider 的能力也必须显式出现在诊断报告中。
	requiredCapabilities := make([]string, 0, len(selected))
	for capability := range selected {
		requiredCapabilities = append(requiredCapabilities, capability)
	}
	sort.Strings(requiredCapabilities)
	filteredJobs := make([]providerProbeJob, 0, len(jobs))
	for _, job := range jobs {
		if selected[job.capability] {
			filteredJobs = append(filteredJobs, job)
		}
	}
	jobs = filteredJobs
	configured := make(map[string]bool, len(requiredCapabilities))
	for _, job := range jobs {
		configured[job.capability] = true
	}
	if selected["stock_universe"] {
		for _, p := range s.providers {
			if universeProvider, ok := p.(provider.StockUniverseProvider); ok {
				// 全市场证券目录可能返回数千条记录，默认轻量探测不下载完整目录；明确记录为 skipped。
				configured["stock_universe"] = true
				jobs = append(jobs, providerProbeJob{
					provider:   universeProvider.Name(),
					capability: "stock_universe",
					run: func(context.Context) (model.QualityStatus, string, []string, error) {
						return model.QualityUnknown, "", []string{"full_market_universe_excluded_from_lightweight_probe"}, errors.New("probe skipped: full-market universe scan is intentionally excluded from lightweight diagnostics")
					},
				})
			}
		}
	}
	for _, capability := range requiredCapabilities {
		if configured[capability] {
			continue
		}
		jobs = append(jobs, providerProbeJob{provider: "system", capability: capability, run: func(context.Context) (model.QualityStatus, string, []string, error) {
			return model.QualityUnknown, "", nil, errors.New("capability has no registered provider")
		}})
	}
	run.Total = len(jobs)
	results := make([]model.ProviderProbeItem, len(jobs))
	dailySnapshots := make([]*provider.CrossProviderDailySnapshot, len(jobs))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Add(1)
		go func(index int, job providerProbeJob) {
			defer wg.Done()
			item := model.ProviderProbeItem{Provider: job.provider, Capability: job.capability, AdjustmentBasis: job.adjustmentBasis, Status: "failed", QualityStatus: model.QualityUnknown}
			elapsedStarted := time.Now()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				setProbeFailure(&item, ctx.Err())
				item.ElapsedMS = time.Since(elapsedStarted).Milliseconds()
				item.CheckedAt = s.nowUTC()
				results[index] = item
				return
			}
			// 等待并发槽位的时间不计入单项 Provider 超时，避免排队任务被误报为超时。
			probeCtx, cancel := context.WithTimeout(ctx, time.Duration(options.TimeoutSeconds)*time.Second)
			evidence := &providerProbeEvidence{}
			reporter := validation.NewReporter(validation.DefaultMaxIssues)
			probeCtx = context.WithValue(probeCtx, providerProbeEvidenceContextKey{}, evidence)
			probeCtx = validation.WithReporter(probeCtx, reporter)
			quality, version, reasons, err := job.run(probeCtx)
			evidence.validationReport = reporter.Snapshot()
			cancel()
			<-sem
			item.SampleSymbol = evidence.sampleSymbol
			item.SampleMarket = evidence.sampleMarket
			item.SampleDate = evidence.sampleDate
			item.RowsReturned = evidence.rowsReturned
			item.RowsValidated = evidence.rowsValidated
			item.CoverageTotal = evidence.coverageTotal
			item.CoveragePopulation = evidence.coveragePopulation
			item.CoverageSource = evidence.coverageSource
			item.CoverageReturned = evidence.coverageReturned
			item.CoverageValidated = evidence.coverageValidated
			item.CoverageMissing = evidence.coverageMissing
			item.CoverageExcluded = evidence.coverageExcluded
			item.CoverageRatio = evidence.coverageRatio
			item.CoverageDimensions = evidence.coverageDimensions
			item.ProviderTime = evidence.providerTime
			item.ProviderTimeType = evidence.providerTimeType
			item.FetchedAt = evidence.fetchedAt
			dailySnapshots[index] = evidence.dailySnapshot
			item.ElapsedMS = time.Since(elapsedStarted).Milliseconds()
			item.CheckedAt = s.nowUTC()
			item.SourceVersion = version
			item.QualityReasons = reasons
			item.ValidationTotalCount = evidence.validationReport.TotalCount
			item.ValidationErrorCount = evidence.validationReport.ErrorCount
			item.ValidationWarningCount = evidence.validationReport.WarningCount
			item.ValidationInfoCount = evidence.validationReport.InfoCount
			item.ValidationTruncated = evidence.validationReport.Truncated
			for _, issue := range evidence.validationReport.Issues {
				item.ValidationIssues = append(item.ValidationIssues, model.ProviderProbeFieldIssue{
					Stage: string(issue.Stage), Field: issue.Field, ProviderField: issue.ProviderField,
					Code: issue.Code, Expected: issue.Expected, ActualType: issue.ActualType,
					ActualPreview: issue.ActualPreview, Severity: string(issue.Severity), Message: issue.Message,
					RowIndex: issue.RowIndex, Symbol: issue.Symbol, TradeDate: issue.TradeDate, Count: issue.Count,
				})
			}
			if err != nil {
				setProbeFailure(&item, err)
				if item.ErrorCode == "provider_not_configured" {
					item.Status = "not_configured"
					item.ErrorStage = "configuration"
				} else if job.capability == "daily_bars" && isUnsupportedDailyBarAdjustmentError(err) {
					item.Status = "not_supported"
					item.ErrorCode = "daily_bar_adjustment_not_supported"
					item.ErrorStage = "configuration"
				} else if (selectedMarket == "BSE" || strings.HasSuffix(probeSymbol, ".BJ")) && isUnsupportedBeijingProbeError(err) {
					item.Status = "not_supported"
					item.ErrorCode = "market_not_supported"
					item.ErrorStage = "configuration"
				} else if strings.Contains(err.Error(), "probe skipped:") {
					item.Status = "skipped"
					item.ErrorCode = "probe_skipped_by_policy"
					item.ErrorStage = "configuration"
				} else if job.provider == "system" && strings.Contains(err.Error(), "no registered provider") {
					item.Status = "not_configured"
					item.ErrorCode = "provider_not_configured"
					item.ErrorStage = "configuration"
				}
			} else {
				item.QualityStatus = quality
				switch quality {
				case model.QualityValid:
					item.Status = "returned"
				case model.QualityUnknown:
					item.Status = "returned_unknown"
				default:
					item.Status = "returned_degraded"
				}
			}
			results[index] = item
		}(i, job)
	}
	wg.Wait()
	sort.Slice(results, func(i, j int) bool {
		if results[i].Provider != results[j].Provider {
			return results[i].Provider < results[j].Provider
		}
		if results[i].Capability != results[j].Capability {
			return results[i].Capability < results[j].Capability
		}
		return results[i].AdjustmentBasis < results[j].AdjustmentBasis
	})
	run.Items = results
	for _, item := range results {
		switch item.Status {
		case "returned":
			run.Returned++
		case "returned_degraded":
			run.Degraded++
		case "returned_unknown":
			run.Unknown++
		case "not_configured":
			run.NotConfigured++
		case "skipped":
			run.Skipped++
		case "not_supported":
			run.NotSupported++
		default:
			run.Failed++
		}
	}
	run.Status = "success"
	if run.Degraded > 0 || run.Unknown > 0 || run.NotConfigured > 0 || run.Skipped > 0 || run.NotSupported > 0 {
		run.Status = "degraded"
	}
	if run.Failed > 0 {
		run.Status = "failed"
	}
	if run.NotConfigured == run.Total && run.Total > 0 {
		run.Status = "not_configured"
	}
	run.FinishedAt = s.nowUTC()
	if len(jobs) == 0 {
		run.Status = "no_capabilities_configured"
	}
	run.CheckResults = buildProviderProbeCheckResults(run.Items, requestedChecks)
	if selectedChecks["freshness"] {
		s.applyFreshnessProbeResults(ctx, run)
	}
	if selectedChecks["cross_provider"] {
		if selected["daily_bars"] {
			run.CheckResults = append(run.CheckResults, buildCrossProviderProbeCheckResults(dailySnapshots, run.Items, run.FinishedAt)...)
		} else {
			run.CheckResults = append(run.CheckResults, model.ProviderProbeCheckResult{
				Check:        "cross_provider",
				Provider:     "system",
				Status:       "skipped",
				ErrorCode:    "daily_bars_capability_not_requested",
				ErrorMessage: "Cross-provider comparison requires daily_bars capability in the same probe run",
				CheckedAt:    run.FinishedAt,
			})
		}
	}
	if selectedChecks["storage"] {
		if s.store == nil {
			run.CheckResults = append(run.CheckResults, model.ProviderProbeCheckResult{
				Check: "storage", Provider: "system", Capability: "provider_probe_history",
				Status: "not_configured", ErrorCode: "storage_not_configured",
				ErrorMessage: "MariaDB provider-probe history storage is not enabled", CheckedAt: run.FinishedAt,
			})
		} else {
			// 将存储检查结果与探测报告一次性写入；避免先写入报告、再二次更新造成历史状态不一致。
			// passed 表示本次历史写入尝试已执行，最终是否成功由 SaveProviderProbeRun 的返回值确认。
			run.CheckResults = append(run.CheckResults, model.ProviderProbeCheckResult{
				Check: "storage", Provider: "system", Capability: "provider_probe_history",
				Status: "passed", CheckedAt: s.nowUTC(),
			})
		}
	}
	applyProviderProbeCheckStatus(run)
	if s.store != nil {
		run.Persisted = true
		if err := s.store.SaveProviderProbeRun(ctx, run); err != nil {
			run.Persisted = false
			if selectedChecks["storage"] {
				for i := len(run.CheckResults) - 1; i >= 0; i-- {
					result := &run.CheckResults[i]
					if result.Check != "storage" || result.Capability != "provider_probe_history" {
						continue
					}
					result.Status = "failed"
					result.ErrorCode = "storage_write_failed"
					result.ErrorMessage = sanitizeProbeError(err)
					result.CheckedAt = s.nowUTC()
					break
				}
			}
			run.Status = "failed"
			applyProviderProbeCheckStatus(run)
			return run, fmt.Errorf("%w: %w", ErrProviderProbePersistence, err)
		}
	}
	return run, nil
}

func (s *DataService) applyFreshnessProbeResults(ctx context.Context, run *model.ProviderProbeRun) {
	if s == nil || run == nil {
		return
	}
	itemStatuses := make(map[string]string, len(run.Items))
	for _, item := range run.Items {
		itemStatuses[item.Provider+"\x00"+item.Capability] = item.Status
	}
	returned := func(check model.ProviderProbeCheckResult) bool {
		status, exists := itemStatuses[check.Provider+"\x00"+check.Capability]
		if !exists || status == "" {
			// 允许旧版/独立检查结果继续执行 Freshness 评估。
			return true
		}
		switch status {
		case "returned", "returned_degraded", "returned_unknown":
			return true
		default:
			return false
		}
	}
	hasPolicy, needsQuote := false, false
	for _, result := range run.CheckResults {
		if result.Check != "freshness" || !returned(result) {
			continue
		}
		if _, ok := freshnessDomainForCapability(result.Capability); ok {
			hasPolicy = true
		}
		if result.Capability == "quote" {
			needsQuote = true
		}
	}
	if !hasPolicy {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	contextTimeout := time.Duration(run.TimeoutSeconds) * time.Second
	if contextTimeout <= 0 {
		contextTimeout = 12 * time.Second
	}
	contextCtx, cancel := context.WithTimeout(ctx, contextTimeout)
	defer cancel()
	now := run.FinishedAt
	market := freshness.Context{Now: now, SecurityTradingStatus: "normal"}
	session, err := s.MarketSession(contextCtx, now)
	if err == nil && session != nil && session.QualityStatus == model.QualityValid {
		market.CalendarKnown, market.IsTradingDay, market.MarketPhase = true, session.IsTradingDay, session.Phase
	}
	calendarKnown := market.CalendarKnown
	isTradingDay := market.IsTradingDay
	if needsQuote {
		symbol := "600519.SH"
		for _, item := range run.Items {
			if item.Capability == "quote" && item.SampleSymbol != "" {
				symbol = item.SampleSymbol
				break
			}
		}
		if len(run.RequestedSymbols) == 1 {
			symbol = run.RequestedSymbols[0]
		}
		status, statusErr := s.SecurityTradingStatus(contextCtx, symbol, now.In(marketLocation()).Format("2006-01-02"))
		if statusErr != nil || status == nil || status.QualityStatus != model.QualityValid || !status.TradingDayKnown {
			market.SecurityTradingStatus = "unknown"
		} else {
			switch status.SuspensionStatus {
			case model.SuspensionStatusSuspended:
				market.SecurityTradingStatus = "suspended"
			case model.SuspensionStatusIntraday:
				market.SecurityTradingStatus = "intraday_suspension"
			case model.SuspensionStatusNoEvent, model.SuspensionStatusResumed:
				market.SecurityTradingStatus = "normal"
			default:
				market.SecurityTradingStatus = "unknown"
			}
		}
	}
	for i := range run.CheckResults {
		check := &run.CheckResults[i]
		if check.Check != "freshness" || !returned(*check) {
			continue
		}
		domain, ok := freshnessDomainForCapability(check.Capability)
		if !ok {
			check.Status, check.ErrorCode = "skipped", "freshness_policy_not_configured"
			continue
		}
		policy, ok := freshness.PolicyForDomain(domain)
		if !ok {
			check.Status, check.ErrorCode = "skipped", "freshness_policy_not_configured"
			continue
		}
		evidence := freshness.Evidence{DataTime: check.ProviderTime, FetchedAt: check.FetchedAt, DataTimeType: check.ProviderTimeType}
		check.CalendarKnown = &calendarKnown
		check.IsTradingDay = &isTradingDay
		if check.Capability == "quote" {
			check.SecurityTradingStatus = market.SecurityTradingStatus
		}
		result := freshness.Evaluate(policy, evidence, market)
		check.FreshnessStatus, check.FreshnessReason, check.FreshnessDomain, check.MarketPhase = string(result.Status), result.Reason, result.Domain, result.MarketPhase
		maxAge := int64(result.MaxAge.Seconds())
		check.FreshnessMaxAgeSeconds = &maxAge
		if result.Status == freshness.StatusFresh || result.Status == freshness.StatusStale {
			age := int64(result.Age.Seconds())
			check.AgeSeconds = &age
		}
		switch result.Status {
		case freshness.StatusFresh:
			check.Status, check.ErrorCode, check.ErrorMessage = "passed", "", ""
		case freshness.StatusStale:
			check.Status, check.ErrorCode, check.ErrorMessage = "degraded", result.Reason, "Provider source data exceeds the configured freshness SLA"
		case freshness.StatusUnknown:
			check.Status, check.ErrorCode, check.ErrorMessage = "skipped", result.Reason, "Freshness cannot be determined from source-time or market-context evidence"
		case freshness.StatusNotApplicable:
			check.Status, check.ErrorCode, check.ErrorMessage = "skipped", result.Reason, "Freshness SLA is not applicable in the current market or security state"
		}
	}
}

func freshnessDomainForCapability(capability string) (string, bool) {
	switch capability {
	case "quote":
		return freshness.DomainQuote, true
	case "index_quotes":
		return freshness.DomainIndex, true
	case "market_breadth":
		return freshness.DomainMarketBreadth, true
	case "sector_rankings":
		return freshness.DomainSector, true
	case "market_capital_flow", "capital_flow":
		return freshness.DomainFundFlow, true
	default:
		return "", false
	}
}
func buildProviderProbeCheckResults(items []model.ProviderProbeItem, requestedChecks []string) []model.ProviderProbeCheckResult {
	results := make([]model.ProviderProbeCheckResult, 0, len(items)*len(requestedChecks))
	for _, item := range items {
		for _, check := range requestedChecks {
			if check == "storage" || check == "cross_provider" {
				continue
			}
			result := model.ProviderProbeCheckResult{
				Check: check, Provider: item.Provider, Capability: item.Capability,
				Status: "skipped", CheckedAt: item.CheckedAt, ProviderTime: item.ProviderTime,
				ProviderTimeType: item.ProviderTimeType, FetchedAt: item.FetchedAt,
			}
			switch check {
			case "connectivity":
				switch item.Status {
				case "returned", "returned_degraded", "returned_unknown":
					result.Status = "passed"
				case "not_configured":
					result.Status, result.ErrorCode = "not_configured", item.ErrorCode
				case "not_supported":
					result.Status, result.ErrorCode = "not_supported", item.ErrorCode
				case "skipped":
					result.Status, result.ErrorCode = "skipped", item.ErrorCode
				default:
					if item.ErrorStage == "contract" || item.ErrorCode == "contract_invalid" {
						result.Status = "passed"
					} else {
						result.Status, result.ErrorCode = "failed", item.ErrorCode
					}
				}
			case "contract":
				switch {
				case item.Status == "returned" || item.Status == "returned_degraded" || item.Status == "returned_unknown":
					result.Status = "passed"
				case item.Status == "failed" && (item.ErrorStage == "contract" || item.ErrorCode == "contract_invalid"):
					result.Status, result.ErrorCode = "failed", item.ErrorCode
				case item.Status == "not_configured":
					result.Status, result.ErrorCode = "not_configured", item.ErrorCode
				case item.Status == "not_supported":
					result.Status, result.ErrorCode = "not_supported", item.ErrorCode
				default:
					result.ErrorCode = "provider_response_unavailable"
				}
			case "quality":
				switch item.Status {
				case "returned":
					result.Status = "passed"
				case "returned_degraded":
					result.Status = "degraded"
				case "returned_unknown":
					result.Status, result.ErrorCode = "degraded", "quality_unknown"
				case "failed":
					if item.ErrorStage == "contract" || item.ErrorCode == "contract_invalid" {
						result.ErrorCode = "contract_failed_before_quality_check"
					} else {
						result.Status, result.ErrorCode = "failed", item.ErrorCode
					}
				case "not_configured":
					result.Status, result.ErrorCode = "not_configured", item.ErrorCode
				case "not_supported":
					result.Status, result.ErrorCode = "not_supported", item.ErrorCode
				default:
					result.ErrorCode = item.ErrorCode
				}
			case "freshness":
				if item.Status == "not_configured" || item.Status == "not_supported" || item.Status == "skipped" {
					result.Status, result.ErrorCode = item.Status, item.ErrorCode
					break
				}
				if item.Status == "failed" {
					result.Status, result.ErrorCode = "skipped", item.ErrorCode
					break
				}
				if item.ProviderTimeType == "trade_date" {
					result.Status, result.ErrorCode = "skipped", "daily_bar_freshness_not_applicable"
					break
				}
				if item.ProviderTime == nil || item.ProviderTime.IsZero() {
					result.ErrorCode = "provider_time_unavailable"
					break
				}
				age := int64(item.CheckedAt.Sub(*item.ProviderTime).Seconds())
				result.AgeSeconds = &age
				if age < 0 {
					result.Status, result.ErrorCode = "degraded", "provider_time_in_future"
				} else {
					// 没有按能力定义 freshness SLA 前，只报告时间证据，不宣称数据新鲜。
					result.ErrorCode = "freshness_sla_not_configured"
				}
			}
			// provider 侧的失败原因必须带到 check 结果里：只复制错误码会丢掉
			// "permission_required(40203)" 这类唯一能定位问题的信息，诊断页就只剩 provider_error。
			if result.ErrorCode != "" && result.ErrorMessage == "" {
				result.ErrorMessage = item.ErrorMessage
			}
			if result.Status == "skipped" && result.ErrorMessage == "" {
				result.ErrorMessage = providerProbeCheckMessage(result.ErrorCode)
			}
			results = append(results, result)
		}
	}
	return results
}

// applyProviderProbeCheckStatus 将检查维度的失败/不完整结果纳入批次总体状态。
// skipped、not_configured 和 not_supported 表示本次检查未形成完整通过证据，不能把批次标为 success。
func applyProviderProbeCheckStatus(run *model.ProviderProbeRun) {
	if run == nil {
		return
	}
	degraded := false
	for _, result := range run.CheckResults {
		switch result.Status {
		case "failed":
			run.Status = "failed"
			return
		case "degraded", "skipped", "not_configured", "not_supported":
			degraded = true
		}
	}
	if degraded && run.Status == "success" {
		run.Status = "degraded"
	}
}

func crossProviderProbeFailureCode(item model.ProviderProbeItem) string {
	switch item.ErrorStage {
	case "connect", "timeout", "http", "provider":
		return "provider_unavailable"
	case "rate_limit":
		return "provider_rate_limited"
	case "provider_auth", "provider_permission":
		return "provider_access_denied"
	case "contract":
		return "provider_contract_failed"
	default:
		return "provider_probe_failed"
	}
}

func firstCrossProviderAdjustmentMethod(snapshot *provider.CrossProviderDailySnapshot) string {
	if snapshot == nil || len(snapshot.Bars) == 0 {
		return ""
	}
	return snapshot.Bars[0].AdjustmentMethod
}

func firstCrossProviderAdjustmentRefDate(snapshot *provider.CrossProviderDailySnapshot) string {
	if snapshot == nil || len(snapshot.Bars) == 0 {
		return ""
	}
	return snapshot.Bars[0].AdjustmentRefDate
}

func buildCrossProviderProbeCheckResults(snapshots []*provider.CrossProviderDailySnapshot, items []model.ProviderProbeItem, checkedAt time.Time) []model.ProviderProbeCheckResult {
	results := make([]model.ProviderProbeCheckResult, 0)
	validSnapshots := make([]*provider.CrossProviderDailySnapshot, 0, len(snapshots))
	for _, snapshot := range snapshots {
		if snapshot != nil {
			validSnapshots = append(validSnapshots, snapshot)
		}
	}
	for leftIndex := 0; leftIndex < len(validSnapshots); leftIndex++ {
		for rightIndex := leftIndex + 1; rightIndex < len(validSnapshots); rightIndex++ {
			left, right := validSnapshots[leftIndex], validSnapshots[rightIndex]
			if left.Provider == right.Provider || left.Symbol != right.Symbol || left.AdjustmentBasis != right.AdjustmentBasis {
				continue
			}
			comparison := provider.CompareCrossProviderDailyBars(*left, *right)
			result := model.ProviderProbeCheckResult{
				Check:                  "cross_provider",
				Provider:               left.Provider + "+" + right.Provider,
				Capability:             "daily_bars",
				CheckedAt:              checkedAt,
				ComparedSymbol:         left.Symbol,
				LeftProvider:           left.Provider,
				RightProvider:          right.Provider,
				LeftSourceVersion:      left.SourceVersion,
				RightSourceVersion:     right.SourceVersion,
				AdjustmentBasis:        left.AdjustmentBasis,
				LeftAdjustmentMethod:   firstCrossProviderAdjustmentMethod(left),
				RightAdjustmentMethod:  firstCrossProviderAdjustmentMethod(right),
				LeftAdjustmentRefDate:  firstCrossProviderAdjustmentRefDate(left),
				RightAdjustmentRefDate: firstCrossProviderAdjustmentRefDate(right),
				LeftQualityStatus:      model.QualityStatus(left.QualityStatus),
				RightQualityStatus:     model.QualityStatus(right.QualityStatus),
				ComparedDates:          append([]string(nil), comparison.ComparedDates...),
				FieldCount:             len(comparison.Fields),
			}
			switch comparison.Status {
			case provider.CrossProviderDailyMatched:
				result.Status = "passed"
			case provider.CrossProviderDailyPartial:
				result.Status, result.ErrorCode = "degraded", "comparison_partial"
			case provider.CrossProviderDailyMismatch:
				result.Status, result.ErrorCode = "failed", "comparison_mismatch"
			default:
				result.Status, result.ErrorCode = "skipped", "comparison_not_comparable"
			}
			if comparison.Reason != "" {
				result.ErrorMessage = comparison.Reason
			}
			for _, field := range comparison.Fields {
				switch field.Status {
				case "matched":
					result.MatchedFieldCount++
				case "mismatch":
					result.MismatchCount++
				case "not_comparable":
					result.NotComparableCount++
				}
				fieldEvidence := model.ProviderProbeFieldComparison{
					Field: field.Field, Status: field.Status, Reason: field.Reason,
				}
				// 数值只对可比较字段输出；amount 缺失/单位未知时不能输出默认零值。
				if field.Status != "not_comparable" {
					left, right := field.Left, field.Right
					difference, tolerance := field.Difference, field.Tolerance
					fieldEvidence.Left = &left
					fieldEvidence.Right = &right
					fieldEvidence.Difference = &difference
					fieldEvidence.Tolerance = &tolerance
				}
				result.FieldComparisons = append(result.FieldComparisons, fieldEvidence)
			}
			results = append(results, result)
		}
	}
	// 成功快照两两比较之外，保留“另一侧 Provider 探测失败”的配对证据。
	// 单 Provider 检查仍是原始失败事实；这里将其关联到可用快照，避免跨源结果只剩系统级泛化 skipped。
	for _, item := range items {
		if item.Capability != "daily_bars" || item.Status != "failed" || item.Provider == "" || item.Provider == "system" {
			continue
		}
		for _, snapshot := range validSnapshots {
			if snapshot.Provider == item.Provider || item.SampleSymbol == "" || item.SampleSymbol != snapshot.Symbol || string(item.AdjustmentBasis) != snapshot.AdjustmentBasis {
				continue
			}
			message := "provider=" + item.Provider + " status=" + item.Status
			if item.ErrorCode != "" {
				message += " error_code=" + item.ErrorCode
			}
			if item.ErrorStage != "" {
				message += " error_stage=" + item.ErrorStage
			}
			if item.ErrorMessage != "" {
				message += " error=" + item.ErrorMessage
			}
			results = append(results, model.ProviderProbeCheckResult{
				Check: "cross_provider", Provider: snapshot.Provider + "+" + item.Provider,
				Capability: "daily_bars", Status: "failed", ErrorCode: crossProviderProbeFailureCode(item),
				ErrorMessage: message, CheckedAt: checkedAt,
				ComparedSymbol: snapshot.Symbol,
				LeftProvider:   snapshot.Provider, RightProvider: item.Provider,
				LeftSourceVersion: snapshot.SourceVersion, RightSourceVersion: item.SourceVersion,
				AdjustmentBasis:   snapshot.AdjustmentBasis,
				LeftQualityStatus: model.QualityStatus(snapshot.QualityStatus),
			})
		}
	}
	if len(results) == 0 {
		results = append(results, model.ProviderProbeCheckResult{
			Check:        "cross_provider",
			Provider:     "system",
			Capability:   "daily_bars",
			Status:       "skipped",
			ErrorCode:    "cross_provider_pair_unavailable",
			ErrorMessage: "No two distinct providers returned comparable daily-bar snapshots for the same symbol",
			CheckedAt:    checkedAt,
		})
	}
	return results
}

func providerProbeCheckMessage(code string) string {
	switch code {
	case "provider_response_unavailable":
		return "Provider response unavailable; contract check was not run"
	case "quality_unknown":
		return "Provider quality is unknown"
	case "provider_time_unavailable":
		return "Provider did not supply a source timestamp"
	case "daily_bar_freshness_not_applicable":
		return "Daily-bar freshness is represented by trade_date; a Provider publication timestamp is not required"
	case "freshness_sla_not_configured":
		return "Source timestamp is recorded, but no capability-specific freshness SLA is configured"
	case "provider_time_in_future":
		return "Provider timestamp is later than the local check time"
	case "contract_failed_before_quality_check":
		return "Quality check was not run because the response contract failed"
	default:
		return ""
	}
}

func isUnsupportedDailyBarAdjustmentError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "adjustment not supported") ||
		strings.Contains(message, "adjustment is not supported") ||
		strings.Contains(message, "unsupported adjustment") ||
		strings.Contains(message, "does not support adjustment") ||
		strings.Contains(message, "only supports unadjusted") ||
		strings.Contains(message, "only supports verified adjustment basis") ||
		(strings.Contains(message, "不支持") && strings.Contains(message, "复权"))
}

func isUnsupportedBeijingProbeError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "does not support beijing stock exchange") ||
		strings.Contains(message, "does not support exchange suffix \"bj\"") ||
		strings.Contains(message, "supports shanghai and shenzhen a-share symbols only") ||
		strings.Contains(message, "currently support shanghai/shenzhen only")
}

func isStockScopedProbeCapability(capability string) bool {
	switch capability {
	case "quote", "daily_bars", "stock_basic", "stock_search", "security_trading_status", "price_limit_event", "stock_boards", "announcements", "fundamentals", "valuations", "capital_flow", "chip_distribution":
		return true
	default:
		return false
	}
}

func probeSymbolMatchesBoard(symbol, market string) bool {
	if len(symbol) != 9 {
		return false
	}
	code, exchange := symbol[:6], symbol[7:]
	switch market {
	case "SH_MAIN":
		return exchange == "SH" && (strings.HasPrefix(code, "600") || strings.HasPrefix(code, "601") || strings.HasPrefix(code, "603") || strings.HasPrefix(code, "605"))
	case "SZ_MAIN":
		return exchange == "SZ" && (strings.HasPrefix(code, "000") || strings.HasPrefix(code, "001") || strings.HasPrefix(code, "002") || strings.HasPrefix(code, "003"))
	case "CHINEXT":
		return exchange == "SZ" && (strings.HasPrefix(code, "300") || strings.HasPrefix(code, "301"))
	case "STAR":
		return exchange == "SH" && (strings.HasPrefix(code, "688") || strings.HasPrefix(code, "689"))
	case "BSE":
		return exchange == "BJ"
	default:
		return false
	}
}

func isCoreProbeCapability(capability string) bool {
	for _, candidate := range model.ProviderProbeCoreCapabilities() {
		if candidate == capability {
			return true
		}
	}
	return false
}

func classifyProbeError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	status := probeHTTPStatus(err)
	switch {
	case status == 429:
		return "rate_limited"
	case status == 401:
		return "authentication_failed"
	case status == 403:
		return "permission_denied"
	case status >= 400:
		return "http_" + strconv.Itoa(status)
	}

	message := strings.ToLower(err.Error())
	if isProbeProviderNotConfiguredError(message) {
		return "provider_not_configured"
	}
	switch {
	case strings.Contains(message, "too many requests"), strings.Contains(message, "rate limit"):
		return "rate_limited"
	case strings.Contains(message, "unauthorized"), strings.Contains(message, "invalid token"):
		return "authentication_failed"
	case strings.Contains(message, "forbidden"), strings.Contains(message, "permission denied"):
		return "permission_denied"
	}
	if strings.Contains(message, "contract") || strings.Contains(message, "invalid") || strings.Contains(message, "missing") || strings.Contains(message, "unexpected") {
		return "contract_invalid"
	}
	if strings.Contains(message, "no such host") || strings.Contains(message, "dial tcp") ||
		strings.Contains(message, "connection refused") || strings.Contains(message, "connection reset") ||
		strings.Contains(message, "eof") || strings.Contains(message, "network is unreachable") {
		return "network_error"
	}
	return "provider_error"
}

// isProbeProviderNotConfiguredError 只识别明确的本地配置缺失，不把远端认证/权限拒绝降级为 skipped。
func isProbeProviderNotConfiguredError(message string) bool {
	message = strings.ToLower(strings.TrimSpace(message))
	return strings.Contains(message, "token is not configured") ||
		strings.Contains(message, "api key is not configured") ||
		strings.Contains(message, "http client is not configured") ||
		strings.Contains(message, "http client 未配置") ||
		(strings.Contains(message, "需要配置") && (strings.Contains(message, "api_key") || strings.Contains(message, "token")))
}

func probeHTTPStatus(err error) int {
	if err == nil {
		return 0
	}
	match := probeHTTPStatusPattern.FindStringSubmatch(err.Error())
	if len(match) != 2 {
		return 0
	}
	status, _ := strconv.Atoi(match[1])
	return status
}

func sanitizeProbeError(err error) string {
	if err == nil {
		return ""
	}
	message := probeURLQueryPattern.ReplaceAllString(err.Error(), `$1?[query redacted]`)
	message = probeSecretPattern.ReplaceAllString(message, `$1$2[redacted]`)
	message = strings.TrimSpace(message)
	if len(message) > 400 {
		message = message[:400] + "…"
	}
	return message
}

func probeErrorStage(code string) string {
	switch {
	case code == "timeout":
		return "timeout"
	case code == "cancelled":
		return "cancellation"
	case code == "rate_limited":
		return "rate_limit"
	case code == "authentication_failed":
		return "provider_auth"
	case code == "permission_denied":
		return "provider_permission"
	case code == "contract_invalid":
		return "contract"
	case code == "provider_not_configured":
		return "configuration"
	case code == "network_error":
		return "connect"
	case strings.HasPrefix(code, "http_"):
		return "http"
	default:
		return "provider"
	}
}

func setProbeFailure(item *model.ProviderProbeItem, err error) {
	if item == nil || err == nil {
		return
	}
	item.ErrorCode = classifyProbeError(err)
	item.ErrorStage = probeErrorStage(item.ErrorCode)
	item.ErrorMessage = sanitizeProbeError(err)
	item.HTTPStatus = probeHTTPStatus(err)
}

// ProviderProbeHistory returns persisted active-probe runs.
func (s *DataService) ProviderProbeHistory(ctx context.Context, limit int) (*model.ProviderProbeHistory, error) {
	if s.store == nil {
		return nil, errors.New("provider-probe history storage is not enabled")
	}
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 {
		return nil, errors.New("provider-probe history limit must be between 1 and 100")
	}
	items, err := s.store.ListProviderProbeRuns(ctx, limit)
	if err != nil {
		return nil, err
	}
	return &model.ProviderProbeHistory{Items: items, Total: len(items)}, nil
}

// buildProviderProbeJobs 只负责根据已归一化的请求构建 Provider 调用任务，不执行任务。
