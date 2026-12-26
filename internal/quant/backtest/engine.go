// Package backtest 提供单证券 A 股日线历史近似模拟，不代表真实交易所成交。
package backtest

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

var ErrInvalidInput = errors.New("invalid daily backtest input")

type Action string

const (
	ActionHold  Action = "hold"
	ActionEntry Action = "entry"
	ActionExit  Action = "exit"
)

type EvaluationStatus string

const (
	EvaluationMatched      EvaluationStatus = "matched"
	EvaluationNotMatched   EvaluationStatus = "not_matched"
	EvaluationNotEvaluable EvaluationStatus = "not_evaluable"
)

// Bar 只需要执行与估值所需的开盘价、收盘价；行情证据已由 Data Snapshot 校验。
type Bar struct {
	TradeDate string
	Open      string
	Close     string
}

// Decision 是上一交易日收盘后形成的明确动作，不允许从 matched/not_matched 推导买卖。
type Decision struct {
	TradeDate string
	RuleGroup string
	Status    EvaluationStatus
	Action    Action
	Reason    string
}

// DecisionFromRuleGroups 根据明确分离的入场/退出规则组生成一个日线决策。
// 有持仓时只看退出组；空仓时只看入场组，避免把“入场条件不满足”误当成卖出信号。
func DecisionFromRuleGroups(
	tradeDate string,
	holding bool,
	entryStatus, exitStatus EvaluationStatus,
	entryReason, exitReason string,
) (Decision, error) {
	if !validDate(tradeDate) ||
		!validEvaluationStatus(entryStatus) || !validEvaluationStatus(exitStatus) {
		return Decision{}, ErrInvalidInput
	}

	status := entryStatus
	reason := entryReason
	ruleGroup := "entry"
	action := ActionHold
	if holding {
		status = exitStatus
		reason = exitReason
		ruleGroup = "exit"
	}

	switch status {
	case EvaluationMatched:
		if holding {
			action = ActionExit
		} else {
			action = ActionEntry
		}
	case EvaluationNotMatched, EvaluationNotEvaluable:
		// 未命中或证据不足都不产生交易动作；原因保留给回测结果展示。
	default:
		return Decision{}, ErrInvalidInput
	}
	return Decision{TradeDate: tradeDate, RuleGroup: ruleGroup, Status: status, Action: action, Reason: reason}, nil
}

// RuleGroupEvaluation 保存同一交易日的入场和退出规则组结果。
// 回测引擎会根据当日持仓状态选择对应规则组，不会把两个组的结果混成一个动作。
type RuleGroupEvaluation struct {
	TradeDate   string
	EntryStatus EvaluationStatus
	ExitStatus  EvaluationStatus
	EntryReason string
	ExitReason  string
}

// Config 保存本次模拟的资金、交易单位、手续费、税费和滑点假设。
type Config struct {
	InitialCash  string `json:"initial_cash"`
	TradeUnit    int64  `json:"trade_unit"`
	BuyFeeRate   string `json:"buy_fee_rate"`
	SellFeeRate  string `json:"sell_fee_rate"`
	SellTaxRate  string `json:"sell_tax_rate"`
	SlippageRate string `json:"slippage_rate"`
	MinimumFee   string `json:"minimum_fee"`
}

// Trade 是按下一条可用交易日线开盘价模拟的成交记录。
type Trade struct {
	DecisionDate   string `json:"decision_date"`
	TradeDate      string `json:"trade_date"`
	Side           string `json:"side"`
	Quantity       int64  `json:"quantity"`
	ReferenceOpen  string `json:"reference_open"`
	ExecutionPrice string `json:"execution_price"`
	Notional       string `json:"notional"`
	Commission     string `json:"commission"`
	Tax            string `json:"tax"`
	CashAfter      string `json:"cash_after"`
	PositionAfter  int64  `json:"position_after"`
	Simulated      bool   `json:"simulated"`
}

// DailyPoint 是收盘后的现金、持仓和按原始收盘价估值的权益。
type DailyPoint struct {
	TradeDate   string `json:"trade_date"`
	Cash        string `json:"cash"`
	Position    int64  `json:"position"`
	Close       string `json:"close"`
	MarketValue string `json:"market_value"`
	Equity      string `json:"equity"`
}

// DecisionOutcome 说明一个已形成的动作是否在后续日线执行。
type DecisionOutcome struct {
	DecisionDate string `json:"decision_date"`
	RuleGroup    string `json:"rule_group,omitempty"`
	Action       Action `json:"action"`
	Status       string `json:"status"`
	TradeDate    string `json:"trade_date,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

type Result struct {
	ExecutionModel   string            `json:"execution_model"`
	AdjustmentBasis  string            `json:"adjustment_basis"`
	InitialCash      string            `json:"initial_cash"`
	FinalCash        string            `json:"final_cash"`
	FinalPosition    int64             `json:"final_position"`
	FinalEquity      string            `json:"final_equity"`
	RealizedNetPnL   string            `json:"realized_net_pnl"`
	Trades           []Trade           `json:"trades"`
	Daily            []DailyPoint      `json:"daily"`
	DecisionOutcomes []DecisionOutcome `json:"decision_outcomes"`
	Limitations      []string          `json:"limitations"`
}

type position struct {
	quantity  int64
	acquired  string
	costBasis *big.Rat
}

type parsedConfig struct {
	initialCash  *big.Rat
	tradeUnit    int64
	buyFeeRate   *big.Rat
	sellFeeRate  *big.Rat
	sellTaxRate  *big.Rat
	slippageRate *big.Rat
	minimumFee   *big.Rat
}

// Run 执行确定性的日线模拟：收盘决策只在下一条可用日线开盘执行。
// 缺失日线不补造；无复权输入的结果只代表原始价格损益，不代表含分红送转的总回报。
func Run(bars []Bar, decisions []Decision, config Config) (Result, error) {
	return run(bars, decisions, nil, false, config)
}

// RunWithRuleGroups 在每个交易日收盘后根据当时持仓选择入场或退出规则组。
// 成交仍由核心 Run 循环安排到下一条可用日线开盘，T+1 和资金约束保持同一实现。
func RunWithRuleGroups(bars []Bar, evaluations []RuleGroupEvaluation, config Config) (Result, error) {
	return run(bars, nil, evaluations, true, config)
}

func run(bars []Bar, decisions []Decision, groupEvaluations []RuleGroupEvaluation, useRuleGroups bool, config Config) (Result, error) {
	cfg, err := parseConfig(config)
	if err != nil {
		return Result{}, err
	}
	if len(bars) == 0 {
		return Result{}, fmt.Errorf("%w: bars are required", ErrInvalidInput)
	}

	ordered := append([]Bar(nil), bars...)
	barDates := make(map[string]struct{}, len(ordered))
	for i, bar := range ordered {
		if !validDate(bar.TradeDate) || (i > 0 && ordered[i-1].TradeDate >= bar.TradeDate) {
			return Result{}, fmt.Errorf("%w: bars must have unique ascending trade dates", ErrInvalidInput)
		}
		open, openErr := decimal(bar.Open)
		close, closeErr := decimal(bar.Close)
		if openErr != nil || closeErr != nil || open.Sign() <= 0 || close.Sign() <= 0 {
			return Result{}, fmt.Errorf("%w: invalid OHLC price on %s", ErrInvalidInput, bar.TradeDate)
		}
		barDates[bar.TradeDate] = struct{}{}
	}

	groupEvaluationByDate := make(map[string]RuleGroupEvaluation, len(groupEvaluations))
	for _, evaluation := range groupEvaluations {
		if !validDate(evaluation.TradeDate) ||
			!validEvaluationStatus(evaluation.EntryStatus) || !validEvaluationStatus(evaluation.ExitStatus) {
			return Result{}, fmt.Errorf("%w: invalid rule-group evaluation on %s", ErrInvalidInput, evaluation.TradeDate)
		}
		if _, exists := barDates[evaluation.TradeDate]; !exists {
			return Result{}, fmt.Errorf("%w: rule-group evaluation date %s has no input bar", ErrInvalidInput, evaluation.TradeDate)
		}
		if _, exists := groupEvaluationByDate[evaluation.TradeDate]; exists {
			return Result{}, fmt.Errorf("%w: duplicate rule-group evaluation date %s", ErrInvalidInput, evaluation.TradeDate)
		}
		groupEvaluationByDate[evaluation.TradeDate] = evaluation
	}

	decisionByDate := make(map[string]Decision, len(decisions))
	for _, decision := range decisions {
		if !validDate(decision.TradeDate) || !validDecision(decision) {
			return Result{}, fmt.Errorf("%w: invalid decision on %s", ErrInvalidInput, decision.TradeDate)
		}
		if _, exists := barDates[decision.TradeDate]; !exists {
			return Result{}, fmt.Errorf("%w: decision date %s has no input bar", ErrInvalidInput, decision.TradeDate)
		}
		if _, exists := decisionByDate[decision.TradeDate]; exists {
			return Result{}, fmt.Errorf("%w: duplicate decision date %s", ErrInvalidInput, decision.TradeDate)
		}
		decisionByDate[decision.TradeDate] = decision
	}

	cash := clone(cfg.initialCash)
	pos := position{}
	result := Result{
		ExecutionModel:   "next_available_trading_day_open_plus_slippage",
		AdjustmentBasis:  "none_raw_price_return",
		InitialCash:      money(cash),
		Trades:           make([]Trade, 0),
		Daily:            make([]DailyPoint, 0, len(ordered)),
		DecisionOutcomes: make([]DecisionOutcome, 0),
		Limitations: []string{
			"成交价为日线开盘价加减配置滑点的模拟值，不代表真实可成交价格或交易所成交回报",
			"只使用未复权原始价格，未完整计入现金分红、送转、配股等公司行动，不代表总回报",
			"未模拟涨跌停排队、停牌盘中状态、盘口深度和部分成交",
			"输入缺失交易日不补造；信号在下一条可用输入日线上执行",
		},
	}

	var pending *Decision
	realized := new(big.Rat)
	for _, bar := range ordered {
		open, _ := decimal(bar.Open)
		close, _ := decimal(bar.Close)
		if pending != nil {
			outcome := DecisionOutcome{
				DecisionDate: pending.TradeDate,
				RuleGroup:    pending.RuleGroup,
				Action:       pending.Action,
				TradeDate:    bar.TradeDate,
			}
			switch pending.Action {
			case ActionEntry:
				if pos.quantity > 0 {
					outcome.Status, outcome.Reason = "skipped", "already_holding"
				} else {
					trade, newCash, newPosition, tradeErr := buyAtOpen(bar, *pending, open, cash, cfg)
					if tradeErr != nil {
						outcome.Status, outcome.Reason = "skipped", tradeErr.Error()
					} else {
						cash, pos = newCash, newPosition
						result.Trades = append(result.Trades, trade)
						outcome.Status = "executed"
					}
				}
			case ActionExit:
				if pos.quantity == 0 {
					outcome.Status, outcome.Reason = "skipped", "no_position"
				} else if pos.acquired >= bar.TradeDate {
					outcome.Status, outcome.Reason = "skipped", "t_plus_one"
				} else {
					trade, newCash, pnl, tradeErr := sellAtOpen(bar, *pending, open, cash, pos, cfg)
					if tradeErr != nil {
						outcome.Status, outcome.Reason = "skipped", tradeErr.Error()
					} else {
						cash, pos = newCash, position{}
						realized.Add(realized, pnl)
						result.Trades = append(result.Trades, trade)
						outcome.Status = "executed"
					}
				}
			}
			result.DecisionOutcomes = append(result.DecisionOutcomes, outcome)
		}

		marketValue := new(big.Rat).Mul(close, new(big.Rat).SetInt64(pos.quantity))
		equity := new(big.Rat).Add(cash, marketValue)
		result.Daily = append(result.Daily, DailyPoint{
			TradeDate: bar.TradeDate, Cash: money(cash), Position: pos.quantity,
			Close: bar.Close, MarketValue: money(marketValue), Equity: money(equity),
		})

		pending = nil
		decision, hasDecision := decisionByDate[bar.TradeDate]
		if useRuleGroups {
			if evaluation, ok := groupEvaluationByDate[bar.TradeDate]; ok {
				// 当前持仓已包含当日开盘执行的上一日决策，正是收盘制定新决策时的状态。
				decision, err = DecisionFromRuleGroups(
					bar.TradeDate, pos.quantity > 0,
					evaluation.EntryStatus, evaluation.ExitStatus,
					evaluation.EntryReason, evaluation.ExitReason,
				)
				if err != nil {
					return Result{}, err
				}
			} else {
				// 没有该日规则组结果时明确记为不可评估，不能静默跳过这一天。
				ruleGroup := "entry"
				if pos.quantity > 0 {
					ruleGroup = "exit"
				}
				decision = Decision{
					TradeDate: bar.TradeDate, RuleGroup: ruleGroup,
					Status: EvaluationNotEvaluable, Action: ActionHold, Reason: "rule_group_evaluation_missing",
				}
			}
			hasDecision = true
		}
		if hasDecision {
			if decision.Status == EvaluationMatched &&
				(decision.Action == ActionEntry || decision.Action == ActionExit) {
				copy := decision
				pending = &copy
			} else {
				status := string(decision.Status)
				if decision.Status == EvaluationMatched {
					status = "hold"
				}
				result.DecisionOutcomes = append(result.DecisionOutcomes, DecisionOutcome{
					DecisionDate: decision.TradeDate, RuleGroup: decision.RuleGroup, Action: decision.Action,
					Status: status, Reason: decision.Reason,
				})
			}
		}
	}

	if pending != nil {
		result.DecisionOutcomes = append(result.DecisionOutcomes, DecisionOutcome{
			DecisionDate: pending.TradeDate, RuleGroup: pending.RuleGroup, Action: pending.Action,
			Status: "unexecuted", Reason: "no_next_trading_day_bar",
		})
	}
	result.FinalCash = money(cash)
	result.FinalPosition = pos.quantity
	lastClose, _ := decimal(ordered[len(ordered)-1].Close)
	result.FinalEquity = money(new(big.Rat).Add(cash, new(big.Rat).Mul(lastClose, new(big.Rat).SetInt64(pos.quantity))))
	result.RealizedNetPnL = money(realized)
	return result, nil
}

func buyAtOpen(bar Bar, decision Decision, open, cash *big.Rat, cfg parsedConfig) (Trade, *big.Rat, position, error) {
	price := new(big.Rat).Mul(open, new(big.Rat).Add(big.NewRat(1, 1), cfg.slippageRate))
	maxShares := new(big.Int).Quo(
		new(big.Int).Mul(cash.Num(), price.Denom()),
		new(big.Int).Mul(cash.Denom(), price.Num()),
	)
	units := new(big.Int).Quo(maxShares, big.NewInt(cfg.tradeUnit))
	low, high := int64(0), int64(0)
	// 持仓数量使用 int64 保存；即使交易单位数能装入 int64，乘以交易单位后也可能溢出。
	maxUnits := int64(^uint64(0)>>1) / cfg.tradeUnit
	if units.IsInt64() && units.Int64() < maxUnits {
		high = units.Int64()
	} else {
		high = maxUnits
	}
	for low < high {
		// 用“差值的一半向上取整”计算中点，避免 high 为 MaxInt64 时 high-low+1 溢出。
		distance := high - low
		mid := low + distance/2 + distance%2
		quantity := mid * cfg.tradeUnit
		notional := roundMoney(new(big.Rat).Mul(price, new(big.Rat).SetInt64(quantity)))
		fee := commission(notional, cfg.buyFeeRate, cfg.minimumFee)
		if new(big.Rat).Add(notional, fee).Cmp(cash) <= 0 {
			low = mid
		} else {
			high = mid - 1
		}
	}
	if low == 0 {
		return Trade{}, nil, position{}, errors.New("insufficient_cash_for_one_trade_unit")
	}
	quantity := low * cfg.tradeUnit
	notional := roundMoney(new(big.Rat).Mul(price, new(big.Rat).SetInt64(quantity)))
	fee := commission(notional, cfg.buyFeeRate, cfg.minimumFee)
	newCash := new(big.Rat).Sub(cash, new(big.Rat).Add(notional, fee))
	trade := Trade{
		DecisionDate: decision.TradeDate, TradeDate: bar.TradeDate, Side: "buy", Quantity: quantity,
		ReferenceOpen: bar.Open, ExecutionPrice: exactDecimal(price), Notional: money(notional),
		Commission: money(fee), Tax: "0.00", CashAfter: money(newCash), PositionAfter: quantity, Simulated: true,
	}
	return trade, newCash, position{
		quantity: quantity, acquired: bar.TradeDate,
		costBasis: new(big.Rat).Add(notional, fee),
	}, nil
}

func sellAtOpen(bar Bar, decision Decision, open, cash *big.Rat, pos position, cfg parsedConfig) (Trade, *big.Rat, *big.Rat, error) {
	price := new(big.Rat).Mul(open, new(big.Rat).Sub(big.NewRat(1, 1), cfg.slippageRate))
	if price.Sign() <= 0 {
		return Trade{}, nil, nil, errors.New("slippage_makes_execution_price_non_positive")
	}
	notional := roundMoney(new(big.Rat).Mul(price, new(big.Rat).SetInt64(pos.quantity)))
	fee := commission(notional, cfg.sellFeeRate, cfg.minimumFee)
	tax := roundMoney(new(big.Rat).Mul(notional, cfg.sellTaxRate))
	proceeds := new(big.Rat).Sub(notional, new(big.Rat).Add(fee, tax))
	newCash := new(big.Rat).Add(cash, proceeds)
	if newCash.Sign() < 0 {
		return Trade{}, nil, nil, errors.New("insufficient_cash_for_sell_costs")
	}
	// 已实现净损益扣除买入成本、买卖手续费和卖出税费。
	pnl := new(big.Rat).Sub(proceeds, pos.costBasis)
	trade := Trade{
		DecisionDate: decision.TradeDate, TradeDate: bar.TradeDate, Side: "sell", Quantity: pos.quantity,
		ReferenceOpen: bar.Open, ExecutionPrice: exactDecimal(price), Notional: money(notional),
		Commission: money(fee), Tax: money(tax), CashAfter: money(newCash), PositionAfter: 0, Simulated: true,
	}
	return trade, newCash, pnl, nil
}

func parseConfig(config Config) (parsedConfig, error) {
	initialCash, err := decimal(config.InitialCash)
	if err != nil || initialCash.Sign() <= 0 || !isCentAmount(initialCash) || config.TradeUnit <= 0 {
		return parsedConfig{}, ErrInvalidInput
	}
	values := []string{config.BuyFeeRate, config.SellFeeRate, config.SellTaxRate, config.SlippageRate, config.MinimumFee}
	parsed := make([]*big.Rat, len(values))
	for i, value := range values {
		parsed[i], err = decimal(value)
		if err != nil || parsed[i].Sign() < 0 {
			return parsedConfig{}, ErrInvalidInput
		}
	}
	if parsed[3].Cmp(big.NewRat(1, 1)) >= 0 || !isCentAmount(parsed[4]) {
		return parsedConfig{}, ErrInvalidInput
	}
	return parsedConfig{
		initialCash: initialCash, tradeUnit: config.TradeUnit,
		buyFeeRate: parsed[0], sellFeeRate: parsed[1], sellTaxRate: parsed[2],
		slippageRate: parsed[3], minimumFee: parsed[4],
	}, nil
}

// isCentAmount 检查资金和最低佣金是否能精确表示为人民币分。
func isCentAmount(value *big.Rat) bool {
	scaled := new(big.Rat).Mul(value, big.NewRat(100, 1))
	return scaled.Denom().Cmp(big.NewInt(1)) == 0
}

// validEvaluationStatus 只接受 Evaluator 当前定义的三种状态，避免未知值被当作普通 hold。
func validEvaluationStatus(status EvaluationStatus) bool {
	return status == EvaluationMatched || status == EvaluationNotMatched || status == EvaluationNotEvaluable
}

func validDecision(decision Decision) bool {
	switch decision.Status {
	case EvaluationMatched:
		return decision.Action == ActionEntry || decision.Action == ActionExit || decision.Action == ActionHold
	case EvaluationNotMatched, EvaluationNotEvaluable:
		return decision.Action == ActionHold
	default:
		return false
	}
}

// decimal 只接受普通十进制字符串，拒绝科学计数法、分数和前导零。
func decimal(value string) (*big.Rat, error) {
	if strings.TrimSpace(value) != value || value == "" || len(value) > 160 {
		return nil, ErrInvalidInput
	}
	unsigned := strings.TrimPrefix(value, "-")
	if unsigned == "" || strings.Count(unsigned, ".") > 1 {
		return nil, ErrInvalidInput
	}
	parts := strings.Split(unsigned, ".")
	if parts[0] == "" || (len(parts[0]) > 1 && parts[0][0] == '0') {
		return nil, ErrInvalidInput
	}
	for _, part := range parts {
		if part == "" && len(parts) == 1 {
			return nil, ErrInvalidInput
		}
		for _, char := range part {
			if char < '0' || char > '9' {
				return nil, ErrInvalidInput
			}
		}
	}
	if len(parts) == 2 && parts[1] == "" {
		return nil, ErrInvalidInput
	}
	rat, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil, ErrInvalidInput
	}
	return rat, nil
}

func validDate(value string) bool {
	date, err := time.Parse("2006-01-02", value)
	return err == nil && date.Format("2006-01-02") == value
}

func clone(value *big.Rat) *big.Rat {
	return new(big.Rat).Set(value)
}

// roundMoney 按人民币分四舍五入，所有内部计算仍使用精确有理数。
func roundMoney(value *big.Rat) *big.Rat {
	scaled := new(big.Rat).Mul(value, big.NewRat(100, 1))
	quotient, remainder := new(big.Int).QuoRem(scaled.Num(), scaled.Denom(), new(big.Int))
	absoluteRemainder := new(big.Int).Abs(new(big.Int).Set(remainder))
	if new(big.Int).Mul(absoluteRemainder, big.NewInt(2)).Cmp(scaled.Denom()) >= 0 {
		if scaled.Sign() >= 0 {
			quotient.Add(quotient, big.NewInt(1))
		} else {
			quotient.Sub(quotient, big.NewInt(1))
		}
	}
	return new(big.Rat).SetFrac(quotient, big.NewInt(100))
}

func commission(notional, rate, minimum *big.Rat) *big.Rat {
	fee := roundMoney(new(big.Rat).Mul(notional, rate))
	if fee.Cmp(minimum) < 0 {
		return roundMoney(minimum)
	}
	return fee
}

// exactDecimal 输出精确有限小数，避免为模拟成交价任意截断行情精度。
func exactDecimal(value *big.Rat) string {
	denominator := new(big.Int).Set(value.Denom())
	two, five := 0, 0
	for new(big.Int).Mod(denominator, big.NewInt(2)).Sign() == 0 {
		denominator.Quo(denominator, big.NewInt(2))
		two++
	}
	for new(big.Int).Mod(denominator, big.NewInt(5)).Sign() == 0 {
		denominator.Quo(denominator, big.NewInt(5))
		five++
	}
	if denominator.Cmp(big.NewInt(1)) != 0 {
		return value.RatString()
	}
	scale := two
	if five > scale {
		scale = five
	}
	return value.FloatString(scale)
}

func money(value *big.Rat) string {
	return roundMoney(value).FloatString(2)
}
