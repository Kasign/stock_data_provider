package backtest

import (
	"errors"
	"fmt"
	"math/big"
)

// ValidateResultLedger 在回测领域内复算资金、持仓、成交费用和权益，
// 让引擎生产与 Stage 持久化读取共用同一套金额精度和舍入口径。
func ValidateResultLedger(config Config, result Result) error {
	cfg, err := parseConfig(config)
	if err != nil {
		return fmt.Errorf("invalid simulation config: %w", err)
	}
	if len(result.Daily) == 0 || result.Trades == nil || result.DecisionOutcomes == nil ||
		result.Limitations == nil || result.FinalPosition < 0 {
		return errors.New("backtest result ledger is incomplete")
	}
	resultInitialCash, err := decimal(result.InitialCash)
	if err != nil || resultInitialCash.Cmp(roundMoney(cfg.initialCash)) != 0 {
		return errors.New("result initial cash does not match simulation config")
	}
	finalCash, err := decimal(result.FinalCash)
	if err != nil || !isCentAmount(finalCash) {
		return errors.New("final cash is invalid")
	}
	finalEquity, err := decimal(result.FinalEquity)
	if err != nil || !isCentAmount(finalEquity) {
		return errors.New("final equity is invalid")
	}
	realizedPnL, err := decimal(result.RealizedNetPnL)
	if err != nil || !isCentAmount(realizedPnL) {
		return errors.New("realized net PnL is invalid")
	}

	dailyByDate := make(map[string]DailyPoint, len(result.Daily))
	nextTradingDate := make(map[string]string, len(result.Daily)-1)
	previousDate := ""
	for index, point := range result.Daily {
		if !validDate(point.TradeDate) || point.TradeDate <= previousDate || point.Position < 0 {
			return errors.New("daily ledger dates or positions are invalid")
		}
		cash, cashErr := decimal(point.Cash)
		closePrice, closeErr := decimal(point.Close)
		marketValue, marketErr := decimal(point.MarketValue)
		equity, equityErr := decimal(point.Equity)
		if cashErr != nil || closeErr != nil || marketErr != nil || equityErr != nil ||
			!isCentAmount(cash) || !isCentAmount(marketValue) || !isCentAmount(equity) ||
			cash.Sign() < 0 || closePrice.Sign() <= 0 || marketValue.Sign() < 0 || equity.Sign() < 0 {
			return fmt.Errorf("daily values are invalid on %s", point.TradeDate)
		}
		expectedMarketValue := roundMoney(new(big.Rat).Mul(closePrice, new(big.Rat).SetInt64(point.Position)))
		expectedEquity := roundMoney(new(big.Rat).Add(cash, new(big.Rat).Mul(closePrice, new(big.Rat).SetInt64(point.Position))))
		if marketValue.Cmp(expectedMarketValue) != 0 || equity.Cmp(expectedEquity) != 0 {
			return fmt.Errorf("cash, position, market value and equity do not reconcile on %s", point.TradeDate)
		}
		dailyByDate[point.TradeDate] = point
		if index+1 < len(result.Daily) {
			nextTradingDate[point.TradeDate] = result.Daily[index+1].TradeDate
		}
		previousDate = point.TradeDate
	}

	last := result.Daily[len(result.Daily)-1]
	lastCash, _ := decimal(last.Cash)
	lastEquity, _ := decimal(last.Equity)
	if finalCash.Cmp(lastCash) != 0 || result.FinalPosition != last.Position || finalEquity.Cmp(lastEquity) != 0 {
		return errors.New("final cash, position or equity does not match the last daily ledger row")
	}
	if err := validateDecisionOutcomes(result, dailyByDate, nextTradingDate); err != nil {
		return fmt.Errorf("decision outcomes do not reconcile: %w", err)
	}
	return validateTradeLedger(cfg, result, dailyByDate, finalCash, realizedPnL)
}

// validateTradeLedger 从初始资金开始逐笔复算成交价格、成本、现金、持仓和已实现损益。
func validateTradeLedger(
	cfg parsedConfig,
	result Result,
	dailyByDate map[string]DailyPoint,
	finalCash, realizedPnL *big.Rat,
) error {
	cash := clone(cfg.initialCash)
	position := int64(0)
	var costBasis *big.Rat
	realized := new(big.Rat)
	previousTradeDate := ""
	for _, trade := range result.Trades {
		if !validDate(trade.DecisionDate) || !validDate(trade.TradeDate) ||
			trade.DecisionDate >= trade.TradeDate || trade.TradeDate <= previousTradeDate ||
			trade.Quantity <= 0 || trade.Quantity%cfg.tradeUnit != 0 || !trade.Simulated {
			return errors.New("trade identity, order, quantity or simulated marker is invalid")
		}
		if _, exists := dailyByDate[trade.DecisionDate]; !exists {
			return fmt.Errorf("trade decision date %s is absent from daily ledger", trade.DecisionDate)
		}
		open, openErr := decimal(trade.ReferenceOpen)
		price, priceErr := decimal(trade.ExecutionPrice)
		notional, notionalErr := decimal(trade.Notional)
		fee, feeErr := decimal(trade.Commission)
		tax, taxErr := decimal(trade.Tax)
		cashAfter, cashAfterErr := decimal(trade.CashAfter)
		if openErr != nil || priceErr != nil || notionalErr != nil || feeErr != nil || taxErr != nil || cashAfterErr != nil ||
			open.Sign() <= 0 || price.Sign() <= 0 || notional.Sign() <= 0 ||
			!isCentAmount(notional) || !isCentAmount(fee) || !isCentAmount(tax) || !isCentAmount(cashAfter) ||
			fee.Sign() < 0 || tax.Sign() < 0 {
			return fmt.Errorf("trade amounts are invalid on %s", trade.TradeDate)
		}
		expectedNotional := roundMoney(new(big.Rat).Mul(price, new(big.Rat).SetInt64(trade.Quantity)))
		if notional.Cmp(expectedNotional) != 0 {
			return fmt.Errorf("trade notional does not match execution price and quantity on %s", trade.TradeDate)
		}

		switch trade.Side {
		case "buy":
			expectedPrice := new(big.Rat).Mul(open, new(big.Rat).Add(big.NewRat(1, 1), cfg.slippageRate))
			expectedFee := commission(notional, cfg.buyFeeRate, cfg.minimumFee)
			if price.Cmp(expectedPrice) != 0 || fee.Cmp(expectedFee) != 0 ||
				position != 0 || trade.PositionAfter != trade.Quantity || tax.Sign() != 0 {
				return fmt.Errorf("buy execution price, costs or position transition is invalid on %s", trade.TradeDate)
			}
			cash.Sub(cash, new(big.Rat).Add(notional, fee))
			costBasis = new(big.Rat).Add(notional, fee)
			position = trade.Quantity
		case "sell":
			expectedPrice := new(big.Rat).Mul(open, new(big.Rat).Sub(big.NewRat(1, 1), cfg.slippageRate))
			expectedFee := commission(notional, cfg.sellFeeRate, cfg.minimumFee)
			expectedTax := roundMoney(new(big.Rat).Mul(notional, cfg.sellTaxRate))
			if price.Cmp(expectedPrice) != 0 || fee.Cmp(expectedFee) != 0 || tax.Cmp(expectedTax) != 0 ||
				position <= 0 || trade.Quantity != position || trade.PositionAfter != 0 || costBasis == nil {
				return fmt.Errorf("sell execution price, costs or position transition is invalid on %s", trade.TradeDate)
			}
			proceeds := new(big.Rat).Sub(notional, new(big.Rat).Add(fee, tax))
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
		pointCash, pointCashErr := decimal(point.Cash)
		if !exists || pointCashErr != nil || point.Position != trade.PositionAfter || pointCash.Cmp(cashAfter) != 0 {
			return fmt.Errorf("trade does not reconcile with daily ledger on %s", trade.TradeDate)
		}
		previousTradeDate = trade.TradeDate
	}
	// 没有成交的交易日，现金和持仓必须沿用上一日；不能凭空出现资金或仓位变化。
	expectedCash := clone(cfg.initialCash)
	expectedPosition := int64(0)
	tradeIndex := 0
	for _, point := range result.Daily {
		if tradeIndex < len(result.Trades) && result.Trades[tradeIndex].TradeDate == point.TradeDate {
			trade := result.Trades[tradeIndex]
			expectedCash, _ = decimal(trade.CashAfter)
			expectedPosition = trade.PositionAfter
			tradeIndex++
		}
		pointCash, _ := decimal(point.Cash)
		if pointCash.Cmp(expectedCash) != 0 || point.Position != expectedPosition {
			return fmt.Errorf("daily cash or position changed without a matching trade on %s", point.TradeDate)
		}
	}
	if tradeIndex != len(result.Trades) || cash.Cmp(finalCash) != 0 || position != result.FinalPosition {
		return errors.New("trade ledger does not reconcile with final cash or position")
	}
	if roundMoney(realized).Cmp(realizedPnL) != 0 {
		return errors.New("realized net PnL does not reconcile with completed trades")
	}
	return nil
}

// validateDecisionOutcomes 确保每条决策的执行结果与真实成交一一对应。
// 历史结果可能被重新读取或迁移，不能只检查切片非空就认为决策账本可信。
func validateDecisionOutcomes(result Result, dailyByDate map[string]DailyPoint, nextTradingDate map[string]string) error {
	tradesByDecision := make(map[string]Trade, len(result.Trades))
	for _, trade := range result.Trades {
		if _, exists := tradesByDecision[trade.DecisionDate]; exists {
			return fmt.Errorf("multiple trades reference decision date %s", trade.DecisionDate)
		}
		tradesByDecision[trade.DecisionDate] = trade
	}

	outcomesByDecision := make(map[string]DecisionOutcome, len(result.DecisionOutcomes))
	previousDecisionDate := ""
	for _, outcome := range result.DecisionOutcomes {
		if !validDate(outcome.DecisionDate) || outcome.DecisionDate <= previousDecisionDate {
			return errors.New("decision outcome dates must be unique and ascending")
		}
		if _, exists := dailyByDate[outcome.DecisionDate]; !exists {
			return fmt.Errorf("decision outcome date %s is absent from daily ledger", outcome.DecisionDate)
		}
		if outcome.RuleGroup != "" && outcome.RuleGroup != "entry" && outcome.RuleGroup != "exit" {
			return fmt.Errorf("decision outcome has unknown rule group on %s", outcome.DecisionDate)
		}
		// 规则组必须与动作方向一致：入场组只能安排买入，退出组只能安排卖出。
		// 否则被篡改的历史决策即使资金账本仍然平衡，也会被错误接受。
		if (outcome.RuleGroup == "entry" && outcome.Action == ActionExit) ||
			(outcome.RuleGroup == "exit" && outcome.Action == ActionEntry) {
			return fmt.Errorf("decision outcome rule group does not match action on %s", outcome.DecisionDate)
		}
		if outcome.TradeDate != "" {
			if !validDate(outcome.TradeDate) || outcome.TradeDate <= outcome.DecisionDate {
				return fmt.Errorf("decision outcome execution date is invalid on %s", outcome.DecisionDate)
			}
			if _, exists := dailyByDate[outcome.TradeDate]; !exists {
				return fmt.Errorf("decision outcome execution date %s is absent from daily ledger", outcome.TradeDate)
			}
		}
		if _, exists := outcomesByDecision[outcome.DecisionDate]; exists {
			return fmt.Errorf("duplicate decision outcome on %s", outcome.DecisionDate)
		}

		trade, hasTrade := tradesByDecision[outcome.DecisionDate]
		switch outcome.Status {
		case "executed":
			if !hasTrade || outcome.TradeDate == "" || trade.TradeDate != outcome.TradeDate ||
				outcome.TradeDate != nextTradingDate[outcome.DecisionDate] {
				return fmt.Errorf("executed decision has no matching trade on %s", outcome.DecisionDate)
			}
			if (outcome.Action == ActionEntry && trade.Side != "buy") ||
				(outcome.Action == ActionExit && trade.Side != "sell") ||
				(outcome.Action != ActionEntry && outcome.Action != ActionExit) {
				return fmt.Errorf("executed decision action does not match trade side on %s", outcome.DecisionDate)
			}
		case "skipped":
			if hasTrade || outcome.TradeDate == "" ||
				outcome.TradeDate != nextTradingDate[outcome.DecisionDate] ||
				(outcome.Action != ActionEntry && outcome.Action != ActionExit) {
				return fmt.Errorf("skipped decision has inconsistent trade reference on %s", outcome.DecisionDate)
			}
		case "unexecuted":
			// 只有最后一条输入日线之后没有下一条可执行日线，才允许保留 unexecuted。
			if hasTrade || outcome.TradeDate != "" || nextTradingDate[outcome.DecisionDate] != "" ||
				(outcome.Action != ActionEntry && outcome.Action != ActionExit) ||
				outcome.Reason != "no_next_trading_day_bar" {
				return fmt.Errorf("unexecuted decision is inconsistent on %s", outcome.DecisionDate)
			}
		case "hold":
			if hasTrade || outcome.TradeDate != "" || outcome.Action != ActionHold {
				return fmt.Errorf("hold decision has an inconsistent action or trade on %s", outcome.DecisionDate)
			}
		case string(EvaluationNotMatched), string(EvaluationNotEvaluable):
			if hasTrade || outcome.TradeDate != "" || outcome.Action != ActionHold {
				return fmt.Errorf("non-trading decision has an inconsistent action or trade on %s", outcome.DecisionDate)
			}
		default:
			return fmt.Errorf("unknown decision outcome status %q on %s", outcome.Status, outcome.DecisionDate)
		}
		outcomesByDecision[outcome.DecisionDate] = outcome
		previousDecisionDate = outcome.DecisionDate
	}

	for _, trade := range result.Trades {
		outcome, exists := outcomesByDecision[trade.DecisionDate]
		if !exists || outcome.Status != "executed" || outcome.TradeDate != trade.TradeDate {
			return fmt.Errorf("trade has no matching executed decision outcome on %s", trade.DecisionDate)
		}
	}
	return nil
}
