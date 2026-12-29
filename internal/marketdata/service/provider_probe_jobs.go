package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

func (s *DataService) buildProviderProbeJobs(
	ctx context.Context,
	options ProviderProbeOptions,
	selected map[string]bool,
	probeSymbol string,
) []providerProbeJob {
	jobs := make([]providerProbeJob, 0)
	add := func(name, capability string, fn providerProbeFunc, adjustment ...model.AdjustmentBasis) {
		job := providerProbeJob{provider: name, capability: capability, run: fn}
		if len(adjustment) > 0 {
			job.adjustmentBasis = adjustment[0]
		}
		jobs = append(jobs, job)
	}

	loc := marketLocation()
	nowLocal := s.nowUTC().In(loc)
	probeDate := nowLocal.Format("2006-01-02")
	dailyBarEndDate := nowLocal.AddDate(0, 0, -1).Format("2006-01-02")
	calendarStart := nowLocal.AddDate(0, 0, -14).Format("2006-01-02")
	calendarEnd := nowLocal.AddDate(0, 0, 14).Format("2006-01-02")

	quoteSymbol := "600519.SH"
	barsSymbol := "600036.SH"
	searchSymbol := "600519"
	if len(options.Markets) > 0 || len(options.Symbols) > 0 {
		quoteSymbol = probeSymbol
		barsSymbol = probeSymbol
		searchSymbol = probeSymbol[:6]
	}
	for _, p := range s.quoteProviders {
		p := p
		add(p.Name(), "quote", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			q, err := p.FetchQuote(probeCtx, quoteSymbol)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if q == nil {
				return model.QualityUnknown, "", nil, errors.New("empty quote response")
			}
			recordProviderProbeEvidence(probeCtx, quoteSymbol, "", 1, 0, q.QuoteTime)
			recordProviderProbeTimeSemantics(probeCtx, q.QuoteTimeSemantics)
			recordProviderProbeFetchedAt(probeCtx, q.FetchedAt)
			if q.Symbol != quoteSymbol {
				report := validation.NewReport(validation.DefaultMaxIssues)
				report.Add(validation.FieldIssue{
					Stage: validation.StageValidate, Field: "symbol", ProviderField: "symbol",
					Code: "identity_mismatch", Expected: quoteSymbol, ActualType: "string",
					ActualPreview: q.Symbol, Severity: validation.SeverityError,
					Message: "quote symbol does not match requested security",
				})
				validation.AddContextReport(probeCtx, report)
				return model.QualityInvalid, q.SourceVersion, nil, fmt.Errorf("quote contract invalid: symbol mismatch, got %q, want %q", q.Symbol, quoteSymbol)
			}
			if q.Source == "" {
				report := validation.NewReport(validation.DefaultMaxIssues)
				report.Add(validation.FieldIssue{
					Stage: validation.StageValidate, Field: "source", ProviderField: "source",
					Code: "required", Expected: "non-empty provider identifier",
					ActualType: "string", Severity: validation.SeverityError,
					Message: "quote source is missing",
				})
				validation.AddContextReport(probeCtx, report)
				return model.QualityInvalid, q.SourceVersion, nil, errors.New("quote source missing")
			}
			reporter := validation.ReporterFromContext(probeCtx)
			if reporter == nil || !reporter.Snapshot().HasStage(validation.StageValidate) {
				report, validationErr := normalize.ValidateQuoteWithReport(q)
				validation.AddContextReport(probeCtx, report)
				if validationErr != nil {
					return model.QualityInvalid, q.SourceVersion, nil, validationErr
				}
			}
			if reporter != nil && reporter.Snapshot().HasErrors() {
				return model.QualityInvalid, q.SourceVersion, nil, errors.New("quote adapter reported field validation errors")
			}
			if q.SourceVersion == "" {
				return model.QualityInvalid, "", nil, errors.New("quote source version missing")
			}
			recordProviderProbeEvidence(probeCtx, quoteSymbol, "", 1, 1, q.QuoteTime)
			recordProviderProbeTimeSemantics(probeCtx, q.QuoteTimeSemantics)
			return q.QualityStatus, q.SourceVersion, append([]string(nil), q.QualityReasons...), nil
		})
	}
	for _, p := range s.barProviders {
		p := p
		for _, adjustment := range options.DailyBarAdjustments {
			adjustment := adjustment
			add(p.Name(), "daily_bars", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
				dailyBarLimit := 5
				if options.DailyBarStartDate != "" {
					dailyBarLimit = 2000
				}
				// 默认探测只纳入上一个完整自然日及之前的数据，避免 Provider 返回盘中日 K。
				requestStartDate := options.DailyBarStartDate
				requestEndDate := options.DailyBarEndDate
				if requestEndDate == "" {
					requestEndDate = dailyBarEndDate
				}
				// 请求前先记录目标证券，保证 Provider 在网络/登录阶段失败时仍能形成准确的失败侧配对。
				recordProviderProbeEvidence(probeCtx, barsSymbol, "", 0, 0, nil)
				bars, err := p.FetchDailyBars(probeCtx, barsSymbol, requestStartDate, requestEndDate, dailyBarLimit, adjustment)
				if err != nil {
					return model.QualityUnknown, "", nil, err
				}
				var validated []model.DailyBar
				var warnings []string
				// 仅当 Adapter 已上报 Validate 阶段结果时复用该报告；Parse-only 报告不能跳过公共字段校验。
				reporter := validation.ReporterFromContext(probeCtx)
				if reporter != nil && reporter.Snapshot().HasStage(validation.StageValidate) {
					validated, warnings = normalize.ValidateAndSortBars(barsSymbol, bars, requestStartDate, requestEndDate, dailyBarLimit)
				} else {
					var report validation.Report
					validated, warnings, report = normalize.ValidateAndSortBarsWithReport(barsSymbol, bars, requestStartDate, requestEndDate, dailyBarLimit)
					validation.AddContextReport(probeCtx, report)
				}
				// RowsValidated 表示通过字段校验、去重和日期范围过滤的全部行，不扣除展示 limit。
				allValidated, _ := normalize.ValidateAndSortBars(barsSymbol, bars, requestStartDate, requestEndDate, 0)
				if reporter != nil && reporter.Snapshot().HasStage(validation.StageValidate) {
					truncatedCount := len(allValidated) - len(validated)
					if truncatedCount > 0 {
						report := validation.NewReport(validation.DefaultMaxIssues)
						report.Add(validation.FieldIssue{
							Stage: validation.StageNormalize, Field: "rows", Code: "bars_truncated_to_limit",
							Expected: "all valid rows within requested limit", Severity: validation.SeverityInfo,
							Message: "valid daily bars were truncated to the requested limit", Count: truncatedCount,
						})
						validation.AddContextReport(probeCtx, report)
					}
				}
				latestDate := ""
				if len(validated) > 0 {
					latestDate = validated[len(validated)-1].TradeDate
				}
				// 普通日线以 trade_date 作为业务日期；Provider 探测只记录最新交易日，不要求发布时间。
				recordProviderProbeEvidence(probeCtx, barsSymbol, latestDate, len(bars), len(allValidated), nil)
				recordProviderProbeTimeSemantics(probeCtx, "trade_date")
				if len(validated) == 0 {
					if len(bars) > 0 {
						return model.QualityInvalid, "", warnings, errors.New("daily-bars probe returned rows but none passed validation")
					}
					contextStartDate, contextEndDate := requestStartDate, requestEndDate
					if contextStartDate == "" {
						contextStartDate = calendarStart
					}
					contextResult := s.assessDailyBarTradingContext(probeCtx, barsSymbol, validated, contextStartDate, contextEndDate)
					reasons := []string{"daily_bar_empty_response"}
					for _, reason := range contextResult.Reasons {
						reasons = appendReason(reasons, reason)
					}
					if contextResult.QualityStatus == model.QualityValid {
						reasons = appendReason(reasons, "daily_bar_empty_response_explained_by_security_context")
					}
					return model.QualityUnknown, "", reasons, nil
				}
				quality := model.QualityValid
				version := ""
				reasons := make([]string, 0, len(warnings))
				for _, warning := range warnings {
					if warning != "bars_truncated_to_limit" {
						reasons = appendReason(reasons, warning)
					}
				}
				for _, bar := range allValidated {
					if version == "" {
						version = bar.SourceVersion
					}
					if bar.QualityStatus != model.QualityValid {
						quality = model.QualityDegraded
					}
					for _, reason := range bar.QualityReasons {
						reasons = appendReason(reasons, reason)
					}
				}
				if normalize.HasQualityDegradingBarWarnings(warnings) {
					quality = model.QualityDegraded
				}
				if len(validated) > 0 {
					contextStartDate, contextEndDate := requestStartDate, requestEndDate
					if contextStartDate == "" {
						contextStartDate = validated[0].TradeDate
					}
					contextResult := s.assessDailyBarTradingContext(probeCtx, barsSymbol, validated, contextStartDate, contextEndDate)
					if contextResult.QualityStatus != model.QualityValid {
						quality = model.QualityDegraded
					}
					for _, reason := range contextResult.Reasons {
						reasons = appendReason(reasons, reason)
					}
				}
				if version == "" {
					return model.QualityInvalid, "", reasons, errors.New("daily-bars source version missing")
				}
				snapshotBars := make([]provider.CrossProviderDailyBar, 0, len(validated))
				for _, bar := range validated {
					if bar.Volume == nil {
						snapshotBars = nil
						break
					}
					snapshotBars = append(snapshotBars, provider.CrossProviderDailyBar{
						TradeDate: bar.TradeDate, Open: bar.Open, High: bar.High, Low: bar.Low, Close: bar.Close,
						Volume: *bar.Volume, VolumeUnit: bar.VolumeUnit, VolumeGranularity: provider.CrossProviderVolumeGranularity(bar.RawVolumeUnit), Amount: bar.Amount, AmountUnit: bar.AmountUnit, AmountErrorBound: provider.CrossProviderAmountErrorBound(bar.Source, bar.RawAmountUnit, bar.RawAmountField, bar.RawAmount),
						AdjustmentMethod: bar.AdjustmentMethod, AdjustmentRefDate: bar.AdjustmentRefDate,
					})
				}
				if len(snapshotBars) == len(validated) {
					recordProviderProbeDailySnapshot(probeCtx, &provider.CrossProviderDailySnapshot{
						Provider: p.Name(), SourceVersion: version, Symbol: barsSymbol,
						AdjustmentBasis: string(adjustment), QualityStatus: string(quality), Bars: snapshotBars,
					})
				}
				return quality, version, reasons, nil
			}, adjustment)
		}
	}
	for _, p := range s.stockBasicProviders {
		p := p
		add(p.Name(), "stock_basic", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			item, err := p.FetchStockBasic(probeCtx, barsSymbol)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateStockBasic(barsSymbol, item); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			return item.QualityStatus, item.SourceVersion, append([]string(nil), item.QualityReasons...), nil
		})
	}
	for _, p := range s.stockSearchProviders {
		p := p
		add(p.Name(), "stock_search", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			snapshot, err := p.SearchStocks(probeCtx, searchSymbol, 1)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateStockSearchSnapshot(searchSymbol, 1, snapshot); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			return snapshot.QualityStatus, snapshot.SourceVersion, append([]string(nil), snapshot.QualityReasons...), nil
		})
	}
	for _, p := range s.indexQuoteProviders {
		p := p
		add(p.Name(), "index_quotes", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			snapshot, err := p.FetchIndexQuotes(probeCtx)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateIndexQuoteSnapshot(snapshot); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			if snapshot != nil {
				symbol := ""
				if len(snapshot.Items) > 0 {
					symbol = snapshot.Items[0].Symbol
				}
				var sourceTime *time.Time
				semantics := ""
				if len(snapshot.Items) > 0 {
					sourceTime = snapshot.Items[0].QuoteTime
					semantics = snapshot.Items[0].QuoteTimeSemantics
				}
				recordProviderProbeEvidence(probeCtx, symbol, "", len(snapshot.Items), len(snapshot.Items), sourceTime)
				recordProviderProbeTimeSemantics(probeCtx, semantics)
				recordProviderProbeFetchedAt(probeCtx, snapshot.FetchedAt)
			}
			return snapshot.QualityStatus, snapshot.SourceVersion, append([]string(nil), snapshot.QualityReasons...), nil
		})
	}
	for _, p := range s.marketBreadthProviders {
		p := p
		add(p.Name(), "market_breadth", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			snapshot, err := p.FetchMarketBreadth(probeCtx)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateMarketBreadthProbeSnapshot(snapshot); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			if snapshot != nil {
				missing := snapshot.TotalSecurities - snapshot.CoveredSecurities
				excluded := snapshot.UnclassifiedCount
				validated := snapshot.CoveredSecurities - excluded
				recordProviderProbeEvidence(probeCtx, "", snapshot.ProviderReportDate, snapshot.CoveredSecurities, validated, snapshot.OldestQuoteTime)
				recordProviderProbeTimeSemantics(probeCtx, "oldest_component_quote_time")
				recordProviderProbeFetchedAt(probeCtx, snapshot.FetchedAt)
				recordProviderProbeCoverageCounts(probeCtx, snapshot.TotalSecurities, snapshot.CoveredSecurities, validated, missing, excluded, "provider_universe", "market_breadth.total_securities")
				recordProviderProbeCoverageDimensions(probeCtx, buildMarketBreadthCoverageDimensions(snapshot))
			}
			return snapshot.QualityStatus, snapshot.SourceVersion, append([]string(nil), snapshot.QualityReasons...), nil
		})
	}
	for _, p := range s.sectorRankingProviders {
		p := p
		add(p.Name(), "sector_rankings", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			snapshot, err := p.FetchSectorRankings(probeCtx, "industry", 5)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateSectorRankingSnapshot("industry", 5, snapshot); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			if snapshot != nil {
				recordProviderProbeEvidence(probeCtx, "", snapshot.ProviderReportDate, len(snapshot.Items), len(snapshot.Items), nil)
				recordProviderProbeFetchedAt(probeCtx, snapshot.FetchedAt)
			}
			return snapshot.QualityStatus, snapshot.SourceVersion, append([]string(nil), snapshot.QualityReasons...), nil
		})
	}
	for _, p := range s.marketCapitalFlowProviders {
		p := p
		add(p.Name(), "market_capital_flow", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			loc := marketLocation()
			end := s.nowUTC().In(loc)
			start := end.AddDate(0, 0, -14)
			snapshot, err := p.FetchMarketCapitalFlow(probeCtx, start.Format("2006-01-02"), end.Format("2006-01-02"))
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateMarketCapitalFlowSnapshotAt(start.Format("2006-01-02"), end.Format("2006-01-02"), snapshot, s.nowUTC()); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			if snapshot != nil {
				recordProviderProbeFetchedAt(probeCtx, snapshot.FetchedAt)
			}
			return snapshot.QualityStatus, snapshot.SourceVersion, []string{"market_capital_flow_history_probe"}, nil
		})
	}

	// 以下检查覆盖非行情类的重要业务能力。探测只校验返回契约，不把空数据自动视为成功。
	for _, p := range s.indexCatalogProviders {
		p := p
		add(p.Name(), "index_catalog", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchIndexCatalog(probeCtx, "industry")
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if v == nil || v.Tag != "industry" || v.Source == "" || v.FetchedAt.IsZero() {
				return model.QualityInvalid, "", nil, errors.New("index-catalog response missing requested tag/source/fetched_at")
			}
			if v.Total < len(v.Items) || v.ProviderReturned < len(v.Items) {
				return model.QualityInvalid, v.SourceVersion, nil, errors.New("index-catalog response has inconsistent counts")
			}
			sample := ""
			if len(v.Items) > 0 {
				sample = v.Items[0].Symbol
			}
			recordProviderProbeEvidence(probeCtx, sample, "", len(v.Items), len(v.Items), v.ProviderTime)
			seen := make(map[string]bool, len(v.Items))
			for _, item := range v.Items {
				if item.Symbol == "" || item.Name == "" || seen[item.Symbol] {
					return model.QualityInvalid, v.SourceVersion, nil, errors.New("index-catalog row has missing or duplicate identity")
				}
				seen[item.Symbol] = true
			}
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.securityTradingStatusProviders {
		p := p
		add(p.Name(), "security_trading_status", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchSecurityTradingStatus(probeCtx, barsSymbol, probeDate)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if v == nil || v.Symbol != barsSymbol || v.TradeDate != probeDate || v.Source == "" || v.FetchedAt.IsZero() {
				return model.QualityInvalid, "", nil, errors.New("security-trading-status response missing requested symbol/date/source/fetched_at")
			}
			if !v.TradingDayKnown || !v.ListingStatusKnown || v.SuspensionStatus == model.SuspensionStatusUnknown || v.RiskWarningStatus == model.RiskWarningUnknown || v.DelistingStatus == model.DelistingStatusUnknown {
				return model.QualityDegraded, v.SourceVersion, appendReason(v.QualityReasons, "security_status_contains_unknown_fields"), nil
			}
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.priceLimitEventProviders {
		p := p
		add(p.Name(), "price_limit_event", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchPriceLimitEventEvidence(probeCtx, barsSymbol, probeDate)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if v == nil || v.Symbol != barsSymbol || v.Source == "" || v.SourceVersion == "" || v.ObservedAt.IsZero() {
				return model.QualityInvalid, "", nil, errors.New("price-limit-event evidence missing symbol/source/version/observed_at")
			}
			if !v.CoverageConfirmed || v.Status == model.PriceLimitExceptionUnknown {
				return model.QualityDegraded, v.SourceVersion, appendReason(v.QualityReasons, "special_event_absence_not_confirmed"), nil
			}
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.stockBoardsProviders {
		p := p
		add(p.Name(), "stock_boards", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchStockBoards(probeCtx, barsSymbol)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if v == nil || v.Symbol != barsSymbol || v.Source == "" || v.FetchedAt.IsZero() {
				return model.QualityInvalid, "", nil, errors.New("stock-boards response missing symbol/source/fetched_at or has wrong symbol")
			}
			if v.Total < 0 || v.ProviderReturned < len(v.Items) || (v.HasData && len(v.Items) == 0) {
				return model.QualityInvalid, v.SourceVersion, nil, errors.New("stock-boards response has inconsistent counts")
			}
			for _, item := range v.Items {
				if strings.TrimSpace(item.Code) == "" || strings.TrimSpace(item.Name) == "" || item.Source != v.Source {
					return model.QualityInvalid, v.SourceVersion, nil, errors.New("stock-boards row missing identity or source")
				}
			}
			recordProviderProbeEvidence(probeCtx, barsSymbol, probeDate, len(v.Items), len(v.Items), nil)
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.limitPoolProviders {
		p := p
		add(p.Name(), "limit_pool", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchLimitPool(probeCtx, "up", probeDate, 20)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if v == nil || v.TradeDate != probeDate || v.Source == "" || v.FetchedAt.IsZero() {
				return model.QualityInvalid, "", nil, errors.New("limit-pool response missing requested trade date/source/fetched_at")
			}
			if v.Total < 0 || v.ProviderReturned < len(v.Items) || (v.HasData && len(v.Items) == 0) {
				return model.QualityInvalid, v.SourceVersion, nil, errors.New("limit-pool response has inconsistent counts")
			}
			for _, item := range v.Items {
				if item.Symbol == "" || item.Code == "" || item.Name == "" {
					return model.QualityInvalid, v.SourceVersion, nil, errors.New("limit-pool row missing security identity")
				}
			}
			sample := ""
			if len(v.Items) > 0 {
				sample = v.Items[0].Symbol
			}
			recordProviderProbeEvidence(probeCtx, sample, v.TradeDate, len(v.Items), len(v.Items), nil)
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.dragonTigerProviders {
		p := p
		add(p.Name(), "dragon_tiger", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchDragonTiger(probeCtx, probeDate, 1, 20)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if v == nil || v.TradeDate != probeDate || v.Source == "" || v.FetchedAt.IsZero() {
				return model.QualityInvalid, "", nil, errors.New("dragon-tiger response missing requested trade date/source/fetched_at")
			}
			if v.Total < 0 || v.Returned != len(v.Items) || v.SourceReturned < v.Returned {
				return model.QualityInvalid, v.SourceVersion, nil, errors.New("dragon-tiger response has inconsistent pagination counts")
			}
			for _, item := range v.Items {
				if item.Symbol == "" || item.Code == "" || item.TradeDate != probeDate {
					return model.QualityInvalid, v.SourceVersion, nil, errors.New("dragon-tiger row has invalid security identity or trade date")
				}
			}
			sample := ""
			if len(v.Items) > 0 {
				sample = v.Items[0].Symbol
			}
			recordProviderProbeEvidence(probeCtx, sample, v.TradeDate, len(v.Items), len(v.Items), nil)
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.announcementProviders {
		p := p
		add(p.Name(), "announcements", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchStockAnnouncements(probeCtx, barsSymbol, calendarStart, probeDate, 1, 20)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateStockAnnouncementSnapshot(barsSymbol, calendarStart, probeDate, 1, 20, v); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			recordProviderProbeEvidence(probeCtx, barsSymbol, probeDate, len(v.Items), len(v.Items), nil)
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.tradingCalendarProviders {
		p := p
		add(p.Name(), "trading_calendar", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchTradingCalendar(probeCtx, calendarStart, calendarEnd)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateTradingCalendarSnapshot(v, calendarStart, calendarEnd); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			sampleDate := calendarEnd
			if len(v.Items) > 0 && v.Items[0].Date != "" {
				sampleDate = v.Items[0].Date
			}
			recordProviderProbeEvidence(probeCtx, "", sampleDate, len(v.Items), len(v.Items), nil)
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.fundamentalsProviders {
		p := p
		add(p.Name(), "fundamentals", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			fundamentalProbeYear, fundamentalProbeQuarter := fundamentalsProbePeriod(nowLocal)
			v, err := p.FetchFundamentals(probeCtx, barsSymbol, fundamentalProbeYear, fundamentalProbeQuarter)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			sourceVersion := ""
			if v != nil {
				sourceVersion = v.SourceVersion
			}
			if err := validateFundamentalsProbeSnapshot(
				probeCtx, barsSymbol, fundamentalProbeYear, fundamentalProbeQuarter, v, s.nowUTC(),
			); err != nil {
				return model.QualityInvalid, sourceVersion, nil, err
			}
			recordProviderProbeEvidence(probeCtx, barsSymbol, "", len(v.Sections), len(v.Sections), nil)
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.valuationProviders {
		p := p
		add(p.Name(), "valuations", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchValuations(probeCtx, []string{barsSymbol})
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			report := validation.ValidateValuationSnapshotAt(v, []string{barsSymbol}, s.nowUTC())
			validation.AddContextReport(probeCtx, report)
			sourceVersion := ""
			if v != nil {
				sourceVersion = v.SourceVersion
			}
			if report.HasErrors() {
				return model.QualityInvalid, sourceVersion, nil, errors.New("valuation field validation failed")
			}
			if err := validateValuationSnapshot([]string{barsSymbol}, v); err != nil {
				return model.QualityInvalid, sourceVersion, nil, err
			}
			recordProviderProbeEvidence(probeCtx, barsSymbol, v.ProviderReportDate, len(v.Items), len(v.Items), v.ProviderTimestamp)
			return v.QualityStatus, sourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	for _, p := range s.hotRankingProviders {
		p := p
		add(p.Name(), "hot_ranking", func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchHotStocks(probeCtx, "popular", 20)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if err := validateHotRankingSnapshot("popular", v); err != nil {
				return model.QualityInvalid, "", nil, err
			}
			sample := ""
			if len(v.Items) > 0 {
				sample = v.Items[0].Symbol
			}
			recordProviderProbeEvidence(probeCtx, sample, "", len(v.Items), len(v.Items), v.ProviderTime)
			return v.QualityStatus, v.SourceVersion, append([]string(nil), v.QualityReasons...), nil
		})
	}
	probeCapitalFlow := func(p provider.CapitalFlowProvider) providerProbeFunc {
		return func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchCapitalFlow(probeCtx, barsSymbol)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if v == nil {
				return model.QualityInvalid, "", nil, errors.New("capital-flow response is empty")
			}
			candidate := *v
			symbol, symbolErr := normalize.NormalizeSymbol(candidate.Symbol)
			if symbolErr != nil || symbol != barsSymbol {
				return model.QualityInvalid, candidate.SourceVersion, nil, errors.New("capital-flow response symbol does not match the requested security")
			}
			candidate.Symbol = barsSymbol
			if candidate.Source != "" && candidate.Source != p.Name() {
				return model.QualityInvalid, candidate.SourceVersion, nil, errors.New("capital-flow response source does not match the configured provider")
			}
			if candidate.Source == "" {
				candidate.Source = p.Name()
				candidate.QualityStatus = model.QualityDegraded
				candidate.QualityReasons = appendReason(candidate.QualityReasons, "provider_source_missing_assumed_from_provider_name")
			}
			if candidate.QualityStatus == "" {
				candidate.QualityStatus = model.QualityDegraded
				candidate.QualityReasons = appendReason(candidate.QualityReasons, "provider_quality_status_missing")
			}
			// 与正式请求保持相同语义：FetchedAt 记录服务收到回包的时刻。
			candidate.FetchedAt = s.nowUTC()
			if err := validateCapitalFlowSnapshotAt(barsSymbol, &candidate, s.nowUTC()); err != nil {
				return model.QualityInvalid, candidate.SourceVersion, nil, err
			}
			recordProviderProbeEvidence(probeCtx, barsSymbol, candidate.ProviderDate, candidate.Observations, candidate.Observations, nil)
			return candidate.QualityStatus, candidate.SourceVersion, append([]string(nil), candidate.QualityReasons...), nil
		}
	}
	probeChipDistribution := func(p provider.ChipDistributionProvider) providerProbeFunc {
		return func(probeCtx context.Context) (model.QualityStatus, string, []string, error) {
			v, err := p.FetchChipDistribution(probeCtx, barsSymbol)
			if err != nil {
				return model.QualityUnknown, "", nil, err
			}
			if v == nil {
				return model.QualityInvalid, "", nil, errors.New("chip-distribution response is empty")
			}
			candidate := *v
			symbol, symbolErr := normalize.NormalizeSymbol(candidate.Symbol)
			if symbolErr != nil || symbol != barsSymbol {
				return model.QualityInvalid, candidate.SourceVersion, nil, errors.New("chip-distribution response symbol does not match the requested security")
			}
			candidate.Symbol = barsSymbol
			if candidate.Source != "" && candidate.Source != p.Name() {
				return model.QualityInvalid, candidate.SourceVersion, nil, errors.New("chip-distribution response source does not match the configured provider")
			}
			if candidate.Source == "" {
				candidate.Source = p.Name()
				candidate.QualityStatus = model.QualityDegraded
				candidate.QualityReasons = appendReason(candidate.QualityReasons, "provider_source_missing_assumed_from_provider_name")
			}
			if candidate.QualityStatus == "" {
				candidate.QualityStatus = model.QualityDegraded
				candidate.QualityReasons = appendReason(candidate.QualityReasons, "provider_quality_status_missing")
			}
			candidate.FetchedAt = s.nowUTC()
			if err := validateChipDistributionSnapshotAt(barsSymbol, &candidate, s.nowUTC()); err != nil {
				return model.QualityInvalid, candidate.SourceVersion, nil, err
			}
			tradeDate := candidate.ProviderDate
			if tradeDate == "" {
				tradeDate = candidate.Date
			}
			recordProviderProbeEvidence(probeCtx, barsSymbol, tradeDate, 1, 1, nil)
			return candidate.QualityStatus, candidate.SourceVersion, append([]string(nil), candidate.QualityReasons...), nil
		}
	}
	for _, p := range s.CapitalFlowProviders() {
		add(p.Name(), "capital_flow", probeCapitalFlow(p))
	}
	for _, p := range s.ChipDistributionProviders() {
		add(p.Name(), "chip_distribution", probeChipDistribution(p))
	}
	return jobs
}
