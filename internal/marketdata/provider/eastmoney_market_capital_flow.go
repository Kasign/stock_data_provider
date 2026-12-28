package provider

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

const eastmoneyMarketCapitalFlowVersion = "eastmoney-market-fflow-v1"

// marketCapitalFlowEndpoint 复用日 K Provider 的 push2his Origin，避免新增一套网络出口配置。
func (p *Eastmoney) marketCapitalFlowEndpoint() string {
	if p == nil {
		return "https://push2his.eastmoney.com/api/qt/stock/fflow/daykline/get"
	}
	parsed, err := url.Parse(strings.TrimSpace(p.klineURL))
	if err == nil && parsed.Scheme != "" && parsed.Host != "" {
		parsed.Path = "/api/qt/stock/fflow/daykline/get"
		parsed.RawQuery = ""
		parsed.Fragment = ""
		return parsed.String()
	}
	return "https://push2his.eastmoney.com/api/qt/stock/fflow/daykline/get"
}

// FetchMarketCapitalFlow 获取东方财富沪深市场汇总资金流，不通过抽样个股求和伪造全市场数据。
func (p *Eastmoney) FetchMarketCapitalFlow(ctx context.Context, startDate, endDate string) (*model.MarketCapitalFlowSnapshot, error) {
	if p == nil {
		return nil, errors.New("Eastmoney provider is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	start, err := time.Parse("2006-01-02", strings.TrimSpace(startDate))
	if err != nil || start.Format("2006-01-02") != startDate {
		return nil, errors.New("Eastmoney market-capital-flow start date must use YYYY-MM-DD")
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(endDate))
	if err != nil || end.Format("2006-01-02") != endDate || end.Before(start) {
		return nil, errors.New("Eastmoney market-capital-flow end date must use YYYY-MM-DD and not precede start")
	}
	today := providerNowUTC().In(providerMarketLocation()).Format("2006-01-02")
	if endDate > today {
		return nil, errors.New("Eastmoney market-capital-flow end date must not be in the future")
	}

	// secid 与 secid2 分别代表上证、深证；东方财富直接返回大盘汇总行。
	params := url.Values{
		"lmt":     {"0"},
		"klt":     {"101"},
		"secid":   {"1.000001"},
		"secid2":  {"0.399001"},
		"fields1": {"f1,f2,f3,f7"},
		"fields2": {"f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61,f62,f63,f64,f65"},
		"ut":      {p.ut},
		"_":       {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
	}
	var payload struct {
		RC   *int `json:"rc"`
		Data *struct {
			KLines []string `json:"klines"`
		} `json:"data"`
	}
	if err := p.getJSONWithRetry(ctx, p.marketCapitalFlowEndpoint(), params, &payload, 8*time.Second); err != nil {
		addEastmoneyMarketCapitalFlowIssue(ctx, "request", "HTTP response", "request_error", "successful JSON response", "request_error", "东方财富大盘资金流请求或响应解析失败")
		return nil, fmt.Errorf("Eastmoney market-capital-flow request: %w", err)
	}
	if payload.RC != nil && *payload.RC != 0 {
		addEastmoneyMarketCapitalFlowIssue(ctx, "provider_status", "rc", "provider_error", "rc equal to zero", "non_success", "东方财富大盘资金流接口明确返回非成功 rc")
		return nil, fmt.Errorf("Eastmoney market-capital-flow provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil || len(payload.Data.KLines) == 0 {
		addEastmoneyMarketCapitalFlowIssue(ctx, "observations", "data.klines", "empty_result", "at least one dated market observation", "empty", "东方财富大盘资金流响应没有可用的日级观测")
		return nil, errors.New("Eastmoney market-capital-flow response has no daily observations")
	}

	out := &model.MarketCapitalFlowSnapshot{
		StartDate: startDate, EndDate: endDate, Source: p.Name(),
		SourceVersion: eastmoneyMarketCapitalFlowVersion, FetchedAt: providerNowUTC(),
		QualityStatus:  model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed"},
		Items:          make([]model.MarketCapitalFlowItem, 0, len(payload.Data.KLines)),
	}
	seen := make(map[string]struct{}, len(payload.Data.KLines))
	for rowIndex, line := range payload.Data.KLines {
		cells := strings.Split(line, ",")
		if len(cells) == 0 {
			return nil, fmt.Errorf("Eastmoney market-capital-flow row %d is empty", rowIndex)
		}
		date := strings.TrimSpace(cells[0])
		parsedDate, dateErr := time.Parse("2006-01-02", date)
		if dateErr != nil || parsedDate.Format("2006-01-02") != date {
			addEastmoneyMarketCapitalFlowParseIssue(ctx, rowIndex, "trade_date", "f51", "invalid_date", "YYYY-MM-DD", date)
			return nil, fmt.Errorf("Eastmoney market-capital-flow row %d has an invalid date", rowIndex)
		}
		if date > today {
			addEastmoneyMarketCapitalFlowParseIssue(ctx, rowIndex, "trade_date", "f51", "future_date", "date not later than current Shanghai date", date)
			return nil, fmt.Errorf("Eastmoney market-capital-flow row date %s is in the future", date)
		}
		if _, exists := seen[date]; exists {
			addEastmoneyMarketCapitalFlowParseIssue(ctx, rowIndex, "trade_date", "f51", "duplicate_date", "unique trade date", date)
			return nil, fmt.Errorf("Eastmoney market-capital-flow response contains duplicate date %s", date)
		}
		seen[date] = struct{}{}
		if date < startDate || date > endDate {
			continue
		}

		item := model.MarketCapitalFlowItem{TradeDate: date}
		fields := []struct {
			index int
			name  string
			dest  **float64
		}{
			{1, "net_amount_cny", &item.NetAmountCNY},
			{6, "net_amount_rate_percent", &item.NetAmountRatePercent},
			{5, "extra_large_net_inflow_cny", &item.ExtraLargeNetInflowCNY},
			{10, "extra_large_net_inflow_rate_percent", &item.ExtraLargeNetInflowRatePct},
			{4, "large_net_inflow_cny", &item.LargeNetInflowCNY},
			{9, "large_net_inflow_rate_percent", &item.LargeNetInflowRatePercent},
			{3, "medium_net_inflow_cny", &item.MediumNetInflowCNY},
			{8, "medium_net_inflow_rate_percent", &item.MediumNetInflowRatePercent},
			{2, "small_net_inflow_cny", &item.SmallNetInflowCNY},
			{7, "small_net_inflow_rate_percent", &item.SmallNetInflowRatePercent},
			{11, "close_sh", &item.CloseSH},
			{12, "change_percent_sh", &item.ChangePercentSH},
			{13, "close_sz", &item.CloseSZ},
			{14, "change_percent_sz", &item.ChangePercentSZ},
		}
		for _, field := range fields {
			value, valueErr := parseEastmoneyMarketCapitalFlowValue(cells, field.index)
			if valueErr != nil {
				preview := ""
				if field.index < len(cells) {
					preview = cells[field.index]
				}
				addEastmoneyMarketCapitalFlowParseIssue(ctx, rowIndex, field.name, fmt.Sprintf("f%d", 51+field.index), "invalid_number", "finite number or empty provider value", preview)
				return nil, fmt.Errorf("Eastmoney market-capital-flow row %s has invalid %s: %w", date, field.name, valueErr)
			}
			*field.dest = value
			if value == nil {
				out.QualityReasons = appendMarketCapitalFlowReason(out.QualityReasons, "market_flow_field_missing_or_null")
			}
		}
		out.Items = append(out.Items, item)
	}
	sort.Slice(out.Items, func(i, j int) bool {
		return out.Items[i].TradeDate < out.Items[j].TradeDate
	})
	if len(out.Items) == 0 {
		return nil, fmt.Errorf("Eastmoney market-capital-flow has no observations in requested range %s..%s", startDate, endDate)
	}
	out.Total = len(out.Items)
	addEastmoneyMarketCapitalFlowWarning(ctx, -1, "provider_time", "market-capital-flow snapshot", "not_exposed_by_provider_contract", "source publication timestamp", "unavailable", "东方财富大盘资金流接口未提供可验证的源端发布时间，快照质量保持 degraded")
	return out, nil
}

// parseEastmoneyMarketCapitalFlowValue 将 "-"、空字符串和缺失列保留为 nil，不把未知金额补成零。
func parseEastmoneyMarketCapitalFlowValue(cells []string, index int) (*float64, error) {
	if index < 0 || index >= len(cells) {
		return nil, nil
	}
	raw := strings.TrimSpace(cells[index])
	if raw == "" || raw == "-" || strings.EqualFold(raw, "null") {
		return nil, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, errors.New("value is not a finite number")
	}
	return &value, nil
}

func addEastmoneyMarketCapitalFlowIssue(ctx context.Context, field, providerField, code, expected, actualType, message string) {
	report := validation.NewReport(8)
	report.Add(validation.FieldIssue{
		Stage: validation.StageParse, Field: field, ProviderField: providerField,
		Code: code, Expected: expected, ActualType: actualType,
		Severity: validation.SeverityError, Message: message,
	})
	validation.AddContextReport(ctx, report)
}

func addEastmoneyMarketCapitalFlowParseIssue(ctx context.Context, rowIndex int, field, providerField, code, expected, preview string) {
	report := validation.NewReport(8)
	issue := validation.FieldIssue{
		Stage: validation.StageParse, Field: field, ProviderField: providerField,
		Code: code, Expected: expected, ActualType: "string",
		ActualPreview: quoteIssuePreview(preview), Severity: validation.SeverityError,
		Message: "东方财富大盘资金流字段解析失败",
	}
	issue.RowIndex = &rowIndex
	report.Add(issue)
	validation.AddContextReport(ctx, report)
}

func addEastmoneyMarketCapitalFlowWarning(ctx context.Context, rowIndex int, field, providerField, code, expected, actualType, message string) {
	report := validation.NewReport(8)
	issue := validation.FieldIssue{
		Stage: validation.StageValidate, Field: field, ProviderField: providerField,
		Code: code, Expected: expected, ActualType: actualType,
		Severity: validation.SeverityWarning, Message: message,
	}
	if rowIndex >= 0 {
		issue.RowIndex = &rowIndex
	}
	report.Add(issue)
	validation.AddContextReport(ctx, report)
}
