package stage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/quant/application"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

// Risk 门禁 Stage 的适配器（执行清单 1.4 / QNT-010）。
//
// 与 SMA20/Factor/Trend 同一套路：Stage 先用可信身份创建 Data 授权快照，
// 再把引用交给 Quant Facade，避免 Facade 直接持有 Data 的连接与策略。
// 事实分三类：交易状态来自 PIT 本地数据，tradable_volume 来自真实盘口，
// price_limit 来自当日全量涨跌停池。Stage 只传授权引用，不读取 Provider。
var ErrInvalidRiskStageRequest = errors.New("invalid Quant Risk stage request")

type TradingFactsSnapshotCreator = quantcontract.TradingFactsSnapshotCreator
type OrderBookSnapshotCreator = quantcontract.OrderBookSnapshotCreator
type LimitPoolSnapshotCreator = quantcontract.LimitPoolSnapshotCreator

type RiskRequest struct {
	Symbol     string
	TradeDate  string
	SystemAsOf time.Time
}

type RiskAdapter struct {
	facts      TradingFactsSnapshotCreator
	orderBooks OrderBookSnapshotCreator
	limitPools LimitPoolSnapshotCreator
	service    *application.CreateRiskService
}

func NewRiskAdapter(
	facts TradingFactsSnapshotCreator,
	orderBooks OrderBookSnapshotCreator,
	limitPools LimitPoolSnapshotCreator,
	service *application.CreateRiskService,
) (*RiskAdapter, error) {
	if facts == nil || orderBooks == nil || limitPools == nil || service == nil {
		return nil, ErrInvalidRiskStageRequest
	}
	return &RiskAdapter{facts: facts, orderBooks: orderBooks, limitPools: limitPools, service: service}, nil
}

// Execute 创建交易事实授权快照并评估可交易性门禁。
// 决策为 reject 是正常返回，不是错误：调用方必须读 Decision.Status。
func (adapter *RiskAdapter) Execute(
	ctx context.Context, request RiskRequest,
) (RiskOutput, RiskQualitySummary, error) {
	if adapter == nil || adapter.facts == nil || adapter.orderBooks == nil || adapter.limitPools == nil ||
		adapter.service == nil || ctx == nil ||
		!quantSymbolPattern.MatchString(request.Symbol) ||
		!validISODate(request.TradeDate) ||
		request.SystemAsOf.IsZero() || request.SystemAsOf.Location() != time.UTC ||
		request.TradeDate > request.SystemAsOf.Format("2006-01-02") {
		return RiskOutput{}, RiskQualitySummary{}, ErrInvalidRiskStageRequest
	}
	if err := ctx.Err(); err != nil {
		return RiskOutput{}, RiskQualitySummary{}, err
	}
	var snapshotRef, authorizationRef string
	var orderBookRef, orderBookAuthorizationRef string
	var limitPoolRef, limitPoolAuthorizationRef string
	var creationFailures []error
	var missingFactReasons []string

	// Creator 返回的取消/超时同样是终止信号，即使父 Context 尚未反映该状态。
	contextFailure := func(err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return nil
	}
	recordCreation := func(label string, err error, mapInput func(error) error) {
		if err == nil {
			return
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			creationFailures = append(creationFailures, ctxErr)
			return
		}
		mapped := mapInput(err)
		var notApplicable *application.InputNotApplicableError
		if errors.As(mapped, &notApplicable) {
			if notApplicable.ReasonCode != "" {
				missingFactReasons = append(missingFactReasons, notApplicable.ReasonCode)
			}
			return
		}
		creationFailures = append(creationFailures, fmt.Errorf("%s: %w", label, mapped))
	}
	validPair := func(snapshot, authorization string) bool {
		return snapshot != "" && authorization != "" &&
			strings.TrimSpace(snapshot) == snapshot && strings.TrimSpace(authorization) == authorization
	}

	if err := ctx.Err(); err != nil {
		return RiskOutput{}, RiskQualitySummary{}, err
	}
	var err error
	snapshotRef, authorizationRef, err = adapter.facts.CreateTradingFactsSnapshot(
		ctx, request.Symbol, request.TradeDate, request.SystemAsOf, RiskPurposeCode,
	)
	if contextErr := contextFailure(err); contextErr != nil {
		return RiskOutput{}, RiskQualitySummary{}, contextErr
	}
	recordCreation("create authorized trading-status facts Snapshot", err, tradingFactsInputNotApplicable)
	if err != nil && (snapshotRef != "" || authorizationRef != "") {
		creationFailures = append(creationFailures, errors.New("trading-status creator returned references with an error"))
	}
	if err == nil && !validPair(snapshotRef, authorizationRef) {
		creationFailures = append(creationFailures, errors.New("trading-status snapshot returned an invalid reference pair"))
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return RiskOutput{}, RiskQualitySummary{}, ctxErr
	}
	orderBookRef, orderBookAuthorizationRef, err = adapter.orderBooks.CreateOrderBookFactsSnapshot(
		ctx, request.Symbol, request.SystemAsOf, RiskPurposeCode,
	)
	if contextErr := contextFailure(err); contextErr != nil {
		return RiskOutput{}, RiskQualitySummary{}, contextErr
	}
	recordCreation("create authorized order-book facts Snapshot", err, orderBookFactsInputNotApplicable)
	if err != nil && (orderBookRef != "" || orderBookAuthorizationRef != "") {
		creationFailures = append(creationFailures, errors.New("order-book creator returned references with an error"))
	}
	if err == nil && !validPair(orderBookRef, orderBookAuthorizationRef) {
		creationFailures = append(creationFailures, errors.New("order-book snapshot returned an invalid reference pair"))
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return RiskOutput{}, RiskQualitySummary{}, ctxErr
	}
	limitPoolRef, limitPoolAuthorizationRef, err = adapter.limitPools.CreateLimitPoolFactsSnapshot(
		ctx, request.Symbol, request.TradeDate, request.SystemAsOf, RiskPurposeCode,
	)
	if contextErr := contextFailure(err); contextErr != nil {
		return RiskOutput{}, RiskQualitySummary{}, contextErr
	}
	recordCreation("create authorized limit-pool facts Snapshot", err, limitPoolFactsInputNotApplicable)
	if err != nil && (limitPoolRef != "" || limitPoolAuthorizationRef != "") {
		creationFailures = append(creationFailures, errors.New("limit-pool creator returned references with an error"))
	}
	if err == nil && !validPair(limitPoolRef, limitPoolAuthorizationRef) {
		creationFailures = append(creationFailures, errors.New("limit-pool snapshot returned an invalid reference pair"))
	}
	if err := ctx.Err(); err != nil {
		return RiskOutput{}, RiskQualitySummary{}, err
	}
	if len(creationFailures) > 0 {
		return RiskOutput{}, RiskQualitySummary{}, errors.Join(creationFailures...)
	}
	parameters, err := json.Marshal(struct {
		Symbol    string `json:"symbol"`
		TradeDate string `json:"trade_date"`
	}{Symbol: request.Symbol, TradeDate: request.TradeDate})
	if err != nil {
		return RiskOutput{}, RiskQualitySummary{}, ErrInvalidRiskStageRequest
	}
	execution, err := adapter.service.Execute(ctx, application.CreateRiskRequest{
		SnapshotRef: snapshotRef, AuthorizationRef: authorizationRef,
		OrderBookSnapshotRef: orderBookRef, OrderBookAuthorizationRef: orderBookAuthorizationRef,
		LimitPoolSnapshotRef: limitPoolRef, LimitPoolAuthorizationRef: limitPoolAuthorizationRef,
		SystemAsOf: request.SystemAsOf, Parameters: parameters,
		MissingFactReasons: missingFactReasons,
	})
	if err != nil {
		return RiskOutput{}, RiskQualitySummary{}, fmt.Errorf("produce authorized Risk decision: %w", err)
	}
	output := RiskOutput{
		SchemaVersion:      RiskSchemaVersion,
		ResultID:           execution.Manifest.ResultID,
		ResultStatus:       execution.Manifest.ResultStatus,
		MissingFacts:       riskFactNames(execution.MissingFacts),
		MissingFactReasons: append([]string{}, execution.MissingFactReasons...),
		BlockingFacts:      append([]string{}, execution.BlockingFacts...),
		Decision:           execution.Decision,
	}
	payload, err := json.Marshal(output)
	if err != nil {
		return RiskOutput{}, RiskQualitySummary{}, ErrInvalidRiskStageOutput
	}
	if err := ValidateRiskStageOutputJSON(payload); err != nil {
		return RiskOutput{}, RiskQualitySummary{}, err
	}
	quality := RiskQualitySummary{
		SchemaVersion:      RiskQualitySchemaVersion,
		RuleSetVersion:     execution.RuleSetVersion,
		QualityStatus:      execution.Manifest.QualityStatus,
		DecisionStatus:     string(execution.Decision.Status),
		ResultStatus:       execution.Manifest.ResultStatus,
		MissingFacts:       append([]string{}, output.MissingFacts...),
		MissingFactReasons: append([]string{}, output.MissingFactReasons...),
		BlockingFacts:      append([]string{}, output.BlockingFacts...),
	}
	qualityJSON, err := json.Marshal(quality)
	if err != nil {
		return RiskOutput{}, RiskQualitySummary{}, ErrInvalidRiskStageOutput
	}
	if err := ValidateRiskQualitySummaryJSON(qualityJSON); err != nil {
		return RiskOutput{}, RiskQualitySummary{}, err
	}
	return output, quality, nil
}
