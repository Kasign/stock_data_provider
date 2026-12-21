package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
)

const tushareSecurityTradingStatusVersion = "tushare-stock-st-namechange-suspend-d-trade-cal-v2"
const tushareSecurityNameSourceVersion = "tushare-namechange-effective-interval-v1"

// FetchSecurityTradingStatus reconstructs date-effective security status using source records.
// It intentionally does not substitute the current stock name for a missing historical name row.
func (p *Tushare) FetchSecurityTradingStatus(ctx context.Context, rawSymbol, rawTradeDate string) (*model.SecurityTradingStatusSnapshot, error) {
	symbol, err := tushareExchangeCode(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !isTushareAShareSymbol(symbol) {
		return nil, fmt.Errorf("Tushare historical security status only supports common A-share equities, got %q", rawSymbol)
	}
	compactDate, err := tushareCompactDate(rawTradeDate)
	if err != nil {
		return nil, err
	}
	tradeDate, err := time.Parse("20060102", compactDate)
	if err != nil {
		return nil, err
	}
	shanghai := providerMarketLocation()
	date := tradeDate.Format("2006-01-02")
	if date > providerNowUTC().In(shanghai).Format("2006-01-02") {
		return nil, errors.New("Tushare security-status trade date must not be in the future")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	listingEvidence, err := p.fetchSecurityListingDate(ctx, symbol)
	if err != nil {
		return nil, fmt.Errorf("historical listing date: %w", err)
	}
	listingDate := listingEvidence.Date
	exchange, err := tushareCalendarExchange(symbol)
	if err != nil {
		return nil, err
	}
	// Tushare trade_cal 不接受 BSE 参数，官方文档说明北交所交易日历参考沪深交易所。
	// 这里仅借用相同的市场交易日历；上市交易日序号仍由下方 BSE 分支保守标记为未知。
	calendarExchange := exchange
	if exchange == "BSE" {
		calendarExchange = "SSE"
	}
	tradingDay, calendarSource, err := p.fetchSecurityTradingDay(ctx, calendarExchange, compactDate)
	if err != nil {
		return nil, fmt.Errorf("trading calendar for %s: %w", date, err)
	}
	// 上市前的交易日不是“上市状态未知”：上市日期本身是可验证事实，
	// 交易日序号为 0。无需再用 namechange/stock_st/suspend_d 推断尚未上市证券的状态。
	if listingDate != "" {
		listingDateValue, parseErr := time.Parse("2006-01-02", listingDate)
		if parseErr != nil || listingDateValue.Format("2006-01-02") != listingDate {
			return nil, fmt.Errorf("Tushare stock_basic returned invalid listing date %q", listingDate)
		}
		if listingDateValue.After(tradeDate) {
			suspension := model.SuspensionStatusUnknown
			if !tradingDay {
				suspension = model.SuspensionStatusNotTradingDay
			}
			return &model.SecurityTradingStatusSnapshot{
				Symbol: symbol, TradeDate: date,
				RiskWarningStatus: model.RiskWarningUnknown, DelistingStatus: model.DelistingStatusUnknown,
				ListingDate: listingDate, ListingDateSource: listingEvidence.Source, ListingDateSourceVersion: listingEvidence.SourceVersion,
				ListingTradingDayNumber: 0, ListingStatusKnown: true,
				IsTradingDay: tradingDay, TradingDayKnown: true, SuspensionStatus: suspension,
				Source: p.Name(), SourceVersion: tushareSecurityTradingStatusVersion, FetchedAt: providerNowUTC(),
				QualityStatus:  model.QualityUnknown,
				QualityReasons: securityListingDateQualityReasons([]string{"security_not_yet_listed_on_requested_date"}, listingEvidence, p.Name()),
			}, nil
		}
	}
	name, nameErr := p.fetchEffectiveSecurityNameWithFallback(ctx, symbol, compactDate)
	suspension, suspensionTiming, suspensionType, suspensionReasons, suspensionSource, suspensionSourceVersion, suspensionErr := p.fetchSuspensionOnDate(ctx, symbol, compactDate, tradingDay)

	result := &model.SecurityTradingStatusSnapshot{
		Symbol:                   symbol,
		TradeDate:                date,
		RiskWarningStatus:        model.RiskWarningUnknown,
		DelistingStatus:          model.DelistingStatusUnknown,
		ListingDate:              listingDate,
		ListingDateSource:        listingEvidence.Source,
		ListingDateSourceVersion: listingEvidence.SourceVersion,
		IsTradingDay:             tradingDay,
		TradingDayKnown:          true,
		SuspensionStatus:         suspension,
		SuspensionSource:         suspensionSource,
		SuspensionSourceVersion:  suspensionSourceVersion,
		SuspensionTiming:         suspensionTiming,
		SuspensionType:           suspensionType,
		Source:                   p.Name(),
		SourceVersion:            tushareSecurityTradingStatusVersion,
		FetchedAt:                providerNowUTC(),
		QualityStatus:            model.QualityDegraded,
		QualityReasons:           securityListingDateQualityReasons([]string{"provider_exact_snapshot_time_not_exposed", "source_business_available_time_unknown"}, listingEvidence, p.Name()),
	}
	appendSecurityTradingStatusQualityDiagnostic(result, "historical_security_name", nameErr)
	appendSecurityTradingStatusQualityDiagnostic(result, "historical_suspension_status", suspensionErr)

	if calendarSource != p.Name() {
		result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "trading_calendar_fallback_source_"+calendarSource)
	}

	historicalRiskStatus := model.RiskWarningUnknown
	historicalNameSuggestsDelisting := false
	if nameErr != nil {
		result.RiskWarningStatus = model.RiskWarningUnknown
		result.QualityStatus = model.QualityUnknown
		result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "historical_security_name_unavailable")
	} else {
		result.SecurityName = name.Name
		result.NameEffectiveFrom = name.StartDate
		result.NameEffectiveTo = name.EndDate
		result.SecurityNameSource = name.Source
		result.SecurityNameSourceVersion = name.SourceVersion
		if name.Source != p.Name() {
			result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "historical_security_name_fallback_source_"+name.Source)
		}
		historicalNameSuggestsDelisting = strings.Contains(name.Name, "退市") || strings.Contains(name.Name, "摘牌")
		historicalRiskStatus = riskWarningStatusFromHistoricalName(name.Name)
		result.DelistingStatus = delistingStatusFromHistoricalName(name.Name)
		if historicalRiskStatus == model.RiskWarningUnknown {
			result.QualityStatus = model.QualityUnknown
			result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "historical_security_name_does_not_prove_risk_warning_status")
		}
	}

	// stock_st 是按交易日提供的风险警示板名单；名称前缀只作为一致性校验，不作为权威状态回退。
	authoritativeRiskStatus := model.RiskWarningUnknown
	var riskStatusSource, riskStatusSourceVersion string
	var riskStatusErr error
	if !tradingDay {
		// stock_st 是交易日名单；无交易日的空响应不能证明该证券属于普通状态。
		riskStatusErr = errors.New("Tushare stock_st 只能确认交易日的风险警示状态")
	} else {
		authoritativeRiskStatus, riskStatusSource, riskStatusSourceVersion, riskStatusErr = p.fetchHistoricalRiskWarningStatusWithFallback(ctx, symbol, compactDate)
	}
	if riskStatusErr != nil {
		result.RiskWarningStatus = model.RiskWarningUnknown
		result.QualityStatus = model.QualityUnknown
		if !tradingDay {
			result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "authoritative_st_list_requires_trading_date")
		} else {
			result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "authoritative_historical_risk_warning_status_unavailable")
		}
	} else if result.DelistingStatus == model.DelistingStatusDelistingRisk ||
		result.DelistingStatus == model.DelistingStatusDelistingPeriod ||
		(historicalNameSuggestsDelisting && authoritativeRiskStatus == model.RiskWarningNormal) {
		// 名称出现退市线索时，空 ST 名单不能证明普通状态；特殊涨跌幅制度仍需独立事件证据。
		result.RiskWarningStatus = model.RiskWarningUnknown
		result.QualityStatus = model.QualityUnknown
		reason := "risk_warning_status_suppressed_for_delisting_price_limit_regime"
		if historicalNameSuggestsDelisting && result.DelistingStatus == model.DelistingStatusUnknown {
			reason = "risk_warning_status_not_assumed_normal_for_possible_delisting_name"
		}
		result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, reason)
	} else if historicalRiskStatus != model.RiskWarningUnknown && historicalRiskStatus != authoritativeRiskStatus {
		result.RiskWarningStatus = model.RiskWarningUnknown
		result.QualityStatus = model.QualityUnknown
		result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "historical_name_and_authoritative_st_list_conflict")
	} else {
		result.RiskWarningStatus = authoritativeRiskStatus
		result.RiskWarningSource = riskStatusSource
		result.RiskWarningSourceVersion = riskStatusSourceVersion
		if riskStatusSource != p.Name() {
			result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "risk_warning_fallback_source_"+riskStatusSource)
		}
	}
	if strings.TrimSpace(listingDate) == "" {
		result.ListingStatusKnown = false
		result.QualityStatus = model.QualityUnknown
		result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "listing_date_missing")
	} else {
		listingDateValue, parseErr := time.Parse("2006-01-02", listingDate)
		if parseErr != nil || listingDateValue.Format("2006-01-02") != listingDate {
			result.ListingStatusKnown = false
			result.QualityStatus = model.QualityUnknown
			result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "listing_date_invalid")
		} else if listingDateValue.After(tradeDate) {
			// 上市日期晚于请求日期时，证券尚未上市；0 是准确的上市交易日序号。
			result.ListingTradingDayNumber = 0
			result.ListingStatusKnown = true
			result.QualityStatus = model.QualityUnknown
			result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "security_not_yet_listed_on_requested_date")
		} else if exchange == "BSE" {
			// Tushare trade_cal documents SSE/SZSE calendars, but does not provide a
			// sufficiently verified BSE listing-session count. Do not approximate it.
			result.ListingStatusKnown = false
			result.QualityStatus = model.QualityUnknown
			result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "listing_trading_day_number_not_verified_for_beijing_exchange")
		} else {
			count, listingCalendarSource, countErr := p.countListingTradingDays(ctx, exchange, listingDateValue, tradeDate)
			if countErr != nil || count < 1 {
				result.ListingStatusKnown = false
				result.QualityStatus = model.QualityUnknown
				result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "listing_trading_day_number_unavailable")
			} else {
				result.ListingTradingDayNumber = count
				result.ListingStatusKnown = true
				if listingCalendarSource != p.Name() {
					result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "listing_calendar_fallback_source_"+listingCalendarSource)
				}
			}
		}
	}
	if suspensionErr != nil {
		result.SuspensionStatus = model.SuspensionStatusUnknown
		result.SuspensionTiming = ""
		result.SuspensionType = ""
		result.QualityStatus = model.QualityUnknown
		result.QualityReasons = appendUniqueSecurityStatusReason(result.QualityReasons, "historical_suspension_status_unavailable")
	} else {
		result.QualityReasons = append(result.QualityReasons, suspensionReasons...)
		if suspension == model.SuspensionStatusUnknown {
			result.QualityStatus = model.QualityUnknown
		}
	}
	result.QualityReasons = dedupeSecurityStatusReasons(result.QualityReasons)
	return result, nil
}

// securityListingDateEvidence 保留上市日期字段自身的来源，允许它与其他交易状态事实来自不同 Provider。
type securityListingDateEvidence struct {
	Date          string
	Source        string
	SourceVersion string
}

func securityListingDateQualityReasons(reasons []string, evidence securityListingDateEvidence, primarySource string) []string {
	out := append([]string(nil), reasons...)
	if evidence.Source != "" && evidence.Source != primarySource {
		out = appendUniqueSecurityStatusReason(out, "listing_date_fallback_source_"+evidence.Source)
	}
	return out
}

// fetchSecurityListingDate 优先使用 Tushare stock_basic；接口不可用或数据无效时，
// 按 Data 注入的 StockBasicProvider 顺序回退。每个后备结果都必须重新核验证券身份和日期。
func (p *Tushare) fetchSecurityListingDate(ctx context.Context, symbol string) (securityListingDateEvidence, error) {
	var primaryErr error
	for _, listStatus := range []string{"L", "D", "P"} {
		table, err := p.fetchCapabilityTable(ctx, "stock_basic", map[string]string{
			"ts_code": symbol, "list_status": listStatus,
		}, "ts_code,list_status,list_date,market")
		if err != nil {
			primaryErr = err
			break
		}
		if len(table.rows) == 0 {
			continue
		}
		if len(table.rows) != 1 {
			primaryErr = fmt.Errorf("Tushare stock_basic 状态 %s 对 %s 返回 %d 行，无法唯一定位证券", listStatus, symbol, len(table.rows))
			break
		}
		row := table.rows[0]
		code, err := table.stringValue(row, "ts_code")
		if err != nil {
			primaryErr = err
			break
		}
		canonical, err := normalize.NormalizeSymbol(code)
		if err != nil || canonical != symbol {
			primaryErr = fmt.Errorf("Tushare stock_basic 返回证券代码不匹配: requested=%s returned=%q", symbol, code)
			break
		}
		returnedStatus, err := table.stringValue(row, "list_status")
		if err != nil {
			primaryErr = err
			break
		}
		if strings.ToUpper(strings.TrimSpace(returnedStatus)) != listStatus {
			primaryErr = fmt.Errorf("Tushare stock_basic 返回状态 %q 与请求状态 %q 不匹配", returnedStatus, listStatus)
			break
		}
		market, err := table.stringValue(row, "market")
		if err != nil {
			primaryErr = err
			break
		}
		switch strings.TrimSpace(market) {
		case "主板", "创业板", "科创板", "北交所":
		default:
			primaryErr = fmt.Errorf("Tushare stock_basic 返回未知或缺失的 A 股市场分类 %q", market)
			break
		}
		if primaryErr != nil {
			break
		}
		listDateRaw, err := table.stringValue(row, "list_date")
		if err != nil {
			primaryErr = err
			break
		}
		if strings.TrimSpace(listDateRaw) == "" {
			primaryErr = fmt.Errorf("Tushare stock_basic 对 %s 未返回上市日期", symbol)
			break
		}
		listDate, err := tushareISODate(listDateRaw)
		if err != nil {
			primaryErr = err
			break
		}
		return securityListingDateEvidence{Date: listDate, Source: p.Name(), SourceVersion: tushareStockBasicVersion}, nil
	}
	if primaryErr == nil {
		primaryErr = fmt.Errorf("Tushare stock_basic 未在 L/D/P 状态目录中找到 %s", symbol)
	}

	failures := []string{"tushare: " + primaryErr.Error()}
	for _, fallback := range p.stockBasicFallbacks {
		if fallback == nil {
			continue
		}
		basic, err := fallback.FetchStockBasic(ctx, symbol)
		if err != nil {
			failures = append(failures, fallback.Name()+": "+err.Error())
			continue
		}
		if basic == nil {
			failures = append(failures, fallback.Name()+": returned empty stock-basic record")
			continue
		}
		canonical, symbolErr := normalize.NormalizeSymbol(basic.Symbol)
		if symbolErr != nil || canonical != symbol {
			failures = append(failures, fallback.Name()+": returned mismatched security identity")
			continue
		}
		if basic.Source != fallback.Name() || strings.TrimSpace(basic.SourceVersion) == "" {
			failures = append(failures, fallback.Name()+": returned missing or mismatched source provenance")
			continue
		}
		if basic.QualityStatus != model.QualityValid && basic.QualityStatus != model.QualityDegraded {
			failures = append(failures, fallback.Name()+": returned unusable quality "+string(basic.QualityStatus))
			continue
		}
		listDate := strings.TrimSpace(basic.IPODate)
		parsed, dateErr := time.Parse("2006-01-02", listDate)
		if dateErr != nil || parsed.Format("2006-01-02") != listDate {
			failures = append(failures, fallback.Name()+": returned invalid or missing IPO date")
			continue
		}
		return securityListingDateEvidence{Date: listDate, Source: basic.Source, SourceVersion: basic.SourceVersion}, nil
	}
	return securityListingDateEvidence{}, fmt.Errorf("all listing-date providers failed: %s", strings.Join(failures, "; "))
}

// fetchHistoricalRiskWarningStatus 用 Tushare stock_st 的指定交易日名单确认 ST 状态。
// 该接口历史数据从 2000-01-01 开始；历史范围外或请求失败时返回错误而不是推断为正常。
func (p *Tushare) fetchHistoricalRiskWarningStatusWithFallback(ctx context.Context, symbol, compactDate string) (model.RiskWarningStatus, string, string, error) {
	status, err := p.fetchHistoricalRiskWarningStatus(ctx, symbol, compactDate)
	if err == nil {
		return status, p.Name(), "tushare-stock-st-v1", nil
	}
	failures := []string{p.Name() + ": " + err.Error()}
	tradeDate, dateErr := time.Parse("20060102", compactDate)
	if dateErr != nil {
		return model.RiskWarningUnknown, "", "", dateErr
	}
	for _, fallback := range p.riskWarningFallbacks {
		if fallback == nil || fallback.Name() == p.Name() {
			continue
		}
		candidate, fallbackErr := fallback.FetchHistoricalRiskWarningStatus(ctx, symbol, tradeDate.Format("2006-01-02"))
		if fallbackErr != nil {
			failures = append(failures, fallback.Name()+": "+fallbackErr.Error())
			continue
		}
		if candidate != model.RiskWarningNormal && candidate != model.RiskWarningApplied {
			failures = append(failures, fallback.Name()+": returned unknown or unsupported risk-warning status")
			continue
		}
		version := strings.TrimSpace(fallback.HistoricalRiskWarningSourceVersion())
		if version == "" {
			failures = append(failures, fallback.Name()+": source version is missing")
			continue
		}
		return candidate, fallback.Name(), version, nil
	}
	return model.RiskWarningUnknown, "", "", fmt.Errorf("all historical risk-warning providers failed: %s", strings.Join(failures, "; "))
}

func (p *Tushare) fetchHistoricalRiskWarningStatus(ctx context.Context, symbol, compactDate string) (model.RiskWarningStatus, error) {
	if compactDate < "20000101" {
		return model.RiskWarningUnknown, errors.New("Tushare stock_st 历史数据从 20000101 开始")
	}
	table, err := p.fetchCapabilityTable(ctx, "stock_st", map[string]string{
		"ts_code": symbol, "trade_date": compactDate,
	}, "ts_code,name,trade_date,type,type_name")
	if err != nil {
		return model.RiskWarningUnknown, err
	}
	// 即使名单为空，也必须确认响应提供了该接口的完整字段结构；不把异常空包当作“非 ST”。
	for _, field := range []string{"ts_code", "name", "trade_date", "type", "type_name"} {
		if _, ok := table.positions[field]; !ok {
			return model.RiskWarningUnknown, fmt.Errorf("Tushare stock_st 空间或记录响应缺少必需字段 %q", field)
		}
	}
	if len(table.rows) == 0 {
		return model.RiskWarningNormal, nil
	}
	if len(table.rows) != 1 {
		return model.RiskWarningUnknown, fmt.Errorf("Tushare stock_st 对 %s/%s 返回重复记录 %d 行", symbol, compactDate, len(table.rows))
	}
	row := table.rows[0]
	code, err := table.stringValue(row, "ts_code")
	if err != nil {
		return model.RiskWarningUnknown, err
	}
	canonical, err := normalize.NormalizeSymbol(code)
	if err != nil || canonical != symbol {
		return model.RiskWarningUnknown, fmt.Errorf("Tushare stock_st 返回证券代码不匹配: requested=%s returned=%q", symbol, code)
	}
	dateRaw, err := table.stringValue(row, "trade_date")
	if err != nil {
		return model.RiskWarningUnknown, err
	}
	rowDate, err := tushareCompactDate(dateRaw)
	if err != nil || rowDate != compactDate {
		return model.RiskWarningUnknown, fmt.Errorf("Tushare stock_st 返回日期不匹配: requested=%s returned=%q", compactDate, dateRaw)
	}
	statusType, err := table.stringValue(row, "type")
	if err != nil {
		return model.RiskWarningUnknown, err
	}
	if !strings.EqualFold(strings.TrimSpace(statusType), "ST") {
		return model.RiskWarningUnknown, fmt.Errorf("Tushare stock_st 返回未知类型 %q", statusType)
	}
	return model.RiskWarningApplied, nil
}

type effectiveTushareSecurityName struct {
	Name          string
	StartDate     string
	EndDate       string
	Source        string
	SourceVersion string
}

func (p *Tushare) fetchEffectiveSecurityNameWithFallback(ctx context.Context, symbol, compactDate string) (effectiveTushareSecurityName, error) {
	name, primaryErr := p.fetchEffectiveSecurityName(ctx, symbol, compactDate)
	if primaryErr == nil {
		name.Source = p.Name()
		name.SourceVersion = tushareSecurityNameSourceVersion
		return name, nil
	}
	failures := []string{fmt.Sprintf("%s: %v", p.Name(), primaryErr)}
	for _, fallback := range p.securityNameFallbacks {
		if fallback == nil || fallback.Name() == "" || fallback.Name() == p.Name() {
			continue
		}
		fallbackName, err := fallback.FetchHistoricalSecurityName(ctx, symbol, compactDate[:4]+"-"+compactDate[4:6]+"-"+compactDate[6:])
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", fallback.Name(), err))
			continue
		}
		fallbackName = strings.TrimSpace(fallbackName)
		version := strings.TrimSpace(fallback.HistoricalSecurityNameSourceVersion())
		if fallbackName == "" || version == "" {
			failures = append(failures, fmt.Sprintf("%s: returned empty name or source version", fallback.Name()))
			continue
		}
		return effectiveTushareSecurityName{
			Name: fallbackName, Source: fallback.Name(), SourceVersion: version,
		}, nil
	}
	return effectiveTushareSecurityName{}, fmt.Errorf("all historical security-name providers failed: %s", strings.Join(failures, "; "))
}

func (p *Tushare) fetchEffectiveSecurityName(ctx context.Context, symbol, compactDate string) (effectiveTushareSecurityName, error) {
	table, err := p.fetchCapabilityTable(ctx, "namechange", map[string]string{"ts_code": symbol},
		"ts_code,name,start_date,end_date,ann_date,change_reason")
	if err != nil {
		return effectiveTushareSecurityName{}, err
	}
	if len(table.rows) == 0 {
		return effectiveTushareSecurityName{}, errors.New("Tushare namechange returned no historical name rows")
	}
	var selected *effectiveTushareSecurityName
	for index, row := range table.rows {
		code, err := table.stringValue(row, "ts_code")
		if err != nil {
			return effectiveTushareSecurityName{}, err
		}
		canonical, err := normalize.NormalizeSymbol(code)
		if err != nil || canonical != symbol {
			return effectiveTushareSecurityName{}, fmt.Errorf("Tushare namechange row %d returned a different or invalid symbol %q", index, code)
		}
		name, err := table.stringValue(row, "name")
		if err != nil {
			return effectiveTushareSecurityName{}, err
		}
		if strings.TrimSpace(name) == "" {
			return effectiveTushareSecurityName{}, fmt.Errorf("Tushare namechange row %d has an empty name", index)
		}
		startRaw, err := table.stringValue(row, "start_date")
		if err != nil {
			return effectiveTushareSecurityName{}, err
		}
		startDate, err := tushareISODate(startRaw)
		if err != nil {
			return effectiveTushareSecurityName{}, fmt.Errorf("Tushare namechange row %d has invalid start_date: %w", index, err)
		}
		endRaw, err := table.stringValue(row, "end_date")
		if err != nil {
			return effectiveTushareSecurityName{}, err
		}
		endDate := ""
		if strings.TrimSpace(endRaw) != "" {
			endDate, err = tushareISODate(endRaw)
			if err != nil {
				return effectiveTushareSecurityName{}, fmt.Errorf("Tushare namechange row %d has invalid end_date: %w", index, err)
			}
			if endDate < startDate {
				return effectiveTushareSecurityName{}, fmt.Errorf("Tushare namechange row %d ends before it starts", index)
			}
		}
		if startDate > compactDate || (endDate != "" && endDate < compactDate) {
			continue
		}
		candidate := &effectiveTushareSecurityName{Name: strings.TrimSpace(name), StartDate: startDate, EndDate: endDate}
		if selected != nil {
			return effectiveTushareSecurityName{}, fmt.Errorf("Tushare namechange has overlapping names effective on %s for %s", compactDate, symbol)
		}
		selected = candidate
	}
	if selected == nil {
		return effectiveTushareSecurityName{}, fmt.Errorf("Tushare namechange has no name effective on %s for %s", compactDate, symbol)
	}
	return *selected, nil
}

func riskWarningStatusFromHistoricalName(name string) model.RiskWarningStatus {
	normalized := strings.ToUpper(strings.TrimSpace(name))
	for _, prefix := range []string{"*ST", "S*ST", "SST", "ST"} {
		if strings.HasPrefix(normalized, prefix) {
			return model.RiskWarningApplied
		}
	}
	// Delisting-period names follow a separate price-limit regime; do not mistake them for normal stocks.
	if normalized == "" || strings.HasPrefix(normalized, "PT") ||
		strings.Contains(normalized, "退市") || strings.Contains(normalized, "摘牌") {
		return model.RiskWarningUnknown
	}
	return model.RiskWarningNormal
}

func delistingStatusFromHistoricalName(name string) model.DelistingStatus {
	// 历史名称（包括“退市整理”等字样）不是交易所事件记录，不能单独作为涨跌幅规则输入。
	// 在接入可核验的退市/重新上市/退市整理事件源前，统一返回 unknown，避免把名称线索当成确定状态。
	_ = name
	return model.DelistingStatusUnknown
}

func (p *Tushare) fetchSecurityTradingDay(ctx context.Context, exchange, compactDate string) (bool, string, error) {
	flags, source, err := p.fetchTradingCalendarFlags(ctx, exchange, compactDate, compactDate)
	if err != nil {
		return false, "", err
	}
	flag, ok := flags[compactDate]
	if !ok {
		return false, "", fmt.Errorf("calendar is missing requested date %s", compactDate)
	}
	return flag, source, nil
}

func (p *Tushare) countListingTradingDays(ctx context.Context, exchange string, listingDate, tradeDate time.Time) (int, string, error) {
	if listingDate.After(tradeDate) {
		return 0, "", errors.New("listing date is after requested trade date")
	}
	const chunkDays = 3500
	count := 0
	source := p.Name()
	for start := listingDate; !start.After(tradeDate); {
		end := start.AddDate(0, 0, chunkDays-1)
		if end.After(tradeDate) {
			end = tradeDate
		}
		flags, chunkSource, err := p.fetchTradingCalendarFlags(ctx, exchange, start.Format("20060102"), end.Format("20060102"))
		if err != nil {
			return 0, "", err
		}
		if chunkSource != p.Name() {
			source = chunkSource
		}
		for _, isTradingDay := range flags {
			if isTradingDay {
				count++
			}
		}
		start = end.AddDate(0, 0, 1)
	}
	return count, source, nil
}

func tushareCalendarExchange(symbol string) (string, error) {
	parts := strings.Split(symbol, ".")
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid canonical A-share symbol %q", symbol)
	}
	switch parts[1] {
	case "SH":
		return "SSE", nil
	case "SZ":
		return "SZSE", nil
	case "BJ":
		return "BSE", nil
	default:
		return "", fmt.Errorf("unsupported exchange for calendar query: %s", symbol)
	}
}

func suspensionStatusFromTushareRows(tradingDay bool, rows []struct {
	status string
	timing string
}) (model.SuspensionStatus, string, string, error) {
	if !tradingDay {
		if len(rows) > 0 {
			return model.SuspensionStatusUnknown, "", "", errors.New("Tushare returned suspension records for a non-trading date")
		}
		return model.SuspensionStatusNotTradingDay, "", "", nil
	}
	if len(rows) == 0 {
		return model.SuspensionStatusNoEvent, "", "", nil
	}
	seenS, seenR := false, false
	timings := []string{}
	for _, row := range rows {
		switch strings.TrimSpace(row.status) {
		case "S":
			seenS = true
		case "R":
			seenR = true
		default:
			return model.SuspensionStatusUnknown, "", "", fmt.Errorf("invalid Tushare suspend_type %q", row.status)
		}
		timing := strings.TrimSpace(row.timing)
		if timing != "" {
			timings = append(timings, timing)
		}
	}
	if seenS && seenR {
		if len(timings) > 0 {
			return model.SuspensionStatusIntraday, strings.Join(dedupeSecurityStatusReasons(timings), ","), "S,R", nil
		}
		return model.SuspensionStatusUnknown, "", "S,R", errors.New("conflicting all-day suspension and resumption records")
	}
	if seenS && len(timings) > 0 {
		return model.SuspensionStatusIntraday, strings.Join(dedupeSecurityStatusReasons(timings), ","), "S", nil
	}
	if seenS {
		return model.SuspensionStatusSuspended, "", "S", nil
	}
	if seenR {
		return model.SuspensionStatusResumed, strings.Join(dedupeSecurityStatusReasons(timings), ","), "R", nil
	}
	return model.SuspensionStatusUnknown, "", "", errors.New("Tushare suspend_d rows did not describe a known state")
}

func (p *Tushare) fetchSuspensionOnDate(ctx context.Context, symbol, compactDate string, tradingDay bool) (model.SuspensionStatus, string, string, []string, string, string, error) {
	if !tradingDay {
		return model.SuspensionStatusNotTradingDay, "", "", nil, p.Name(), "tushare-trade-cal-v1", nil
	}
	table, primaryErr := p.fetchCapabilityTable(ctx, "suspend_d", map[string]string{
		"ts_code": symbol, "trade_date": compactDate,
	}, "ts_code,trade_date,suspend_timing,suspend_type")
	if primaryErr == nil {
		for _, field := range []string{"ts_code", "trade_date", "suspend_timing", "suspend_type"} {
			if _, ok := table.positions[field]; !ok {
				primaryErr = fmt.Errorf("Tushare suspend_d response is missing required field %q", field)
				break
			}
		}
	}
	if primaryErr == nil {
		rows := make([]struct {
			status string
			timing string
		}, 0, len(table.rows))
		for index, row := range table.rows {
			code, err := table.stringValue(row, "ts_code")
			if err != nil {
				primaryErr = err
				break
			}
			canonical, err := normalize.NormalizeSymbol(code)
			if err != nil || canonical != symbol {
				primaryErr = fmt.Errorf("Tushare suspend_d row %d has a mismatched symbol %q", index, code)
				break
			}
			dateRaw, err := table.stringValue(row, "trade_date")
			if err != nil {
				primaryErr = err
				break
			}
			date, err := tushareCompactDate(dateRaw)
			if err != nil || date != compactDate {
				primaryErr = fmt.Errorf("Tushare suspend_d row %d has a mismatched date %q", index, dateRaw)
				break
			}
			status, err := table.stringValue(row, "suspend_type")
			if err != nil {
				primaryErr = err
				break
			}
			timing, err := table.stringValue(row, "suspend_timing")
			if err != nil {
				primaryErr = err
				break
			}
			rows = append(rows, struct {
				status string
				timing string
			}{status: status, timing: timing})
		}
		if primaryErr == nil {
			status, timing, suspendType, stateErr := suspensionStatusFromTushareRows(true, rows)
			if stateErr == nil {
				return status, timing, suspendType, nil, p.Name(), "tushare-suspend-d-v1", nil
			}
			primaryErr = stateErr
		}
	}
	failures := []string{p.Name() + ": " + primaryErr.Error()}
	for _, fallback := range p.suspensionFallbacks {
		if fallback == nil || fallback.Name() == "" || fallback.Name() == p.Name() {
			continue
		}
		candidate, fallbackErr := fallback.FetchHistoricalSuspension(ctx, symbol, compactDate[:4]+"-"+compactDate[4:6]+"-"+compactDate[6:])
		if fallbackErr != nil {
			failures = append(failures, fallback.Name()+": "+fallbackErr.Error())
			continue
		}
		if candidate != model.SuspensionStatusSuspended {
			failures = append(failures, fallback.Name()+": returned non-conclusive suspension status "+string(candidate))
			continue
		}
		version := strings.TrimSpace(fallback.HistoricalSuspensionSourceVersion())
		if version == "" {
			failures = append(failures, fallback.Name()+": source version is missing")
			continue
		}
		return candidate, "", "S", []string{"suspension_fallback_source_" + fallback.Name()}, fallback.Name(), version, nil
	}
	return model.SuspensionStatusUnknown, "", "", []string{"suspension_state_not_proven_by_provider_response"},
		"", "", fmt.Errorf("all historical suspension providers failed: %s", strings.Join(failures, "; "))
}

func appendUniqueSecurityStatusReason(reasons []string, reason string) []string {
	for _, existing := range reasons {
		if existing == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}

func dedupeSecurityStatusReasons(reasons []string) []string {
	out := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		out = appendUniqueSecurityStatusReason(out, reason)
	}
	return out
}

var (
	securityStatusDiagnosticURLPattern    = regexp.MustCompile(`(?i)https?://[^\s"'<>]+`)
	securityStatusDiagnosticSecretPattern = regexp.MustCompile(`(?i)["']?(token|access_token|api[_-]?key|authorization|secret|password)["']?\s*[:=]\s*("[^"]*"|'[^']*'|(bearer\s+)?[^\s,;}&]+)`)
)

const maxSecurityStatusDiagnosticRunes = 512

// appendSecurityTradingStatusQualityDiagnostic stores a bounded explanation only.
// It never changes quality status/reasons and never turns a diagnostic into evidence.
func appendSecurityTradingStatusQualityDiagnostic(snapshot *model.SecurityTradingStatusSnapshot, fact string, err error) {
	if snapshot == nil || err == nil {
		return
	}
	detail := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, err.Error())
	detail = securityStatusDiagnosticURLPattern.ReplaceAllString(detail, "[url]")
	detail = securityStatusDiagnosticSecretPattern.ReplaceAllString(detail, "$1=[redacted]")
	detail = strings.Join(strings.Fields(detail), " ")
	if detail == "" {
		detail = "provider request failed without a diagnostic message"
	}
	if runes := []rune(detail); len(runes) > maxSecurityStatusDiagnosticRunes {
		detail = string(runes[:maxSecurityStatusDiagnosticRunes-3]) + "..."
	}
	snapshot.QualityDiagnostics = append(snapshot.QualityDiagnostics, model.SecurityTradingStatusQualityDiagnostic{
		Fact: fact, Detail: detail,
	})
}
