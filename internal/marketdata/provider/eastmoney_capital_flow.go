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
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/validation"
)

const eastmoneyCapitalFlowVersion = "eastmoney-stock-capital-flow-v1"

type eastmoneyCapitalFlowObservation struct {
	date   string
	amount *float64
}

// FetchCapitalFlow 获取东方财富个股日主力净流入。金额按人民币元解释，源端未提供可验证的精确可用时间。
func (p *Eastmoney) FetchCapitalFlow(ctx context.Context, rawSymbol string) (*model.CapitalFlow, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		addEastmoneyCapitalFlowResponseIssue(ctx, "request", "context", "request_error", "active request context", "cancelled", "东方财富资金流请求上下文已取消或超时")
		return nil, err
	}
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !isTushareAShareSymbol(symbol) {
		return nil, fmt.Errorf("Eastmoney capital flow only supports common A-share equities, got %q", rawSymbol)
	}
	secid, err := eastmoneySecID(symbol)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimSpace(p.capitalFlowURL)
	if endpoint == "" {
		endpoint = defaultEastmoneyCapitalFlowURL
	}
	params := url.Values{
		"secid":   {secid},
		"fields1": {"f1,f2,f3,f7"},
		"fields2": {"f51,f52"},
		"klt":     {"101"},
		"lmt":     {"20"},
		"end":     {"20500101"},
		"ut":      {p.ut},
		"_":       {strconv.FormatInt(providerNowUTC().UnixMilli(), 10)},
	}
	var payload struct {
		RC   *int `json:"rc"`
		Data *struct {
			Code   string   `json:"code"`
			KLines []string `json:"klines"`
		} `json:"data"`
	}
	if err := p.getJSONWithRetry(ctx, endpoint, params, &payload, 8*time.Second); err != nil {
		addEastmoneyCapitalFlowResponseIssue(ctx, "request", "HTTP response", "request_error", "successful JSON response", "request_error", "东方财富资金流请求或响应解析失败")
		return nil, fmt.Errorf("Eastmoney capital-flow request: %w", err)
	}
	if payload.RC != nil && *payload.RC != 0 {
		addEastmoneyCapitalFlowResponseIssue(ctx, "provider_status", "rc", "provider_error", "rc equal to zero", "non_success", "东方财富资金流接口明确返回非成功 rc")
		return nil, fmt.Errorf("Eastmoney capital-flow provider error rc=%d", *payload.RC)
	}
	if payload.Data == nil {
		addEastmoneyCapitalFlowResponseIssue(ctx, "data", "data", "missing_data", "data object containing security identity and klines", "missing", "东方财富资金流响应缺少 data 对象")
		return nil, errors.New("Eastmoney capital-flow response has no daily observations")
	}
	if len(payload.Data.KLines) == 0 {
		addEastmoneyCapitalFlowResponseIssue(ctx, "observations", "data.klines", "empty_result", "at least one daily observation", "empty", "东方财富资金流响应 klines 为空")
		return nil, errors.New("Eastmoney capital-flow response has no daily observations")
	}
	requestedCode := strings.Split(symbol, ".")[0]
	returnedCode := strings.TrimSpace(payload.Data.Code)
	if returnedCode == "" {
		addEastmoneyCapitalFlowResponseIssue(ctx, "symbol", "data.code", "missing_requested_identity", "six-digit returned security code", "missing", "东方财富资金流响应未回显证券代码，无法验证证券身份")
		return nil, errors.New("Eastmoney capital-flow response is missing security code")
	}
	if len(returnedCode) != 6 {
		addEastmoneyCapitalFlowResponseIssue(ctx, "symbol", "data.code", "invalid_symbol", "six-digit security code", "invalid", "东方财富资金流响应证券代码格式无效")
		return nil, fmt.Errorf("Eastmoney capital-flow response has invalid security code %q", returnedCode)
	}
	if returnedCode != requestedCode {
		addEastmoneyCapitalFlowResponseIssue(ctx, "symbol", "data.code", "symbol_mismatch", "returned code equal to requested security code", "mismatch", "东方财富资金流响应证券代码与请求证券不一致")
		return nil, fmt.Errorf("Eastmoney capital-flow symbol mismatch: requested %s, returned code %q", symbol, returnedCode)
	}

	loc := providerMarketLocation()
	today := providerNowUTC().In(loc).Format("2006-01-02")
	observations := make([]eastmoneyCapitalFlowObservation, 0, len(payload.Data.KLines))
	seen := make(map[string]struct{}, len(payload.Data.KLines))
	for index, line := range payload.Data.KLines {
		fields := strings.Split(line, ",")
		if len(fields) < 2 {
			addEastmoneyCapitalFlowParseIssue(ctx, index, "row", "kline", "missing_column_value", "date and main net-inflow amount", "string", line, "Eastmoney capital-flow row has fewer than two fields")
			return nil, fmt.Errorf("Eastmoney capital-flow row %d has fewer than two fields", index)
		}
		date := strings.TrimSpace(fields[0])
		parsedDate, dateErr := time.Parse("2006-01-02", date)
		if dateErr != nil || parsedDate.Format("2006-01-02") != date {
			addEastmoneyCapitalFlowParseIssue(ctx, index, "trade_date", "f51", "invalid_date", "YYYY-MM-DD", "string", date, "Eastmoney capital-flow trade date is invalid")
			return nil, fmt.Errorf("Eastmoney capital-flow row %d has an invalid date", index)
		}
		if date > today {
			addEastmoneyCapitalFlowParseIssue(ctx, index, "trade_date", "f51", "future_date", "date not later than current Shanghai date", "string", date, "Eastmoney capital-flow trade date is in the future")
			return nil, fmt.Errorf("Eastmoney capital-flow row date %s is in the future", date)
		}
		if _, exists := seen[date]; exists {
			addEastmoneyCapitalFlowParseIssue(ctx, index, "trade_date", "f51", "duplicate_date", "unique trade date", "string", date, "Eastmoney capital-flow response contains a duplicate trade date")
			return nil, fmt.Errorf("Eastmoney capital-flow response contains duplicate date %s", date)
		}
		seen[date] = struct{}{}

		rawAmount := strings.TrimSpace(fields[1])
		var amount *float64
		if rawAmount != "" && rawAmount != "-" && !strings.EqualFold(rawAmount, "null") {
			value, parseErr := strconv.ParseFloat(rawAmount, 64)
			if parseErr != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				addEastmoneyCapitalFlowParseIssue(ctx, index, "main_net_inflow", "f52", "invalid_number", "finite number", "string", rawAmount, "Eastmoney capital-flow amount is not a finite number")
				return nil, fmt.Errorf("Eastmoney capital-flow row %s has an invalid main net-inflow amount", date)
			}
			amount = &value
		}
		observations = append(observations, eastmoneyCapitalFlowObservation{date: date, amount: amount})
	}
	sort.Slice(observations, func(i, j int) bool {
		return observations[i].date > observations[j].date
	})
	if len(observations) > 10 {
		observations = observations[:10]
	}
	if len(observations) == 0 {
		return nil, errors.New("Eastmoney capital-flow response contains no usable observations")
	}

	now := providerNowUTC()
	history := make([]model.CapitalFlowObservation, 0, len(observations))
	for _, observation := range observations {
		history = append(history, model.CapitalFlowObservation{TradeDate: observation.date, MainNetInflow: observation.amount})
	}
	out := &model.CapitalFlow{
		Symbol: symbol, ProviderDate: observations[0].date, History: history,
		SourceVersion: eastmoneyCapitalFlowVersion, Observations: len(observations),
		Source: p.Name(), FetchedAt: now, QualityStatus: model.QualityDegraded,
		QualityReasons: []string{"provider_snapshot_timestamp_not_exposed", "eastmoney_daily_main_net_inflow_series"},
	}
	addEastmoneyCapitalFlowWarning(ctx, -1, "provider_time", "capital-flow snapshot", "not_exposed_by_provider_contract", "source publication timestamp", "unavailable", "Eastmoney capital-flow endpoint does not expose an exact source snapshot/publication timestamp")
	out.MainNetInflow = observations[0].amount
	out.Inflow5D = sumEastmoneyCapitalFlowWindow(observations, 5)
	out.Inflow10D = sumEastmoneyCapitalFlowWindow(observations, 10)
	if out.MainNetInflow == nil {
		out.QualityReasons = append(out.QualityReasons, "latest_main_net_inflow_missing_or_invalid")
		addEastmoneyCapitalFlowWarning(ctx, 0, "main_net_inflow", "f52", "missing_or_invalid_amount", "finite monetary amount", "missing_or_invalid", "latest Eastmoney capital-flow observation has no usable monetary amount")
	}
	if out.Inflow5D == nil {
		out.QualityReasons = append(out.QualityReasons, "inflow_5d_requires_5_complete_observations")
		addEastmoneyCapitalFlowWarning(ctx, -1, "inflow_5d", "f51/f52", "incomplete_window", "5 consecutive complete monetary observations", "incomplete", "Eastmoney five-day inflow aggregate is unavailable because the observation window is incomplete")
	}
	if out.Inflow10D == nil {
		out.QualityReasons = append(out.QualityReasons, "inflow_10d_requires_10_complete_observations")
		addEastmoneyCapitalFlowWarning(ctx, -1, "inflow_10d", "f51/f52", "incomplete_window", "10 consecutive complete monetary observations", "incomplete", "Eastmoney ten-day inflow aggregate is unavailable because the observation window is incomplete")
	}
	return out, nil
}

func sumEastmoneyCapitalFlowWindow(observations []eastmoneyCapitalFlowObservation, size int) *float64 {
	if len(observations) < size {
		return nil
	}
	sum := 0.0
	for _, item := range observations[:size] {
		if item.amount == nil {
			return nil
		}
		sum += *item.amount
		if math.IsNaN(sum) || math.IsInf(sum, 0) {
			return nil
		}
	}
	return &sum
}

func addEastmoneyCapitalFlowResponseIssue(ctx context.Context, field, providerField, code, expected, actualType, message string) {
	report := validation.NewReport(8)
	report.Add(validation.FieldIssue{Stage: validation.StageParse, Field: field, ProviderField: providerField, Code: code, Expected: expected, ActualType: actualType, Severity: validation.SeverityError, Message: message})
	validation.AddContextReport(ctx, report)
}

func addEastmoneyCapitalFlowParseIssue(ctx context.Context, rowIndex int, field, providerField, code, expected, actualType, preview, message string) {
	report := validation.NewReport(8)
	issue := validation.FieldIssue{
		Stage: validation.StageParse, Field: field, ProviderField: providerField,
		Code: code, Expected: expected, ActualType: actualType,
		ActualPreview: quoteIssuePreview(preview), Severity: validation.SeverityError, Message: message,
	}
	if rowIndex >= 0 {
		issue.RowIndex = &rowIndex
	}
	report.Add(issue)
	validation.AddContextReport(ctx, report)
}

func addEastmoneyCapitalFlowWarning(ctx context.Context, rowIndex int, field, providerField, code, expected, actualType, message string) {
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
