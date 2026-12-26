package stage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/quant/backtest"
)

const (
	DailyBacktestStageCode     = "quant.backtest"
	DailyBacktestOutputType    = "quant.daily_backtest"
	DailyBacktestSchemaVersion = "1.0.0"
)

var dailyBacktestDecimalPattern = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)

// DailyBacktestSource 保留回测输入的行情来源证据。
type DailyBacktestSource struct {
	SourceRef                string  `json:"source_ref"`
	SourceVersion            *string `json:"source_version,omitempty"`
	ProviderInterfaceVersion string  `json:"provider_interface_version"`
}

// DailyBacktestCoverage 保存回测输入的覆盖证据。
type DailyBacktestCoverage struct {
	CalendarQualityStatus string   `json:"calendar_quality_status"`
	ExpectedTradingDays   int      `json:"expected_trading_days"`
	RequestedLimit        int      `json:"requested_limit"`
	MinimumRequiredBars   int      `json:"minimum_required_bars"`
	CoverageBasis         string   `json:"coverage_basis"`
	CoverageSufficient    bool     `json:"coverage_sufficient"`
	Warnings              []string `json:"warnings"`
}

// DailyBacktestExcludedBar 记录未进入回测的日线及排除原因。
type DailyBacktestExcludedBar struct {
	TradeDate string `json:"trade_date,omitempty"`
	SourceRef string `json:"source_ref,omitempty"`
	Reason    string `json:"reason"`
}

// DailyBacktestOutput 是一次完整日线模拟的持久化结果，不把快照输入误报成 Quant Result。
type DailyBacktestOutput struct {
	SchemaVersion       string                     `json:"schema_version"`
	RunRef              string                     `json:"run_ref"`
	StrategyRef         string                     `json:"strategy_ref"`
	StrategyVersion     uint64                     `json:"strategy_version"`
	Symbol              string                     `json:"symbol"`
	StartDate           string                     `json:"start_date"`
	EndDate             string                     `json:"end_date"`
	SystemAsOf          string                     `json:"system_as_of"`
	SnapshotRef         string                     `json:"snapshot_ref"`
	ManifestFingerprint string                     `json:"manifest_fingerprint"`
	PayloadFingerprint  string                     `json:"payload_fingerprint"`
	Sources             []DailyBacktestSource      `json:"sources"`
	AdjustmentBasis     string                     `json:"adjustment_basis"`
	QualityStatus       string                     `json:"quality_status"`
	CoverageEvidence    DailyBacktestCoverage      `json:"coverage_evidence"`
	ExcludedBars        []DailyBacktestExcludedBar `json:"excluded_bars"`
	Warnings            []string                   `json:"warnings"`
	Config              backtest.Config            `json:"config"`
	Result              backtest.Result            `json:"result"`
}

// ValidateDailyBacktestOutputJSON 校验回测输出身份、输入指纹和模拟账本的基本一致性。
func ValidateDailyBacktestOutputJSON(raw json.RawMessage) error {
	if len(raw) == 0 || !json.Valid(raw) {
		return errors.New("daily backtest output must be valid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var output DailyBacktestOutput
	if err := decoder.Decode(&output); err != nil {
		return fmt.Errorf("decode daily backtest output: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("daily backtest output contains trailing JSON")
	}
	if output.SchemaVersion != DailyBacktestSchemaVersion ||
		strings.TrimSpace(output.RunRef) == "" || strings.TrimSpace(output.StrategyRef) == "" ||
		output.StrategyVersion == 0 || !validDailyBacktestSymbol(output.Symbol) ||
		!validDailyBacktestDate(output.StartDate) || !validDailyBacktestDate(output.EndDate) ||
		output.StartDate > output.EndDate || !validDailyBacktestUTC(output.SystemAsOf) ||
		strings.TrimSpace(output.SnapshotRef) == "" ||
		strings.TrimSpace(output.ManifestFingerprint) == "" ||
		strings.TrimSpace(output.PayloadFingerprint) == "" ||
		output.AdjustmentBasis != "none" ||
		(output.QualityStatus != "valid" && output.QualityStatus != "degraded") ||
		(output.QualityStatus == "valid" && (!output.CoverageEvidence.CoverageSufficient || len(output.ExcludedBars) > 0)) ||
		output.Sources == nil || len(output.Sources) == 0 || output.ExcludedBars == nil || output.Warnings == nil || output.CoverageEvidence.Warnings == nil ||
		strings.TrimSpace(output.CoverageEvidence.CoverageBasis) == "" {
		return errors.New("daily backtest output identity or input evidence is invalid")
	}
	for _, source := range output.Sources {
		if strings.TrimSpace(source.SourceRef) == "" {
			return errors.New("daily backtest source provenance is invalid")
		}
	}
	if len(output.Result.Daily) == 0 || output.Result.Trades == nil ||
		output.Result.DecisionOutcomes == nil || output.Result.Limitations == nil ||
		output.Result.ExecutionModel != "next_available_trading_day_open_plus_slippage" ||
		output.Result.AdjustmentBasis != "none_raw_price_return" {
		return errors.New("daily backtest ledger is incomplete")
	}
	previousDate := ""
	for _, point := range output.Result.Daily {
		if !validDailyBacktestDate(point.TradeDate) || point.TradeDate <= previousDate ||
			!dailyBacktestDecimalPattern.MatchString(point.Cash) ||
			!dailyBacktestDecimalPattern.MatchString(point.Close) ||
			!dailyBacktestDecimalPattern.MatchString(point.MarketValue) ||
			!dailyBacktestDecimalPattern.MatchString(point.Equity) {
			return errors.New("daily backtest equity ledger is invalid")
		}
		previousDate = point.TradeDate
	}
	if output.Result.Daily[0].TradeDate < output.StartDate ||
		output.Result.Daily[len(output.Result.Daily)-1].TradeDate > output.EndDate {
		return errors.New("daily backtest ledger exceeds the requested date range")
	}
	if err := validateDailyBacktestLedger(output.Config, output.Result); err != nil {
		return fmt.Errorf("daily backtest ledger reconciliation failed: %w", err)
	}
	return nil
}

// validateDailyBacktestLedger 复算每日现金、持仓市值和权益，并核对最终汇总，防止持久化账本互相矛盾。
func validateDailyBacktestLedger(config backtest.Config, result backtest.Result) error {
	initialCash, ok := parseDailyBacktestDecimal(config.InitialCash)
	if !ok || initialCash.Sign() <= 0 || !validDailyBacktestMoney(config.InitialCash) {
		return errors.New("initial cash is invalid")
	}
	resultInitialCash, ok := parseDailyBacktestDecimal(result.InitialCash)
	if !ok || !validDailyBacktestMoney(result.InitialCash) || resultInitialCash.Cmp(roundDailyBacktestMoney(initialCash)) != 0 {
		return errors.New("initial cash does not match the simulation config")
	}
	if result.FinalPosition < 0 || !validDailyBacktestMoney(result.FinalCash) ||
		!validDailyBacktestMoney(result.FinalEquity) || !validDailyBacktestMoney(result.RealizedNetPnL) {
		return errors.New("final ledger values are invalid")
	}
	for _, point := range result.Daily {
		cash, cashOK := parseDailyBacktestDecimal(point.Cash)
		closePrice, closeOK := parseDailyBacktestDecimal(point.Close)
		marketValue, marketOK := parseDailyBacktestDecimal(point.MarketValue)
		equity, equityOK := parseDailyBacktestDecimal(point.Equity)
		if !cashOK || !closeOK || !marketOK || !equityOK || !validDailyBacktestMoney(point.Cash) ||
			!validDailyBacktestMoney(point.MarketValue) || !validDailyBacktestMoney(point.Equity) ||
			cash.Sign() < 0 || closePrice.Sign() <= 0 || marketValue.Sign() < 0 || equity.Sign() < 0 || point.Position < 0 {
			return fmt.Errorf("invalid daily values on %s", point.TradeDate)
		}
		expectedMarketValue := roundDailyBacktestMoney(new(big.Rat).Mul(closePrice, new(big.Rat).SetInt64(point.Position)))
		expectedEquity := roundDailyBacktestMoney(new(big.Rat).Add(cash, new(big.Rat).Mul(closePrice, new(big.Rat).SetInt64(point.Position))))
		if marketValue.Cmp(expectedMarketValue) != 0 || equity.Cmp(expectedEquity) != 0 {
			return fmt.Errorf("cash, position, market value and equity do not reconcile on %s", point.TradeDate)
		}
	}
	last := result.Daily[len(result.Daily)-1]
	finalCash, _ := parseDailyBacktestDecimal(result.FinalCash)
	finalEquity, _ := parseDailyBacktestDecimal(result.FinalEquity)
	lastCash, _ := parseDailyBacktestDecimal(last.Cash)
	lastEquity, _ := parseDailyBacktestDecimal(last.Equity)
	if finalCash.Cmp(lastCash) != 0 || result.FinalPosition != last.Position || finalEquity.Cmp(lastEquity) != 0 {
		return errors.New("final cash, position or equity does not match the last daily ledger row")
	}
	if err := validateDailyBacktestTrades(config, result); err != nil {
		return err
	}
	return nil
}

// validateDailyBacktestTrades 从初始资金开始逐笔复算成交后的现金和持仓，并核对已实现净损益。
func validateDailyBacktestTrades(config backtest.Config, result backtest.Result) error {
	cash, _ := parseDailyBacktestDecimal(config.InitialCash)
	buyFeeRate, buyRateOK := parseDailyBacktestDecimal(config.BuyFeeRate)
	sellFeeRate, sellRateOK := parseDailyBacktestDecimal(config.SellFeeRate)
	sellTaxRate, taxRateOK := parseDailyBacktestDecimal(config.SellTaxRate)
	slippageRate, slippageOK := parseDailyBacktestDecimal(config.SlippageRate)
	minimumFee, minimumFeeOK := parseDailyBacktestDecimal(config.MinimumFee)
	if config.TradeUnit <= 0 || !buyRateOK || !sellRateOK || !taxRateOK || !slippageOK || !minimumFeeOK ||
		buyFeeRate.Sign() < 0 || sellFeeRate.Sign() < 0 || sellTaxRate.Sign() < 0 ||
		slippageRate.Sign() < 0 || slippageRate.Cmp(big.NewRat(1, 1)) >= 0 ||
		minimumFee.Sign() < 0 || !validDailyBacktestMoney(config.MinimumFee) {
		return errors.New("trade cost configuration is invalid")
	}
	position := int64(0)
	var costBasis *big.Rat
	realized := new(big.Rat)
	previousTradeDate := ""
	dailyByDate := make(map[string]backtest.DailyPoint, len(result.Daily))
	for _, point := range result.Daily {
		dailyByDate[point.TradeDate] = point
	}
	for _, trade := range result.Trades {
		if !validDailyBacktestDate(trade.DecisionDate) || !validDailyBacktestDate(trade.TradeDate) ||
			trade.DecisionDate >= trade.TradeDate || trade.TradeDate <= previousTradeDate ||
			trade.Quantity <= 0 || !trade.Simulated {
			return errors.New("trade identity, order or simulated marker is invalid")
		}
		open, openOK := parseDailyBacktestDecimal(trade.ReferenceOpen)
		price, priceOK := parseDailyBacktestDecimal(trade.ExecutionPrice)
		notional, notionalOK := parseDailyBacktestDecimal(trade.Notional)
		commission, commissionOK := parseDailyBacktestDecimal(trade.Commission)
		tax, taxOK := parseDailyBacktestDecimal(trade.Tax)
		cashAfter, cashAfterOK := parseDailyBacktestDecimal(trade.CashAfter)
		if !openOK || !priceOK || !notionalOK || !commissionOK || !taxOK || !cashAfterOK ||
			open.Sign() <= 0 || price.Sign() <= 0 || notional.Sign() <= 0 ||
			!validDailyBacktestMoney(trade.Notional) || !validDailyBacktestMoney(trade.Commission) ||
			!validDailyBacktestMoney(trade.Tax) || !validDailyBacktestMoney(trade.CashAfter) ||
			commission.Sign() < 0 || tax.Sign() < 0 {
			return fmt.Errorf("trade amounts are invalid on %s", trade.TradeDate)
		}
		expectedNotional := roundDailyBacktestMoney(new(big.Rat).Mul(price, new(big.Rat).SetInt64(trade.Quantity)))
		if notional.Cmp(expectedNotional) != 0 || trade.Quantity%config.TradeUnit != 0 {
			return fmt.Errorf("trade notional or quantity does not match execution on %s", trade.TradeDate)
		}
		switch trade.Side {
		case "buy":
			expectedPrice := new(big.Rat).Mul(open, new(big.Rat).Add(big.NewRat(1, 1), slippageRate))
			expectedCommission := roundDailyBacktestMoney(new(big.Rat).Mul(notional, buyFeeRate))
			if expectedCommission.Cmp(minimumFee) < 0 {
				expectedCommission = new(big.Rat).Set(minimumFee)
			}
			if price.Cmp(expectedPrice) != 0 || commission.Cmp(expectedCommission) != 0 ||
				position != 0 || trade.PositionAfter != trade.Quantity || tax.Sign() != 0 {
				return fmt.Errorf("buy execution price, costs or position transition is invalid on %s", trade.TradeDate)
			}
			cash.Sub(cash, new(big.Rat).Add(notional, commission))
			costBasis = new(big.Rat).Add(notional, commission)
			position = trade.Quantity
		case "sell":
			expectedPrice := new(big.Rat).Mul(open, new(big.Rat).Sub(big.NewRat(1, 1), slippageRate))
			expectedCommission := roundDailyBacktestMoney(new(big.Rat).Mul(notional, sellFeeRate))
			if expectedCommission.Cmp(minimumFee) < 0 {
				expectedCommission = new(big.Rat).Set(minimumFee)
			}
			expectedTax := roundDailyBacktestMoney(new(big.Rat).Mul(notional, sellTaxRate))
			if price.Cmp(expectedPrice) != 0 || commission.Cmp(expectedCommission) != 0 || tax.Cmp(expectedTax) != 0 ||
				position <= 0 || trade.Quantity != position || trade.PositionAfter != 0 || costBasis == nil {
				return fmt.Errorf("sell execution price, costs or position transition is invalid on %s", trade.TradeDate)
			}
			proceeds := new(big.Rat).Sub(notional, new(big.Rat).Add(commission, tax))
			cash.Add(cash, proceeds)
			realized.Add(realized, new(big.Rat).Sub(proceeds, costBasis))
			position = 0
			costBasis = nil
		default:
			return fmt.Errorf("unknown trade side on %s", trade.TradeDate)
		}
		if cash.Sign() < 0 || cash.Cmp(cashAfter) != 0 {
			return fmt.Errorf("trade cash does not reconcile on %s", trade.TradeDate)
		}
		point, exists := dailyByDate[trade.TradeDate]
		if !exists || point.Position != trade.PositionAfter || point.Cash != trade.CashAfter {
			return fmt.Errorf("trade does not reconcile with daily ledger on %s", trade.TradeDate)
		}
		previousTradeDate = trade.TradeDate
	}
	finalCash, _ := parseDailyBacktestDecimal(result.FinalCash)
	if cash.Cmp(finalCash) != 0 || position != result.FinalPosition {
		return errors.New("trade ledger does not reconcile with final cash or position")
	}
	realizedValue, _ := parseDailyBacktestDecimal(result.RealizedNetPnL)
	if roundDailyBacktestMoney(realized).Cmp(realizedValue) != 0 {
		return errors.New("realized net PnL does not reconcile with completed trades")
	}
	return nil
}

func validDailyBacktestMoney(value string) bool {
	parsed, ok := parseDailyBacktestDecimal(value)
	return ok && new(big.Rat).Mul(parsed, big.NewRat(100, 1)).Denom().Cmp(big.NewInt(1)) == 0
}

func parseDailyBacktestDecimal(value string) (*big.Rat, bool) {
	if !dailyBacktestDecimalPattern.MatchString(value) {
		return nil, false
	}
	parsed, ok := new(big.Rat).SetString(value)
	return parsed, ok
}

// 金额统一按分四舍五入；这里复用引擎相同的精确有理数口径，不经过 float64。
func roundDailyBacktestMoney(value *big.Rat) *big.Rat {
	scaled := new(big.Rat).Mul(value, big.NewRat(100, 1))
	quotient, remainder := new(big.Int).QuoRem(scaled.Num(), scaled.Denom(), new(big.Int))
	if new(big.Int).Mul(new(big.Int).Abs(remainder), big.NewInt(2)).Cmp(scaled.Denom()) >= 0 {
		if scaled.Sign() >= 0 {
			quotient.Add(quotient, big.NewInt(1))
		} else {
			quotient.Sub(quotient, big.NewInt(1))
		}
	}
	return new(big.Rat).SetFrac(quotient, big.NewInt(100))
}

func validDailyBacktestDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validDailyBacktestUTC(value string) bool {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	return err == nil && strings.HasSuffix(value, "Z") && parsed.UTC().Format(time.RFC3339Nano) == value
}

func validDailyBacktestSymbol(value string) bool {
	if len(value) != 9 || value[6] != '.' {
		return false
	}
	for _, digit := range value[:6] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	suffix := value[7:]
	return suffix == "SH" || suffix == "SZ" || suffix == "BJ"
}
