package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/model"
)

type optionalProviderProbeResult struct {
	Provider    string         `json:"provider"`
	Capability  string         `json:"capability"`
	Status      string         `json:"status"`
	ElapsedMS   int64          `json:"elapsed_ms"`
	Rows        int            `json:"rows,omitempty"`
	Quality     string         `json:"quality,omitempty"`
	QualityNote []string       `json:"quality_notes,omitempty"`
	Details     map[string]any `json:"details,omitempty"`
	Error       string         `json:"error,omitempty"`
}

func optionalProbeDateRange(now time.Time) (string, string) {
	end := now.Format("2006-01-02")
	start := now.AddDate(0, 0, -30).Format("2006-01-02")
	return start, end
}

func logOptionalProviderProbe(t *testing.T, results []optionalProviderProbeResult, failures []string) {
	t.Helper()
	encoded, _ := json.Marshal(results)
	t.Logf("LIVE_OPTIONAL_PROVIDER_RESULT %s", encoded)
	if len(failures) > 0 {
		t.Fatalf("optional provider live acceptance failed: %v", failures)
	}
}

func isTusharePermissionRequired(err error) bool {
	return isTusharePermissionError(err)
}

func isTushareStatementCategory(category string) bool {
	switch category {
	case "income_statement", "balance_sheet", "cash_flow_statement":
		return true
	default:
		return false
	}
}

func TestIsTusharePermissionRequired(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "permission code", err: errors.New("Tushare daily 错误 code=40203: 接口权限不足"), want: true},
		{name: "permission message", err: errors.New("当前账号无接口访问权限"), want: true},
		{name: "invalid token", err: errors.New("Tushare token invalid"), want: false},
		{name: "network error", err: errors.New("connection timeout"), want: false},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			if got := isTusharePermissionRequired(item.err); got != item.want {
				t.Fatalf("isTusharePermissionRequired()=%v want %v", got, item.want)
			}
		})
	}
}

// 最小权限探测通过提交标记 [include_tushare] [tushare_daily_only] 显式触发。
type hithinkLiveStatementGolden struct {
	category    string
	sourceField string
	unit        string
	value       float64
}

func hithinkLiveAnnualStatementEvidence(snapshot *model.FundamentalsSnapshot) ([]map[string]any, bool) {
	// 固定样本取自贵州茅台 2025 年年度报告（2026-04-17）合并报表。
	expected := []hithinkLiveStatementGolden{
		{category: "income_statement", sourceField: "operating_income", unit: "CNY", value: 168838102514.79},
		{category: "income_statement", sourceField: "net_profit", unit: "CNY", value: 85310324833.67},
		{category: "income_statement", sourceField: "basic_eps", unit: "CNY/share", value: 65.66},
		{category: "balance_sheet", sourceField: "assets_total", unit: "CNY", value: 303834844021.44},
		{category: "balance_sheet", sourceField: "total_debt", unit: "CNY", value: 49875590112.37},
		{category: "cash_flow_statement", sourceField: "act_cash_flow_net", unit: "CNY", value: 61522204989.35},
		{category: "cash_flow_statement", sourceField: "invest_cash_flow_net", unit: "CNY", value: -31641898948.89},
		{category: "cash_flow_statement", sourceField: "financing_cash_flow_net", unit: "CNY", value: -73427081208.87},
	}
	evidence := make([]map[string]any, 0, len(expected))
	mismatch := false
	for _, want := range expected {
		metric, ok := hithinkLiveFindStatementMetric(snapshot, want.category, want.sourceField)
		matched := false
		var observed any
		var observedUnit string
		if ok {
			observed = metric.Value
			observedUnit = metric.Unit
			delta := metric.Value - want.value
			if delta < 0 {
				delta = -delta
			}
			matched = metric.Unit == want.unit && delta <= 0.01
		}
		if !matched {
			mismatch = true
		}
		evidence = append(evidence, map[string]any{
			"category": want.category, "source_field": want.sourceField,
			"expected_value": want.value, "expected_unit": want.unit,
			"observed_value": observed, "observed_unit": observedUnit,
			"status": map[bool]string{true: "matched", false: "mismatch"}[matched],
		})
	}
	return evidence, mismatch
}

func hithinkLiveFindStatementMetric(snapshot *model.FundamentalsSnapshot, category, sourceField string) (model.FundamentalMetric, bool) {
	if snapshot == nil {
		return model.FundamentalMetric{}, false
	}
	for _, section := range snapshot.Sections {
		if section.Category != category {
			continue
		}
		for _, metric := range section.Metrics {
			if metric.SourceField == sourceField {
				return metric, true
			}
		}
	}
	return model.FundamentalMetric{}, false
}

func TestLiveTushareCapabilities(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_TUSHARE_TESTS") != "1" {
		t.Skip("set MARKET_DATA_LIVE_TUSHARE_TESTS=1 to call Tushare Pro endpoints")
	}
	token := os.Getenv("MARKET_DATA_TUSHARE_TOKEN")
	if token == "" {
		token = os.Getenv("TUSHARE_TOKEN")
	}
	if token == "" {
		t.Skip("Tushare live probe skipped: MARKET_DATA_TUSHARE_TOKEN or TUSHARE_TOKEN is not configured")
	}

	endpoint := os.Getenv("MARKET_DATA_TUSHARE_API_URL")
	if endpoint == "" {
		endpoint = os.Getenv("TUSHARE_HTTP_URL")
	}
	client := NewTushareConfigured(25*time.Second, endpoint, token)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	now := time.Now().In(time.FixedZone("CST", 8*60*60))
	startDate, endDate := optionalProbeDateRange(now)
	const symbol = "600519.SH"
	results := make([]optionalProviderProbeResult, 0, 9)
	failures := make([]string, 0, 9)
	detailsByCapability := make(map[string]map[string]any)

	run := func(capability string, call func() (int, model.QualityStatus, []string, error)) {
		started := time.Now()
		rows, quality, notes, err := call()
		item := optionalProviderProbeResult{Provider: "tushare", Capability: capability, Status: "passed", ElapsedMS: time.Since(started).Milliseconds(), Rows: rows, Quality: string(quality), QualityNote: notes}
		if details, ok := detailsByCapability[capability]; ok {
			item.Details = details
		}
		if err != nil {
			_, safeMessage := liveProbeErrorSummary(err)
			item.Error = safeMessage
			if isTusharePermissionRequired(err) {
				// Tushare 接口权限受账号积分档位和单接口权限约束；权限不足不能等同于 Token 无效或 Provider 不可用。
				item.Status = "permission_required"
			} else {
				item.Status = "failed"
				failures = append(failures, capability+": "+safeMessage)
			}
		}
		results = append(results, item)
	}

	tradeDate := endDate
	if os.Getenv("MARKET_DATA_LIVE_TUSHARE_DAILY_ONLY") != "1" {
		run("stock_basic", func() (int, model.QualityStatus, []string, error) {
			item, err := client.FetchStockBasic(ctx, symbol)
			if err != nil {
				return 0, "", nil, err
			}
			if item == nil || item.Symbol != symbol || item.Source != "tushare" || item.FetchedAt.IsZero() {
				return 0, "", nil, errLiveProbeContract("stock_basic identity/source/fetched_at mismatch")
			}
			return 1, item.QualityStatus, item.QualityReasons, nil
		})

		calendarStart := now.AddDate(0, 0, -14).Format("2006-01-02")
		calendar, calendarErr := client.FetchTradingCalendar(ctx, calendarStart, endDate)
		run("trading_calendar", func() (int, model.QualityStatus, []string, error) {
			if calendarErr != nil {
				return 0, "", nil, calendarErr
			}
			if calendar == nil || calendar.Market != "cn_a_share" || calendar.StartDate != calendarStart ||
				calendar.EndDate != endDate || calendar.Source != "tushare" || calendar.FetchedAt.IsZero() {
				return 0, "", nil, errLiveProbeContract("trading_calendar identity/source/date-range/fetched_at mismatch")
			}
			start, startErr := time.Parse("2006-01-02", calendarStart)
			end, endErr := time.Parse("2006-01-02", endDate)
			if startErr != nil || endErr != nil {
				return 0, "", nil, errLiveProbeContract("trading_calendar probe date range invalid")
			}
			expectedDays := int(end.Sub(start)/(24*time.Hour)) + 1
			if calendar.TotalDays != expectedDays || len(calendar.Items) != expectedDays {
				return len(calendar.Items), "", nil, errLiveProbeContract("trading_calendar returned incomplete natural-day coverage")
			}
			return len(calendar.Items), calendar.QualityStatus, calendar.QualityReasons, nil
		})

		tradeDate = endDate
		if calendarErr == nil && calendar != nil {
			for i := len(calendar.Items) - 1; i >= 0; i-- {
				if calendar.Items[i].IsTradingDay {
					tradeDate = calendar.Items[i].Date
					break
				}
			}
		}
	}

	run("daily_bars", func() (int, model.QualityStatus, []string, error) {
		bars, err := client.FetchDailyBars(ctx, symbol, startDate, endDate, 40, model.AdjustmentNone)
		if err != nil {
			return 0, "", nil, err
		}
		if len(bars) == 0 {
			return 0, "", nil, errLiveProbeContract("daily_bars returned no rows in the recent date range")
		}
		if message := liveProbeDailyContractError(bars, "tushare", "tushare", symbol, model.AdjustmentNone, startDate, endDate, 40); message != "" {
			return len(bars), "", nil, errLiveProbeContract(message)
		}
		return len(bars), bars[len(bars)-1].QualityStatus, bars[len(bars)-1].QualityReasons, nil
	})

	if os.Getenv("MARKET_DATA_LIVE_TUSHARE_DAILY_ONLY") != "1" {
		run("security_trading_status", func() (int, model.QualityStatus, []string, error) {
			item, err := client.FetchSecurityTradingStatus(ctx, symbol, tradeDate)
			if err != nil {
				return 0, "", nil, err
			}
			if item == nil || item.Symbol != symbol || item.TradeDate != tradeDate || item.Source != "tushare" || item.FetchedAt.IsZero() {
				return 0, "", nil, errLiveProbeContract("security_trading_status identity/source/fetched_at mismatch")
			}
			return 1, item.QualityStatus, item.QualityReasons, nil
		})

		run("fundamentals", func() (int, model.QualityStatus, []string, error) {
			item, err := client.FetchFundamentals(ctx, symbol, 2025, 4)
			if err != nil {
				return 0, "", nil, err
			}
			if item == nil || item.Symbol != symbol || item.Year != 2025 || item.Quarter != 4 || item.Source != "tushare" || item.FetchedAt.IsZero() {
				return 0, "", nil, errLiveProbeContract("fundamentals identity/period/source/fetched_at mismatch")
			}
			sections := make([]map[string]any, 0, len(item.Sections))
			statementCategories := make(map[string]bool, 3)
			statementHasDatedMetrics := make(map[string]bool, 3)
			statementVersionKeys := make(map[string]map[string]bool, 3)
			statementVersions := make([]map[string]any, 0, 36)
			statementVersionCount := 0
			statementPermissionDenied := false
			for _, section := range item.Sections {
				if isTushareStatementCategory(section.Category) {
					if statementCategories[section.Category] {
						return 0, "", nil, errLiveProbeContract("Tushare fundamentals returned duplicate statement categories")
					}
					statementCategories[section.Category] = true
					if section.Source != "tushare" || section.SourceVersion != tushareFundamentalsVersion || section.ReportDate != "2025-12-31" {
						return 0, "", nil, errLiveProbeContract("Tushare statement source/version/report-date mismatch")
					}
					statementVersionKeys[section.Category] = make(map[string]bool, len(section.Versions))
					for _, reason := range section.QualityReasons {
						if reason == "provider_statement_endpoint_permission_denied" {
							statementPermissionDenied = true
						}
					}
				}
				metrics := make([]map[string]any, 0, len(section.Metrics))
				for _, metric := range section.Metrics {
					metrics = append(metrics, map[string]any{
						"key": metric.Key, "name": metric.Name, "value": metric.Value,
						"unit": metric.Unit, "source_field": metric.SourceField,
					})
				}
				versions := make([]map[string]any, 0, len(section.Versions))
				for _, version := range section.Versions {
					if !isTushareStatementCategory(section.Category) {
						return 0, "", nil, errLiveProbeContract("non-statement section unexpectedly contains report versions")
					}
					if !isTushareStatementReportType(version.ReportType) || strings.TrimSpace(version.VersionKey) == "" ||
						len(version.ContentHash) != 64 || len(version.RawFields) == 0 {
						return 0, "", nil, errLiveProbeContract("Tushare statement version lost its report identity, content hash or raw fields")
					}
					if statementVersionKeys[section.Category][version.VersionKey] {
						return 0, "", nil, errLiveProbeContract("Tushare statement version key is duplicated")
					}
					statementVersionKeys[section.Category][version.VersionKey] = true
					if version.PublicationDate != "" {
						if _, parseErr := time.Parse("2006-01-02", version.PublicationDate); parseErr != nil ||
							(version.PublicationDate != version.ActualAnnouncementDate && version.PublicationDate != version.AnnouncementDate) {
							return 0, "", nil, errLiveProbeContract("Tushare statement publication date conflicts with source announcement dates")
						}
						if len(version.Metrics) > 0 {
							statementHasDatedMetrics[section.Category] = true
						}
					}
					statementVersionCount++
					versionDetail := map[string]any{
						"report_type": version.ReportType, "company_type": version.CompanyType, "end_type": version.EndType,
						"announcement_date": version.AnnouncementDate, "actual_announcement_date": version.ActualAnnouncementDate,
						"publication_date": version.PublicationDate, "version_key": version.VersionKey,
						"content_hash": version.ContentHash, "raw_field_count": len(version.RawFields),
						"metric_count": len(version.Metrics), "quality_status": version.QualityStatus,
						"quality_reasons": version.QualityReasons,
					}
					versions = append(versions, versionDetail)
					statementVersions = append(statementVersions, map[string]any{
						"category": section.Category, "version": versionDetail,
					})
				}
				sections = append(sections, map[string]any{
					"category": section.Category, "source": section.Source, "source_version": section.SourceVersion,
					"report_date": section.ReportDate, "publication_date": section.PublicationDate,
					"report_type": section.ReportType, "preferred_report_type": section.PreferredReportType,
					"available_at": section.AvailableAt, "has_data": section.HasData, "metrics": metrics,
					"versions": versions, "quality_status": section.QualityStatus, "quality_reasons": section.QualityReasons,
				})
			}
			if len(statementCategories) != 3 {
				return 0, "", nil, errLiveProbeContract("Tushare fundamentals did not return all three statement sections")
			}
			detailsByCapability["fundamentals"] = map[string]any{
				"symbol": item.Symbol, "year": item.Year, "quarter": item.Quarter,
				"source": item.Source, "source_version": item.SourceVersion, "fetched_at": item.FetchedAt,
				"system_observed_at": item.SystemObservedAt, "has_data": item.HasData,
				"quality_status": item.QualityStatus, "quality_reasons": item.QualityReasons,
				"statement_version_count": statementVersionCount, "statement_versions": statementVersions,
				"sections": sections,
			}
			if statementPermissionDenied {
				return statementVersionCount, item.QualityStatus, item.QualityReasons, errors.New("当前账号无接口访问权限：Tushare 三大报表接口")
			}
			if statementVersionCount == 0 {
				return 0, "", nil, errLiveProbeContract("Tushare three-statement endpoints returned no version rows")
			}
			for _, category := range []string{"income_statement", "balance_sheet", "cash_flow_statement"} {
				if !statementHasDatedMetrics[category] {
					return statementVersionCount, "", nil, errLiveProbeContract("Tushare statement category has no dated version with mapped metrics: " + category)
				}
			}
			return statementVersionCount, item.QualityStatus, item.QualityReasons, nil
		})

		run("valuations", func() (int, model.QualityStatus, []string, error) {
			item, err := client.FetchValuations(ctx, []string{symbol})
			if err != nil {
				return 0, "", nil, err
			}
			if item == nil || item.Source != "tushare" || item.FetchedAt.IsZero() || len(item.RequestedSymbols) != 1 || item.RequestedSymbols[0] != symbol {
				return 0, "", nil, errLiveProbeContract("valuations request/source/fetched_at mismatch")
			}
			valuationItems := make([]map[string]any, 0, len(item.Items))
			for _, value := range item.Items {
				valuationItems = append(valuationItems, map[string]any{
					"symbol": value.Symbol, "code": value.Code, "name": value.Name,
					"pe_ttm": value.PETTM, "pe_mrq": value.PEMRQ, "pe_static": value.PEStatic,
					"pb_mrq": value.PBMRQ, "ps_ttm": value.PSTTM, "pcf_ttm": value.PCFTTM,
					"turnover_rate_percent":       value.TurnoverRatePercent,
					"float_turnover_rate_percent": value.FloatTurnoverRatePercent,
					"volume_ratio":                value.VolumeRatio,
					"dividend_yield_percent":      value.DividendYieldPercent,
					"dividend_yield_ttm_percent":  value.DividendYieldTTMPercent,
					"source":                      value.Source, "source_version": value.SourceVersion,
					"fetched_at": value.FetchedAt, "quality_status": value.QualityStatus,
					"quality_reasons": value.QualityReasons,
				})
			}
			detailsByCapability["valuations"] = map[string]any{
				"requested_symbols": item.RequestedSymbols, "missing_symbols": item.MissingSymbols,
				"provider_report_date": item.ProviderReportDate, "provider_timestamp": item.ProviderTimestamp,
				"source": item.Source, "source_version": item.SourceVersion, "fetched_at": item.FetchedAt,
				"quality_status": item.QualityStatus, "quality_reasons": item.QualityReasons,
				"items": valuationItems,
			}
			return len(item.Items), item.QualityStatus, item.QualityReasons, nil
		})

		run("index_catalog", func() (int, model.QualityStatus, []string, error) {
			item, err := client.FetchIndexCatalog(ctx, "tushare")
			if err != nil {
				return 0, "", nil, err
			}
			if item == nil || item.Tag != "tushare" || item.Source != "tushare" || item.FetchedAt.IsZero() ||
				item.Total != len(item.Items) || len(item.Items) == 0 {
				return 0, "", nil, errLiveProbeContract("index_catalog identity/source/count/fetched_at mismatch")
			}
			return len(item.Items), item.QualityStatus, item.QualityReasons, nil
		})

		run("index_constituents", func() (int, model.QualityStatus, []string, error) {
			item, err := client.FetchIndexConstituents(ctx, "000300.SH")
			if err != nil {
				return 0, "", nil, err
			}
			if item == nil || item.IndexSymbol != "000300.SH" || item.Source != "tushare" || item.FetchedAt.IsZero() ||
				item.ProviderReportDate == "" || item.Total != len(item.Items) || len(item.Items) == 0 {
				return 0, "", nil, errLiveProbeContract("index_constituents identity/report-date/count/fetched_at mismatch")
			}
			return len(item.Items), item.QualityStatus, item.QualityReasons, nil
		})

		run("index_daily_bars", func() (int, model.QualityStatus, []string, error) {
			item, err := client.FetchIndexDailyBars(ctx, "000300.SH", startDate, endDate)
			if err != nil {
				return 0, "", nil, err
			}
			if item == nil || item.IndexSymbol != "000300.SH" || item.Source != "tushare" || item.FetchedAt.IsZero() ||
				item.StartDate != startDate || item.EndDate != endDate || item.Total != len(item.Items) || len(item.Items) == 0 {
				return 0, "", nil, errLiveProbeContract("index_daily_bars identity/date-range/count/fetched_at mismatch")
			}
			for _, bar := range item.Items {
				if bar.IndexSymbol != "000300.SH" || bar.TradeDate < startDate || bar.TradeDate > endDate ||
					bar.Open <= 0 || bar.High <= 0 || bar.Low <= 0 || bar.Close <= 0 || bar.Low > bar.High ||
					bar.Open < bar.Low || bar.Open > bar.High || bar.Close < bar.Low || bar.Close > bar.High {
					return len(item.Items), "", nil, errLiveProbeContract("index_daily_bars row contract mismatch")
				}
			}
			return len(item.Items), item.QualityStatus, item.QualityReasons, nil
		})
	}
	logOptionalProviderProbe(t, results, failures)
}

type liveTushareAdjustmentEvidenceItem struct {
	Symbol                string                   `json:"symbol"`
	AdjustmentFactors     []model.AdjustmentFactor `json:"adjustment_factors,omitempty"`
	CorporateActions      []model.CorporateAction  `json:"corporate_actions,omitempty"`
	FactorStatus          string                   `json:"factor_status"`
	FactorError           string                   `json:"factor_error,omitempty"`
	CorporateActionStatus string                   `json:"corporate_action_status"`
	CorporateActionError  string                   `json:"corporate_action_error,omitempty"`
}

type liveTushareAdjustmentEvidenceReport struct {
	GeneratedAt string                              `json:"generated_at"`
	StartDate   string                              `json:"start_date"`
	EndDate     string                              `json:"end_date"`
	Items       []liveTushareAdjustmentEvidenceItem `json:"items"`
}

// TestLiveTushareHistoricalAdjustmentEvidence checks whether the existing Tushare
// token can supply historical adjustment factors and dividend/corporate-action
// evidence for the same golden windows used by the public daily-bar probes.
func TestLiveTushareHistoricalAdjustmentEvidence(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_TUSHARE_ADJUSTMENT_TESTS") != "1" {
		t.Skip("set MARKET_DATA_LIVE_TUSHARE_ADJUSTMENT_TESTS=1 to query Tushare historical adjustment evidence")
	}
	token := strings.TrimSpace(os.Getenv("MARKET_DATA_TUSHARE_TOKEN"))
	if token == "" {
		token = strings.TrimSpace(os.Getenv("TUSHARE_TOKEN"))
	}
	if token == "" {
		t.Skip("Tushare adjustment evidence probe skipped: token is not configured")
	}
	startDate := strings.TrimSpace(os.Getenv("LIVE_PROBE_DAILY_START_DATE"))
	if startDate == "" {
		startDate = "2025-07-07"
	}
	endDate := strings.TrimSpace(os.Getenv("LIVE_PROBE_DAILY_END_DATE"))
	if endDate == "" {
		endDate = "2025-07-17"
	}
	if _, err := time.Parse("2006-01-02", startDate); err != nil {
		t.Fatalf("invalid LIVE_PROBE_DAILY_START_DATE: %v", err)
	}
	if _, err := time.Parse("2006-01-02", endDate); err != nil {
		t.Fatalf("invalid LIVE_PROBE_DAILY_END_DATE: %v", err)
	}
	if startDate > endDate {
		t.Fatalf("historical adjustment range is reversed: %s..%s", startDate, endDate)
	}
	symbols := []string{"600036.SH", "002982.SZ"}
	if configured := strings.TrimSpace(os.Getenv("LIVE_PROBE_DAILY_SYMBOLS")); configured != "" {
		symbols = strings.Split(configured, ",")
	}
	endpoint := strings.TrimSpace(os.Getenv("MARKET_DATA_TUSHARE_API_URL"))
	client := NewTushareConfigured(25*time.Second, endpoint, token)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	report := liveTushareAdjustmentEvidenceReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		StartDate:   startDate, EndDate: endDate,
		Items: make([]liveTushareAdjustmentEvidenceItem, 0, len(symbols)),
	}
	var failures []string
	for _, rawSymbol := range symbols {
		symbol := strings.ToUpper(strings.TrimSpace(rawSymbol))
		if symbol == "" {
			t.Fatalf("LIVE_PROBE_DAILY_SYMBOLS contains an empty symbol")
		}
		item := liveTushareAdjustmentEvidenceItem{Symbol: symbol}
		factors, factorErr := client.FetchAdjustmentFactors(ctx, symbol, startDate, endDate)
		if factorErr != nil {
			_, safe := liveProbeErrorSummary(factorErr)
			item.FactorError = safe
			if isTusharePermissionRequired(factorErr) {
				item.FactorStatus = "permission_required"
			} else {
				item.FactorStatus = "failed"
				failures = append(failures, symbol+" adjustment_factors: "+safe)
			}
		} else {
			item.AdjustmentFactors = factors
			item.FactorStatus = "returned"
			if len(factors) == 0 {
				item.FactorStatus = "returned_empty"
			}
			for _, factor := range factors {
				if factor.Symbol != symbol || factor.TradeDate < startDate || factor.TradeDate > endDate ||
					factor.Factor <= 0 || math.IsNaN(factor.Factor) || math.IsInf(factor.Factor, 0) ||
					factor.Source != "tushare" || factor.FetchedAt.IsZero() {
					failures = append(failures, symbol+" adjustment_factors: row contract invalid at "+factor.TradeDate)
					item.FactorStatus = "contract_invalid"
					break
				}
			}
		}

		actions, actionErr := client.FetchCorporateActions(ctx, symbol, startDate, endDate)
		if actionErr != nil {
			_, safe := liveProbeErrorSummary(actionErr)
			item.CorporateActionError = safe
			if isTusharePermissionRequired(actionErr) {
				item.CorporateActionStatus = "permission_required"
			} else {
				item.CorporateActionStatus = "failed"
				failures = append(failures, symbol+" corporate_actions: "+safe)
			}
		} else {
			item.CorporateActions = actions
			item.CorporateActionStatus = "returned"
			if len(actions) == 0 {
				item.CorporateActionStatus = "returned_empty"
			}
			for _, action := range actions {
				eventDate := action.ExDate
				if eventDate == "" {
					eventDate = action.AnnouncementDate
				}
				if action.Symbol != symbol || eventDate < startDate || eventDate > endDate ||
					action.Source != "tushare" || action.FetchedAt.IsZero() {
					failures = append(failures, symbol+" corporate_actions: row contract invalid at "+eventDate)
					item.CorporateActionStatus = "contract_invalid"
					break
				}
			}
		}
		report.Items = append(report.Items, item)
	}

	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("marshal Tushare historical adjustment evidence report: %v", err)
	}
	t.Logf("LIVE_TUSHARE_ADJUSTMENT_REPORT_BEGIN\n%s\nLIVE_TUSHARE_ADJUSTMENT_REPORT_END", encoded)
	if outputPath := strings.TrimSpace(os.Getenv("LIVE_TUSHARE_ADJUSTMENT_REPORT_PATH")); outputPath != "" {
		if writeErr := os.WriteFile(outputPath, append(encoded, '\n'), 0o644); writeErr != nil {
			t.Errorf("write Tushare historical adjustment evidence report: %v", writeErr)
		}
	}
	if len(failures) > 0 {
		t.Errorf("Tushare historical adjustment evidence failed: %s", strings.Join(failures, " | "))
	}
}

// TestLiveHithinkAnnualBalanceSheetPublicationDateRaw isolates the annual balance-sheet
// endpoint so a publication-date mismatch can be traced to the provider's raw fields.
func TestLiveHithinkAnnualBalanceSheetPublicationDateRaw(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_HITHINK_BALANCE_SHEET_RAW") != "1" {
		t.Skip("set MARKET_DATA_LIVE_HITHINK_BALANCE_SHEET_RAW=1 to query the Hithink balance-sheet endpoint")
	}
	apiKey := os.Getenv("MARKET_DATA_HITHINK_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("HITHINK_FINANCE_API_KEY")
	}
	if apiKey == "" {
		t.Skip("Hithink balance-sheet probe skipped: API key is not configured")
	}

	client := NewHithinkConfigured(25*time.Second, os.Getenv("MARKET_DATA_HITHINK_BASE_URL"), apiKey)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	symbol, err := hithinkDomesticSymbol("600519.SH")
	if err != nil {
		t.Fatalf("normalize target symbol: %v", err)
	}
	query := url.Values{}
	query.Set("thscode", symbol)
	query.Set("period", "annual")
	query.Set("limit", "20")
	raw, err := client.get(ctx, "/api/a-share/financials/balance-sheets", query)
	if err != nil {
		t.Fatalf("request Hithink annual balance-sheet endpoint: %v", err)
	}
	dataRaw, err := hithinkResponseData(raw)
	if err != nil {
		t.Fatalf("decode Hithink response envelope: %v", err)
	}
	var data struct {
		Item []map[string]json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(dataRaw, &data); err != nil {
		t.Fatalf("decode Hithink balance-sheet rows: %v", err)
	}

	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	evidence := make([]map[string]any, 0, 1)
	for rowIndex, row := range data.Item {
		var rowSymbol string
		if err := json.Unmarshal(row["thscode"], &rowSymbol); err != nil ||
			!strings.EqualFold(strings.TrimSpace(rowSymbol), symbol) {
			continue
		}
		periodEndValue, periodEndOK := hithinkParseFundamentalValue(row["period_end_ms"])
		periodEndDate, periodEndDateOK := hithinkDateFromMillis(periodEndValue, location)
		if !periodEndOK || !periodEndDateOK || periodEndDate != "2025-12-31" {
			continue
		}
		publicationRaw := row["report_date_ms"]
		publicationValue, publicationOK := hithinkParseFundamentalValue(publicationRaw)
		publicationDate, publicationDateOK := hithinkDateFromMillis(publicationValue, location)
		evidence = append(evidence, map[string]any{
			"row_index":              rowIndex,
			"thscode":                rowSymbol,
			"period_end_ms_raw":      string(row["period_end_ms"]),
			"period_end_date":        periodEndDate,
			"report_date_ms_raw":     string(publicationRaw),
			"publication_date":       publicationDate,
			"publication_date_valid": publicationOK && publicationDateOK,
			"assets_total_raw":       string(row["assets_total"]),
			"total_debt_raw":         string(row["total_debt"]),
		})
	}
	encoded, err := json.Marshal(map[string]any{
		"provider":           "hithink",
		"endpoint":           "/api/a-share/financials/balance-sheets",
		"symbol":             symbol,
		"period":             "annual",
		"target_report_date": "2025-12-31",
		"rows":               evidence,
	})
	if err != nil {
		t.Fatalf("marshal raw balance-sheet evidence: %v", err)
	}
	t.Logf("LIVE_HITHINK_BALANCE_SHEET_RAW_EVIDENCE %s", encoded)
	if len(evidence) != 1 {
		t.Fatalf("expected exactly one 600519.SH / 2025-12-31 balance-sheet row, got %d", len(evidence))
	}
	if evidence[0]["publication_date_valid"] != true {
		t.Fatalf("Hithink report_date_ms is missing or invalid for 2025-12-31 balance sheet")
	}
	if evidence[0]["publication_date"] != "2026-04-17" {
		t.Errorf("Hithink balance-sheet publication date mismatch: observed=%v expected=2026-04-17",
			evidence[0]["publication_date"])
	}
}

// TestLiveHithinkDailyBarsSingleWindow verifies one bounded real window without unsupported offset pagination.
func TestLiveHithinkDailyBarsSingleWindow(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_HITHINK_DAILY_BARS_SINGLE_WINDOW") != "1" {
		t.Skip("set MARKET_DATA_LIVE_HITHINK_DAILY_BARS_SINGLE_WINDOW=1 to query Hithink DailyBar adjustment modes")
	}
	apiKey := os.Getenv("MARKET_DATA_HITHINK_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("HITHINK_FINANCE_API_KEY")
	}
	if apiKey == "" {
		t.Skip("Hithink DailyBar probe skipped: API key is not configured")
	}

	client := NewHithinkConfigured(25*time.Second, os.Getenv("MARKET_DATA_HITHINK_BASE_URL"), apiKey)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	cases := []struct {
		name       string
		adjustment model.AdjustmentBasis
	}{
		{name: "none", adjustment: model.AdjustmentNone},
		{name: "forward", adjustment: model.AdjustmentForward},
		{name: "backward", adjustment: model.AdjustmentBackward},
	}
	for _, tc := range cases {
		bars, err := client.FetchDailyBars(ctx, "600519.SH", "2026-10-13", "2026-11-12", 100, tc.adjustment)
		if err != nil {
			t.Fatalf("Hithink DailyBar %s: %v", tc.name, err)
		}
		if len(bars) == 0 {
			t.Fatalf("Hithink DailyBar %s returned no rows", tc.name)
		}
		seen := make(map[string]struct{}, len(bars))
		firstDate, lastDate := bars[0].TradeDate, bars[0].TradeDate
		for _, bar := range bars {
			if bar.TradeDate < "2026-10-13" || bar.TradeDate > "2026-11-12" {
				t.Fatalf("Hithink DailyBar %s returned out-of-range date %s", tc.name, bar.TradeDate)
			}
			if _, exists := seen[bar.TradeDate]; exists {
				t.Fatalf("Hithink DailyBar %s returned duplicate date %s", tc.name, bar.TradeDate)
			}
			seen[bar.TradeDate] = struct{}{}
			if bar.TradeDate < firstDate {
				firstDate = bar.TradeDate
			}
			if bar.TradeDate > lastDate {
				lastDate = bar.TradeDate
			}
			if bar.AdjustmentBasis != tc.adjustment {
				t.Fatalf("Hithink DailyBar %s returned adjustment basis %q", tc.name, bar.AdjustmentBasis)
			}
		}
		t.Logf("LIVE_HITHINK_DAILY_BAR_SINGLE_WINDOW adjustment=%s rows=%d first=%s last=%s", tc.name, len(bars), firstDate, lastDate)
	}
}

// TestLiveHithinkDailyBarsBackwardRaw captures every raw row from all three
// adjustment modes. It deliberately bypasses DailyBar normalization so fractional
// adjusted volume remains visible as provider evidence rather than being discarded.
func TestLiveHithinkDailyBarsBackwardRaw(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_HITHINK_DAILY_BARS_BACKWARD_RAW") != "1" {
		t.Skip("set MARKET_DATA_LIVE_HITHINK_DAILY_BARS_BACKWARD_RAW=1 to query raw Hithink adjustment responses")
	}
	apiKey := os.Getenv("MARKET_DATA_HITHINK_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("HITHINK_FINANCE_API_KEY")
	}
	if apiKey == "" {
		t.Skip("Hithink adjustment probe skipped: API key is not configured")
	}

	const symbol = "600519.SH"
	const startDate = "2026-10-13"
	const endDate = "2026-11-12"
	client := NewHithinkConfigured(25*time.Second, os.Getenv("MARKET_DATA_HITHINK_BASE_URL"), apiKey)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	type rawDailyRow struct {
		TradeDate string `json:"trade_date"`
		DateMS    string `json:"date_ms_raw"`
		Open      string `json:"open_price_raw"`
		High      string `json:"high_price_raw"`
		Low       string `json:"low_price_raw"`
		Close     string `json:"close_price_raw"`
		Volume    string `json:"volume_raw"`
		Turnover  string `json:"turnover_raw"`
	}
	type modeEvidence struct {
		Adjustment string        `json:"adjustment"`
		Timestamp  *int64        `json:"timestamp,omitempty"`
		RowCount   int           `json:"row_count"`
		Rows       []rawDailyRow `json:"rows"`
	}
	report := map[string]any{
		"provider":     "hithink",
		"endpoint":     "/api/a-share/prices/historical",
		"symbol":       symbol,
		"start":        startDate,
		"end":          endDate,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
	}
	modes := make([]modeEvidence, 0, 3)
	expectedDates := []string(nil)
	for _, adjustment := range []string{"none", "forward", "backward"} {
		startMS := time.Date(2026, time.October, 13, 0, 0, 0, 0, location).UnixMilli()
		endMS := time.Date(2026, time.November, 12, 23, 59, 59, int(time.Second-time.Nanosecond), location).UnixMilli()
		query := url.Values{}
		query.Set("thscode", symbol)
		query.Set("interval", "1d")
		query.Set("start", strconv.FormatInt(startMS, 10))
		query.Set("end", strconv.FormatInt(endMS, 10))
		query.Set("adjust", adjustment)
		raw, err := client.get(ctx, "/api/a-share/prices/historical", query)
		if err != nil {
			t.Fatalf("request Hithink %s-adjusted historical endpoint: %v", adjustment, err)
		}
		dataRaw, err := hithinkResponseData(raw)
		if err != nil {
			t.Fatalf("decode Hithink %s-adjusted response envelope: %v", adjustment, err)
		}
		var data struct {
			Timestamp *int64                       `json:"timestamp"`
			Item      []map[string]json.RawMessage `json:"item"`
		}
		if err := json.Unmarshal(dataRaw, &data); err != nil {
			t.Fatalf("decode Hithink %s-adjusted rows: %v", adjustment, err)
		}
		if len(data.Item) == 0 {
			t.Fatalf("Hithink %s-adjusted response returned no rows", adjustment)
		}
		evidence := modeEvidence{Adjustment: adjustment, Timestamp: data.Timestamp, RowCount: len(data.Item), Rows: make([]rawDailyRow, 0, len(data.Item))}
		dates := make([]string, 0, len(data.Item))
		seen := make(map[string]struct{}, len(data.Item))
		for rowIndex, row := range data.Item {
			dateValue, dateOK := hithinkParseFundamentalValue(row["date_ms"])
			tradeDate, dateValid := hithinkDateFromMillis(dateValue, location)
			if !dateOK || !dateValid {
				t.Fatalf("Hithink %s-adjusted row %d has invalid date_ms: %s", adjustment, rowIndex, string(row["date_ms"]))
			}
			for _, field := range []string{"open_price", "high_price", "low_price", "close_price", "volume", "turnover"} {
				rawValue := strings.TrimSpace(string(row[field]))
				if rawValue == "" || rawValue == "null" {
					t.Fatalf("Hithink %s-adjusted row %d is missing raw field %s", adjustment, rowIndex, field)
				}
			}
			if _, duplicate := seen[tradeDate]; duplicate {
				t.Fatalf("Hithink %s-adjusted response has duplicate trade date %s", adjustment, tradeDate)
			}
			seen[tradeDate] = struct{}{}
			dates = append(dates, tradeDate)
			evidence.Rows = append(evidence.Rows, rawDailyRow{
				TradeDate: tradeDate,
				DateMS:    string(row["date_ms"]),
				Open:      string(row["open_price"]),
				High:      string(row["high_price"]),
				Low:       string(row["low_price"]),
				Close:     string(row["close_price"]),
				Volume:    string(row["volume"]),
				Turnover:  string(row["turnover"]),
			})
		}
		sort.Strings(dates)
		if expectedDates == nil {
			expectedDates = dates
		} else if !reflect.DeepEqual(expectedDates, dates) {
			t.Fatalf("Hithink %s-adjusted date coverage differs from previous modes: got=%v want=%v", adjustment, dates, expectedDates)
		}
		modes = append(modes, evidence)
	}
	if len(expectedDates) != 23 {
		t.Fatalf("Hithink adjustment window expected 23 trading dates, got %d: %v", len(expectedDates), expectedDates)
	}
	report["expected_trade_dates"] = expectedDates
	report["modes"] = modes

	actionQuery := url.Values{}
	actionQuery.Set("thscode", symbol)
	actionRaw, actionErr := client.get(ctx, "/api/a-share/corporate-actions/adjustment-factors", actionQuery)
	if actionErr != nil {
		t.Fatalf("request Hithink corporate-action adjustment factors: %v", actionErr)
	}
	actionDataRaw, actionErr := hithinkResponseData(actionRaw)
	if actionErr != nil {
		t.Fatalf("decode Hithink corporate-action response envelope: %v", actionErr)
	}
	var actionData struct {
		THSCode string                       `json:"thscode"`
		Ticker  string                       `json:"ticker"`
		Item    []map[string]json.RawMessage `json:"item"`
	}
	if actionErr := json.Unmarshal(actionDataRaw, &actionData); actionErr != nil {
		t.Fatalf("decode Hithink corporate-action rows: %v", actionErr)
	}
	if actionData.THSCode != symbol || actionData.Ticker != strings.Split(symbol, ".")[0] || len(actionData.Item) == 0 {
		t.Fatalf("Hithink corporate-action identity or event coverage invalid: thscode=%q ticker=%q rows=%d", actionData.THSCode, actionData.Ticker, len(actionData.Item))
	}
	type rawCorporateAction struct {
		ExDate           string `json:"ex_date"`
		ExDateMS         string `json:"ex_date_ms_raw"`
		DividendPerShare string `json:"dividend_per_share_raw"`
		PerShareBonus    string `json:"per_share_bonus_raw"`
	}
	actionRows := make([]rawCorporateAction, 0, len(actionData.Item))
	previousEventDate := ""
	for rowIndex, item := range actionData.Item {
		eventMillis, millisOK := hithinkParseFundamentalValue(item["ex_date_ms"])
		eventDate, dateOK := hithinkDateFromMillis(eventMillis, location)
		if !millisOK || !dateOK {
			t.Fatalf("Hithink corporate-action row %d has invalid ex_date_ms: %s", rowIndex, string(item["ex_date_ms"]))
		}
		if previousEventDate != "" && eventDate > previousEventDate {
			t.Fatalf("Hithink corporate-action events are not in documented descending ex-date order: previous=%s current=%s", previousEventDate, eventDate)
		}
		dividend := strings.TrimSpace(string(item["dividend_per_share"]))
		bonus := strings.TrimSpace(string(item["per_share_bonus"]))
		if dividend == "" || dividend == "null" || bonus == "" || bonus == "null" {
			t.Fatalf("Hithink corporate-action row %d is missing dividend_per_share or per_share_bonus", rowIndex)
		}
		actionRows = append(actionRows, rawCorporateAction{
			ExDate:           eventDate,
			ExDateMS:         string(item["ex_date_ms"]),
			DividendPerShare: string(item["dividend_per_share"]),
			PerShareBonus:    string(item["per_share_bonus"]),
		})
		previousEventDate = eventDate
	}
	priceScale, priceOffset, bonusScale := 1.0, 0.0, 1.0
	for _, action := range actionRows {
		dividend, parseErr := strconv.ParseFloat(action.DividendPerShare, 64)
		if parseErr != nil {
			t.Fatalf("parse Hithink dividend_per_share for %s: %v", action.ExDate, parseErr)
		}
		bonus, parseErr := strconv.ParseFloat(action.PerShareBonus, 64)
		if parseErr != nil {
			t.Fatalf("parse Hithink per_share_bonus for %s: %v", action.ExDate, parseErr)
		}
		multiplier := 1 + bonus
		priceScale = multiplier * priceScale
		priceOffset = multiplier*priceOffset + dividend
		bonusScale *= multiplier
	}

	noneByDate := make(map[string]rawDailyRow, len(modes[0].Rows))
	backwardByDate := make(map[string]rawDailyRow, len(modes[2].Rows))
	for _, row := range modes[0].Rows {
		noneByDate[row.TradeDate] = row
	}
	for _, row := range modes[2].Rows {
		backwardByDate[row.TradeDate] = row
	}
	priceMaxAbsError, volumeMaxAbsError := 0.0, 0.0
	turnoverUnchanged := true
	for tradeDate, rawRow := range noneByDate {
		adjustedRow, ok := backwardByDate[tradeDate]
		if !ok {
			t.Fatalf("Hithink backward response is missing raw trade date %s", tradeDate)
		}
		pricePairs := []struct {
			field    string
			raw      string
			adjusted string
		}{
			{field: "open", raw: rawRow.Open, adjusted: adjustedRow.Open},
			{field: "high", raw: rawRow.High, adjusted: adjustedRow.High},
			{field: "low", raw: rawRow.Low, adjusted: adjustedRow.Low},
			{field: "close", raw: rawRow.Close, adjusted: adjustedRow.Close},
		}
		for _, pair := range pricePairs {
			rawPrice, parseErr := strconv.ParseFloat(pair.raw, 64)
			if parseErr != nil {
				t.Fatalf("parse raw %s on %s: %v", pair.field, tradeDate, parseErr)
			}
			adjustedPrice, parseErr := strconv.ParseFloat(pair.adjusted, 64)
			if parseErr != nil {
				t.Fatalf("parse backward %s on %s: %v", pair.field, tradeDate, parseErr)
			}
			absError := math.Abs(rawPrice*priceScale + priceOffset - adjustedPrice)
			if absError > priceMaxAbsError {
				priceMaxAbsError = absError
			}
		}
		rawVolume, parseErr := strconv.ParseFloat(rawRow.Volume, 64)
		if parseErr != nil {
			t.Fatalf("parse raw volume on %s: %v", tradeDate, parseErr)
		}
		adjustedVolume, parseErr := strconv.ParseFloat(adjustedRow.Volume, 64)
		if parseErr != nil {
			t.Fatalf("parse backward volume on %s: %v", tradeDate, parseErr)
		}
		volumeError := math.Abs(rawVolume/bonusScale - adjustedVolume)
		if volumeError > volumeMaxAbsError {
			volumeMaxAbsError = volumeError
		}
		if rawRow.Turnover != adjustedRow.Turnover {
			turnoverUnchanged = false
		}
	}
	if priceMaxAbsError > 1e-6 || volumeMaxAbsError > 1e-6 || !turnoverUnchanged {
		t.Fatalf("Hithink backward affine reconstruction failed: price_max_abs_error=%g volume_max_abs_error=%g turnover_unchanged=%t", priceMaxAbsError, volumeMaxAbsError, turnoverUnchanged)
	}
	report["corporate_actions"] = map[string]any{
		"thscode":   actionData.THSCode,
		"ticker":    actionData.Ticker,
		"row_count": len(actionRows),
		"rows":      actionRows,
		"affine_transform": map[string]any{
			"price_scale":       priceScale,
			"price_offset":      priceOffset,
			"bonus_share_scale": bonusScale,
		},
		"reconstruction": map[string]any{
			"price_max_abs_error":  priceMaxAbsError,
			"volume_max_abs_error": volumeMaxAbsError,
			"turnover_unchanged":   turnoverUnchanged,
		},
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("marshal Hithink adjustment evidence report: %v", err)
	}
	t.Logf("LIVE_HITHINK_ADJUSTMENT_REPORT_BEGIN\n%s\nLIVE_HITHINK_ADJUSTMENT_REPORT_END", encoded)
	outputPath := strings.TrimSpace(os.Getenv("LIVE_HITHINK_ADJUSTMENT_REPORT_PATH"))
	if outputPath == "" {
		outputPath = "../../../live-historical-probe-report.json"
	}
	if writeErr := os.WriteFile(outputPath, append(encoded, '\n'), 0o644); writeErr != nil {
		t.Errorf("write Hithink adjustment evidence report: %v", writeErr)
	}
}

func liveAdjustmentReferenceKeyPaths(raw string) []string {
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil
	}
	paths := make([]string, 0)
	var visit func(any, string)
	visit = func(node any, prefix string) {
		switch current := node.(type) {
		case map[string]any:
			for key, child := range current {
				path := key
				if prefix != "" {
					path = prefix + "." + key
				}
				lower := strings.ToLower(key)
				if strings.Contains(lower, "reference") || strings.Contains(lower, "ref_date") || strings.Contains(lower, "refdate") {
					paths = append(paths, path)
				}
				visit(child, path)
			}
		case []any:
			for index, child := range current {
				visit(child, fmt.Sprintf("%s[%d]", prefix, index))
			}
		}
	}
	visit(value, "")
	sort.Strings(paths)
	return paths
}

// TestLiveEastmoneyTencentAdjustmentReferenceEvidence captures a small real adjusted
// window and records whether the provider response exposes an independent reference date.
func TestLiveEastmoneyTencentAdjustmentReferenceEvidence(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_EASTMONEY_TENCENT_ADJUSTMENT_TESTS") != "1" {
		t.Skip("set MARKET_DATA_LIVE_EASTMONEY_TENCENT_ADJUSTMENT_TESTS=1 to query Eastmoney and Tencent adjusted K-lines")
	}
	const symbol = "600519.SH"
	const startDate = "2026-10-13"
	const endDate = "2026-11-12"
	type probeCase struct {
		provider   string
		adjustment model.AdjustmentBasis
	}
	cases := []probeCase{
		{provider: "eastmoney", adjustment: model.AdjustmentForward},
		{provider: "eastmoney", adjustment: model.AdjustmentBackward},
		{provider: "tencent", adjustment: model.AdjustmentForward},
		{provider: "tencent", adjustment: model.AdjustmentBackward},
	}
	for _, tc := range cases {
		capture := &liveProbeCapture{}
		var bars []model.DailyBar
		var err error
		switch tc.provider {
		case "eastmoney":
			klineURL := "https://push2his.eastmoney.com/api/qt/stock/kline/get"
			origin, originErr := EastmoneyHTTPOrigin(klineURL)
			if originErr != nil {
				t.Fatalf("resolve Eastmoney K-line origin: %v", originErr)
			}
			doer := &http.Client{
				Timeout:       25 * time.Second,
				Transport:     capture.transport(),
				CheckRedirect: eastmoneyRedirectPolicy,
			}
			provider := NewEastmoneyConfigured(25*time.Second, "", klineURL, "").WithHTTPDoers(map[string]HTTPDoer{origin: doer})
			bars, err = provider.FetchDailyBars(context.Background(), symbol, startDate, endDate, 100, tc.adjustment)
		case "tencent":
			doer := &http.Client{
				Timeout:       25 * time.Second,
				Transport:     capture.transport(),
				CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
			}
			provider := NewTencentConfiguredWithHTTPDoers(25*time.Second, "", "", "", "", nil, doer, doer, nil)
			bars, err = provider.FetchDailyBars(context.Background(), symbol, startDate, endDate, 100, tc.adjustment)
		default:
			t.Fatalf("unsupported provider %q", tc.provider)
		}
		if err != nil {
			t.Fatalf("%s %s adjusted DailyBar request: %v", tc.provider, tc.adjustment, err)
		}
		if len(bars) == 0 {
			t.Fatalf("%s %s returned no adjusted DailyBar rows", tc.provider, tc.adjustment)
		}
		if contractErr := liveProbeDailyContractError(bars, tc.provider, tc.provider, symbol, tc.adjustment, startDate, endDate, 100); contractErr != "" {
			t.Fatalf("%s %s DailyBar contract: %s", tc.provider, tc.adjustment, contractErr)
		}
		methods := make([]string, 0, len(bars))
		referenceDates := make([]string, 0, len(bars))
		for _, bar := range bars {
			if bar.AdjustmentMethod != "" && (len(methods) == 0 || methods[len(methods)-1] != bar.AdjustmentMethod) {
				methods = append(methods, bar.AdjustmentMethod)
			}
			if bar.AdjustmentRefDate != "" && (len(referenceDates) == 0 || referenceDates[len(referenceDates)-1] != bar.AdjustmentRefDate) {
				referenceDates = append(referenceDates, bar.AdjustmentRefDate)
			}
		}
		responses := capture.snapshot()
		if len(responses) == 0 {
			t.Fatalf("%s %s returned bars without captured HTTP response evidence", tc.provider, tc.adjustment)
		}
		lastResponse := responses[len(responses)-1]
		evidence := map[string]any{
			"provider":                         tc.provider,
			"symbol":                           symbol,
			"adjustment":                       tc.adjustment,
			"rows":                             len(bars),
			"first_trade_date":                 bars[0].TradeDate,
			"last_trade_date":                  bars[len(bars)-1].TradeDate,
			"adjustment_methods":               methods,
			"adjustment_reference_dates":       referenceDates,
			"raw_response_reference_key_paths": liveAdjustmentReferenceKeyPaths(lastResponse.BodySample),
			"raw_response_truncated":           lastResponse.BodyTruncated,
			"http_responses":                   responses,
		}
		encoded, marshalErr := json.Marshal(evidence)
		if marshalErr != nil {
			t.Fatalf("marshal %s %s adjustment evidence: %v", tc.provider, tc.adjustment, marshalErr)
		}
		t.Logf("LIVE_ADJUSTMENT_REFERENCE_EVIDENCE %s", encoded)
	}
}

func TestLiveHithinkCapabilities(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_HITHINK_TESTS") != "1" {
		t.Skip("set MARKET_DATA_LIVE_HITHINK_TESTS=1 to call Hithink Finance endpoints")
	}
	apiKey := os.Getenv("MARKET_DATA_HITHINK_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("HITHINK_FINANCE_API_KEY")
	}
	if apiKey == "" {
		t.Skip("Hithink live probe skipped: MARKET_DATA_HITHINK_API_KEY or HITHINK_FINANCE_API_KEY is not configured")
	}
	baseURL := os.Getenv("MARKET_DATA_HITHINK_BASE_URL")
	client := NewHithinkConfigured(25*time.Second, baseURL, apiKey)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	now := time.Now().In(time.FixedZone("CST", 8*60*60))
	startDate, endDate := optionalProbeDateRange(now)
	const symbol = "600519.SH"
	results := make([]optionalProviderProbeResult, 0, 14)
	failures := make([]string, 0, 14)
	detailsByCapability := make(map[string]map[string]any)

	run := func(capability string, call func() (int, model.QualityStatus, []string, error)) {
		started := time.Now()
		rows, quality, notes, err := call()
		item := optionalProviderProbeResult{Provider: "hithink", Capability: capability, Status: "passed", ElapsedMS: time.Since(started).Milliseconds(), Rows: rows, Quality: string(quality), QualityNote: notes}
		if details, ok := detailsByCapability[capability]; ok {
			item.Details = details
		}
		if err != nil {
			_, safeMessage := liveProbeErrorSummary(err)
			item.Status, item.Error = "failed", safeMessage
			failures = append(failures, capability+": "+safeMessage)
		}
		results = append(results, item)
	}

	// daily-only 仅运行一次日线能力探测；客户端仍按接口返回条数递增 offset 读取分页，记录首次/重复 page、offset、row，发现重复即拒绝整次结果，不自动去重。
	if os.Getenv("MARKET_DATA_LIVE_HITHINK_DAILY_ONLY") == "1" {
		run("daily_bars_none", func() (int, model.QualityStatus, []string, error) {
			bars, err := client.FetchDailyBars(ctx, symbol, startDate, endDate, 40, model.AdjustmentNone)
			if err != nil {
				return 0, "", nil, err
			}
			if len(bars) == 0 {
				return 0, "", nil, errLiveProbeContract("daily_bars_none returned no rows in the recent date range")
			}
			if message := liveProbeDailyContractError(bars, "hithink", "hithink", symbol, model.AdjustmentNone, startDate, endDate, 40); message != "" {
				return len(bars), "", nil, errLiveProbeContract(message)
			}
			return len(bars), bars[len(bars)-1].QualityStatus, bars[len(bars)-1].QualityReasons, nil
		})
		logOptionalProviderProbe(t, results, failures)
		return
	}

	run("quote", func() (int, model.QualityStatus, []string, error) {
		item, err := client.FetchQuote(ctx, symbol)
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.Symbol != symbol || item.Source != "hithink" || item.FetchedAt.IsZero() || item.CurrentPrice == nil {
			return 0, "", nil, errLiveProbeContract("quote identity/source/fetched_at/current_price mismatch")
		}
		return 1, item.QualityStatus, item.QualityReasons, nil
	})

	for _, adjustment := range []model.AdjustmentBasis{
		model.AdjustmentNone, model.AdjustmentForward, model.AdjustmentBackward,
	} {
		adjustment := adjustment
		capability := "daily_bars_" + string(adjustment)
		run(capability, func() (int, model.QualityStatus, []string, error) {
			bars, err := client.FetchDailyBars(ctx, symbol, startDate, endDate, 40, adjustment)
			if err != nil {
				return 0, "", nil, err
			}
			if len(bars) == 0 {
				return 0, "", nil, errLiveProbeContract(capability + " returned no rows in the recent date range")
			}
			if message := liveProbeDailyContractError(bars, "hithink", "hithink", symbol, adjustment, startDate, endDate, 40); message != "" {
				return len(bars), "", nil, errLiveProbeContract(message)
			}
			expectedAdjustmentMethod := ""
			switch adjustment {
			case model.AdjustmentForward:
				expectedAdjustmentMethod = "hithink_api_forward"
			case model.AdjustmentBackward:
				expectedAdjustmentMethod = "hithink_api_backward"
			}
			if expectedAdjustmentMethod != "" {
				for _, bar := range bars {
					if bar.AdjustmentMethod != expectedAdjustmentMethod {
						return len(bars), "", nil, errLiveProbeContract(capability + " adjustment method metadata mismatch")
					}
				}
			}
			return len(bars), bars[len(bars)-1].QualityStatus, bars[len(bars)-1].QualityReasons, nil
		})
	}

	run("index_quotes", func() (int, model.QualityStatus, []string, error) {
		item, err := client.FetchIndexQuotes(ctx)
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.Source != "hithink" || item.FetchedAt.IsZero() || len(item.Items) != len(hithinkCoreIndexDefinitions) {
			return 0, "", nil, errLiveProbeContract("core index snapshot coverage mismatch")
		}
		return len(item.Items), item.QualityStatus, item.QualityReasons, nil
	})

	run("hot_rankings_popular", func() (int, model.QualityStatus, []string, error) {
		item, err := client.FetchHotStocks(ctx, "popular", 20)
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.RankingType != "popular" || item.Source != "hithink" || item.FetchedAt.IsZero() || len(item.Items) == 0 {
			return 0, "", nil, errLiveProbeContract("popular ranking identity/source/fetched_at/rows mismatch")
		}
		return len(item.Items), item.QualityStatus, item.QualityReasons, nil
	})

	run("valuations", func() (int, model.QualityStatus, []string, error) {
		item, err := client.FetchValuations(ctx, []string{symbol})
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.Source != "hithink" || item.FetchedAt.IsZero() || len(item.RequestedSymbols) != 1 || item.RequestedSymbols[0] != symbol {
			return 0, "", nil, errLiveProbeContract("valuations request/source/fetched_at mismatch")
		}
		valuationItems := make([]map[string]any, 0, len(item.Items))
		for _, value := range item.Items {
			valuationItems = append(valuationItems, map[string]any{
				"symbol": value.Symbol, "code": value.Code, "name": value.Name,
				"pe_ttm": value.PETTM, "pe_mrq": value.PEMRQ, "pe_static": value.PEStatic,
				"pb_mrq": value.PBMRQ, "ps_ttm": value.PSTTM, "pcf_ttm": value.PCFTTM,
				"turnover_rate_percent":       value.TurnoverRatePercent,
				"float_turnover_rate_percent": value.FloatTurnoverRatePercent,
				"volume_ratio":                value.VolumeRatio,
				"dividend_yield_percent":      value.DividendYieldPercent,
				"dividend_yield_ttm_percent":  value.DividendYieldTTMPercent,
				"source":                      value.Source, "source_version": value.SourceVersion,
				"fetched_at": value.FetchedAt, "quality_status": value.QualityStatus,
				"quality_reasons": value.QualityReasons,
			})
		}
		detailsByCapability["valuations"] = map[string]any{
			"requested_symbols": item.RequestedSymbols, "missing_symbols": item.MissingSymbols,
			"provider_report_date": item.ProviderReportDate, "provider_timestamp": item.ProviderTimestamp,
			"source": item.Source, "source_version": item.SourceVersion, "fetched_at": item.FetchedAt,
			"quality_status": item.QualityStatus, "quality_reasons": item.QualityReasons,
			"items": valuationItems,
		}
		return len(item.Items), item.QualityStatus, item.QualityReasons, nil
	})

	tradeDate := endDate
	run("trading_calendar", func() (int, model.QualityStatus, []string, error) {
		item, err := client.FetchTradingCalendar(ctx, startDate, endDate)
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.Market != "cn_a_share" || item.Source != "hithink" ||
			item.StartDate != startDate || item.EndDate != endDate || item.FetchedAt.IsZero() ||
			item.TotalDays != len(item.Items) || len(item.Items) == 0 {
			return 0, "", nil, errLiveProbeContract("trading_calendar identity/date-range/count/fetched_at mismatch")
		}
		for i := len(item.Items) - 1; i >= 0; i-- {
			if item.Items[i].IsTradingDay {
				tradeDate = item.Items[i].Date
				break
			}
		}
		return len(item.Items), item.QualityStatus, item.QualityReasons, nil
	})

	// 可显式指定历史交易日，用于验证「晚采集但来源时间早于研究截止点」的真实来源语义。
	if configured := strings.TrimSpace(os.Getenv("LIVE_HITHINK_LIMIT_POOL_TRADE_DATE")); configured != "" {
		tradeDate = configured
	}
	cutoffDate, cutoffErr := time.ParseInLocation("2006-01-02", tradeDate, providerMarketLocation())
	if cutoffErr != nil || cutoffDate.Format("2006-01-02") != tradeDate {
		t.Fatalf("Hithink full limit-pool probe trade date %q is invalid", tradeDate)
	}
	// 历史研究固定使用交易日 23:59:59（北京时间）作为截止点。
	researchCutoff := time.Date(cutoffDate.Year(), cutoffDate.Month(), cutoffDate.Day(), 23, 59, 59, 0, providerMarketLocation())
	run("limit_pools_full", func() (int, model.QualityStatus, []string, error) {
		up, err := client.FetchFullLimitPool(ctx, "up", tradeDate)
		if err != nil {
			return 0, "", nil, fmt.Errorf("fetch full limit-up pool: %w", err)
		}
		down, err := client.FetchFullLimitPool(ctx, "down", tradeDate)
		if err != nil {
			return 0, "", nil, fmt.Errorf("fetch full limit-down pool: %w", err)
		}
		validatePool := func(pool *model.LimitPoolSnapshot, poolType string) error {
			if pool == nil || pool.PoolType != poolType || pool.TradeDate != tradeDate ||
				pool.Source != "hithink" || pool.FetchedAt.IsZero() ||
				pool.ProviderTimestamp == nil || pool.ProviderTimestamp.IsZero() ||
				pool.ProviderTimestamp.After(pool.FetchedAt) ||
				pool.ProviderTimestamp.After(researchCutoff) ||
				pool.ProviderTimestamp.In(providerMarketLocation()).Format("2006-01-02") != tradeDate ||
				pool.ProviderReportDate != tradeDate {
				return fmt.Errorf("%s pool identity or source business time mismatch", poolType)
			}
			if pool.Total < 0 || pool.TotalIsLowerBound || pool.Total != len(pool.Items) ||
				pool.ProviderReturned != len(pool.Items) || pool.HasData != (len(pool.Items) > 0) {
				return fmt.Errorf("%s pool is not complete: total=%d returned=%d items=%d lower_bound=%v has_data=%v",
					poolType, pool.Total, pool.ProviderReturned, len(pool.Items), pool.TotalIsLowerBound, pool.HasData)
			}
			return nil
		}
		if err := validatePool(up, "up"); err != nil {
			return 0, "", nil, errLiveProbeContract(err.Error())
		}
		if err := validatePool(down, "down"); err != nil {
			return 0, "", nil, errLiveProbeContract(err.Error())
		}
		if len(up.Items)+len(down.Items) == 0 {
			return 0, "", nil, errLiveProbeContract("both full limit pools are empty; the requested date cannot be established as a usable session")
		}

		upSymbols := make(map[string]struct{}, len(up.Items))
		for _, item := range up.Items {
			if item.Symbol == "" {
				return 0, "", nil, errLiveProbeContract("limit-up pool contains an empty symbol")
			}
			if _, exists := upSymbols[item.Symbol]; exists {
				return 0, "", nil, errLiveProbeContract("limit-up pool contains a duplicate symbol")
			}
			upSymbols[item.Symbol] = struct{}{}
		}
		downSymbols := make(map[string]struct{}, len(down.Items))
		for _, item := range down.Items {
			if item.Symbol == "" {
				return 0, "", nil, errLiveProbeContract("limit-down pool contains an empty symbol")
			}
			if _, exists := downSymbols[item.Symbol]; exists {
				return 0, "", nil, errLiveProbeContract("limit-down pool contains a duplicate symbol")
			}
			if _, overlap := upSymbols[item.Symbol]; overlap {
				return 0, "", nil, errLiveProbeContract("a security appears in both full limit-up and limit-down pools")
			}
			downSymbols[item.Symbol] = struct{}{}
		}

		var absentSymbol string
		for _, candidate := range []string{"600519.SH", "601398.SH", "600036.SH", "000001.SZ", "000858.SZ"} {
			if _, inUp := upSymbols[candidate]; inUp {
				continue
			}
			if _, inDown := downSymbols[candidate]; inDown {
				continue
			}
			absentSymbol = candidate
			break
		}
		if absentSymbol == "" {
			return 0, "", nil, errLiveProbeContract("no absent-symbol sample is available for full-pool none semantics")
		}
		nonePayload, err := marketdataapp.BuildLimitPoolFactsPayload(up, down, absentSymbol)
		if err != nil {
			return 0, "", nil, fmt.Errorf("build none sample from full pools: %w", err)
		}
		if nonePayload.LimitStatus != marketdataapp.LimitPoolStatusNone {
			return 0, "", nil, errLiveProbeContract("complete full pools did not produce none for an absent security")
		}
		if len(up.Items) > 0 {
			upPayload, buildErr := marketdataapp.BuildLimitPoolFactsPayload(up, down, up.Items[0].Symbol)
			if buildErr != nil || upPayload.LimitStatus != marketdataapp.LimitPoolStatusUp {
				return 0, "", nil, errLiveProbeContract("full limit-up pool sample did not produce limit_up")
			}
		}
		if len(down.Items) > 0 {
			downPayload, buildErr := marketdataapp.BuildLimitPoolFactsPayload(up, down, down.Items[0].Symbol)
			if buildErr != nil || downPayload.LimitStatus != marketdataapp.LimitPoolStatusDown {
				return 0, "", nil, errLiveProbeContract("full limit-down pool sample did not produce limit_down")
			}
		}

		qualityNotes := append([]string(nil), up.QualityReasons...)
		for _, reason := range down.QualityReasons {
			found := false
			for _, existing := range qualityNotes {
				if existing == reason {
					found = true
					break
				}
			}
			if !found {
				qualityNotes = append(qualityNotes, reason)
			}
		}
		detailsByCapability["limit_pools_full"] = map[string]any{
			"trade_date":      tradeDate,
			"research_cutoff": researchCutoff.Format(time.RFC3339),
			"up": map[string]any{
				"total": up.Total, "returned": up.ProviderReturned, "provider_timestamp": up.ProviderTimestamp,
				"provider_report_date": up.ProviderReportDate, "fetched_at": up.FetchedAt,
				"complete": up.Total == len(up.Items) && !up.TotalIsLowerBound,
			},
			"down": map[string]any{
				"total": down.Total, "returned": down.ProviderReturned, "provider_timestamp": down.ProviderTimestamp,
				"provider_report_date": down.ProviderReportDate, "fetched_at": down.FetchedAt,
				"complete": down.Total == len(down.Items) && !down.TotalIsLowerBound,
			},
			"none_sample_symbol": absentSymbol,
			"none_sample_status": nonePayload.LimitStatus,
			"observed_at":        nonePayload.ObservedAt,
			"system_observed_at": nonePayload.SystemObservedAt,
			"quality_status":     nonePayload.QualityStatus,
		}
		return len(up.Items) + len(down.Items), model.QualityStatus(nonePayload.QualityStatus), qualityNotes, nil
	})

	run("dragon_tiger", func() (int, model.QualityStatus, []string, error) {
		item, err := client.FetchDragonTiger(ctx, tradeDate, 1, 20)
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.TradeDate != tradeDate || item.Source != "hithink" ||
			item.FetchedAt.IsZero() || item.Total < len(item.Items) || item.Returned != len(item.Items) {
			return 0, "", nil, errLiveProbeContract("dragon_tiger identity/date/count/fetched_at mismatch")
		}
		return len(item.Items), item.QualityStatus, item.QualityReasons, nil
	})

	indexSymbol := ""
	run("index_catalog_industry", func() (int, model.QualityStatus, []string, error) {
		item, err := client.FetchIndexCatalog(ctx, "industry")
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.Tag != "industry" || item.Source != "hithink" ||
			item.FetchedAt.IsZero() || item.Total != len(item.Items) || len(item.Items) == 0 {
			return 0, "", nil, errLiveProbeContract("index_catalog identity/count/fetched_at mismatch")
		}
		indexSymbol = item.Items[0].Symbol
		return len(item.Items), item.QualityStatus, item.QualityReasons, nil
	})

	run("index_constituents", func() (int, model.QualityStatus, []string, error) {
		if indexSymbol == "" {
			return 0, "", nil, errLiveProbeContract("index_constituents skipped because index catalog was unavailable")
		}
		item, err := client.FetchIndexConstituents(ctx, indexSymbol)
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.IndexSymbol != indexSymbol || item.Source != "hithink" ||
			item.FetchedAt.IsZero() || item.Total != len(item.Items) || len(item.Items) == 0 {
			return 0, "", nil, errLiveProbeContract("index_constituents identity/count/fetched_at mismatch")
		}
		return len(item.Items), item.QualityStatus, item.QualityReasons, nil
	})

	run("index_daily_bars", func() (int, model.QualityStatus, []string, error) {
		if indexSymbol == "" {
			return 0, "", nil, errLiveProbeContract("index_daily_bars skipped because index catalog was unavailable")
		}
		item, err := client.FetchIndexDailyBars(ctx, indexSymbol, startDate, endDate)
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.IndexSymbol != indexSymbol || item.Source != "hithink" ||
			item.FetchedAt.IsZero() || item.StartDate != startDate || item.EndDate != endDate ||
			item.Total != len(item.Items) || len(item.Items) == 0 {
			return 0, "", nil, errLiveProbeContract("index_daily_bars identity/date-range/count/fetched_at mismatch")
		}
		for _, bar := range item.Items {
			if bar.IndexSymbol != indexSymbol || bar.TradeDate < startDate || bar.TradeDate > endDate ||
				bar.Open <= 0 || bar.High <= 0 || bar.Low <= 0 || bar.Close <= 0 || bar.Low > bar.High ||
				bar.Open < bar.Low || bar.Open > bar.High || bar.Close < bar.Low || bar.Close > bar.High {
				return len(item.Items), "", nil, errLiveProbeContract("index_daily_bars row contract mismatch")
			}
		}
		return len(item.Items), item.QualityStatus, item.QualityReasons, nil
	})

	run("fundamentals", func() (int, model.QualityStatus, []string, error) {
		item, err := client.FetchFundamentals(ctx, symbol, 2025, 4)
		if err != nil {
			return 0, "", nil, err
		}
		if item == nil || item.Symbol != symbol || item.Year != 2025 || item.Quarter != 4 ||
			item.Source != "hithink" || item.FetchedAt.IsZero() {
			return 0, "", nil, errLiveProbeContract("fundamentals identity/period/source/fetched_at mismatch")
		}
		sections := make([]map[string]any, 0, len(item.Sections))
		for _, section := range item.Sections {
			metrics := make([]map[string]any, 0, len(section.Metrics))
			for _, metric := range section.Metrics {
				metrics = append(metrics, map[string]any{
					"key": metric.Key, "name": metric.Name, "value": metric.Value,
					"unit": metric.Unit, "source_field": metric.SourceField,
				})
			}
			sections = append(sections, map[string]any{
				"category": section.Category, "report_date": section.ReportDate,
				"publication_date": section.PublicationDate, "available_at": section.AvailableAt,
				"has_data": section.HasData, "metrics": metrics,
				"quality_status": section.QualityStatus, "quality_reasons": section.QualityReasons,
			})
		}
		statementPublicationDates := make(map[string]string, 3)
		publicationDateMismatch := false
		for _, section := range item.Sections {
			switch section.Category {
			case "income_statement", "balance_sheet", "cash_flow_statement":
				statementPublicationDates[section.Category] = section.PublicationDate
				if section.PublicationDate != "2026-04-17" {
					publicationDateMismatch = true
				}
			}
		}
		notes := append([]string(nil), item.QualityReasons...)
		if publicationDateMismatch {
			notes = append(notes, "official_2025_annual_report_publication_date_mismatch")
		}
		metricEvidence, metricMismatch := hithinkLiveAnnualStatementEvidence(item)
		if metricMismatch {
			notes = append(notes, "official_2025_annual_report_statement_metric_mismatch")
		}
		detailsByCapability["fundamentals"] = map[string]any{
			"symbol": item.Symbol, "year": item.Year, "quarter": item.Quarter,
			"source": item.Source, "source_version": item.SourceVersion, "fetched_at": item.FetchedAt,
			"system_observed_at": item.SystemObservedAt, "has_data": item.HasData,
			"quality_status": item.QualityStatus, "quality_reasons": item.QualityReasons,
			"publication_date_evidence": map[string]any{
				"expected": "2026-04-17",
				"observed": statementPublicationDates,
				"status":   map[bool]string{true: "mismatch", false: "matched"}[publicationDateMismatch],
				"basis":    "贵州茅台 2025 年年度报告官方披露日期",
			},
			"official_metric_evidence": map[string]any{
				"basis":  "贵州茅台 2025 年年度报告合并报表；仅适用于 600519.SH / 2025Q4 固定样本",
				"status": map[bool]string{true: "mismatch", false: "matched"}[metricMismatch],
				"items":  metricEvidence,
			},
			"sections": sections,
		}
		return len(item.Sections), item.QualityStatus, notes, nil
	})
	logOptionalProviderProbe(t, results, failures)
}

func TestLiveXueqiuHotRankings(t *testing.T) {
	if os.Getenv("MARKET_DATA_LIVE_XUEQIU_TESTS") != "1" {
		t.Skip("set MARKET_DATA_LIVE_XUEQIU_TESTS=1 to call Xueqiu ranking endpoints")
	}
	cookie := os.Getenv("MARKET_DATA_XUEQIU_COOKIE")
	baseURL := os.Getenv("MARKET_DATA_XUEQIU_BASE_URL")
	client := NewXueqiuConfigured(25*time.Second, baseURL, cookie)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	results := make([]optionalProviderProbeResult, 0, 2)
	failures := make([]string, 0, 2)
	for _, rankingType := range []string{"popular", "surge"} {
		started := time.Now()
		item, err := client.FetchHotStocks(ctx, rankingType, 20)
		result := optionalProviderProbeResult{Provider: "xueqiu", Capability: "hot_rankings_" + rankingType, Status: "passed", ElapsedMS: time.Since(started).Milliseconds()}
		if err != nil {
			_, safeMessage := liveProbeErrorSummary(err)
			result.Status, result.Error = "failed", safeMessage
			failures = append(failures, rankingType+": "+safeMessage)
		} else if item == nil || item.RankingType != rankingType || item.Source != "xueqiu" || item.FetchedAt.IsZero() || len(item.Items) == 0 {
			result.Status, result.Error = "failed", "ranking identity/source/fetched_at/rows mismatch"
			failures = append(failures, rankingType+": "+result.Error)
		} else {
			result.Rows = len(item.Items)
			result.Quality = string(item.QualityStatus)
			result.QualityNote = item.QualityReasons
		}
		results = append(results, result)
	}
	logOptionalProviderProbe(t, results, failures)
}
