package bootstrap

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

//go:generate sh -c "cp schema/*-parameters-*.schema.json ../../../doc/researchflow/schema/"

//go:embed schema/*.schema.json
var researchflowParameterSchemaFiles embed.FS

const (
	newsSearchParameterSchemaRef                    = "doc/researchflow/schema/news-search-parameters-1.0.0.schema.json"
	newsSearchParameterSchemaVersion                = "1.0.0"
	newsSearchApplicabilityRuleRef                  = "news.search_candidates.always"
	newsSearchApplicabilityVersion                  = "1.0.0"
	newsFeedParameterSchemaRef                      = "doc/researchflow/schema/news-feed-collection-parameters-1.0.0.schema.json"
	newsFeedParameterSchemaVersion                  = "1.0.0"
	newsFeedApplicabilityRuleRef                    = "news.feed_collection.configured_sources"
	newsFeedApplicabilityVersion                    = "1.0.0"
	quantSMA20ParameterSchemaRef                    = "doc/researchflow/schema/quant-sma20-parameters-1.0.0.schema.json"
	quantSMA20ParameterSchemaVersion                = "1.0.0"
	quantSMA20ApplicabilityRuleRef                  = "quant.sma20.always"
	quantSMA20ApplicabilityVersion                  = "1.0.0"
	quantFactorParameterSchemaRef                   = "doc/researchflow/schema/quant-factor-parameters-2.0.0.schema.json"
	quantFactorParameterSchemaVersion               = "2.0.0"
	quantFactorApplicabilityRuleRef                 = "quant.factor.when_requested"
	quantFactorApplicabilityVersion                 = "1.0.0"
	quantTrendParameterSchemaRef                    = "doc/researchflow/schema/quant-trend-parameters-1.0.0.schema.json"
	quantTrendParameterSchemaVersion                = "1.0.0"
	quantTrendApplicabilityRuleRef                  = "quant.trend.always"
	quantTrendApplicabilityVersion                  = "1.0.0"
	quantRiskParameterSchemaRef                     = "doc/researchflow/schema/quant-risk-parameters-1.0.0.schema.json"
	quantRiskParameterSchemaVersion                 = "1.0.0"
	quantRiskApplicabilityRuleRef                   = "quant.risk.always"
	quantRiskApplicabilityVersion                   = "1.0.0"
	quantBacktestParameterSchemaRef                 = "doc/researchflow/schema/quant-backtest-parameters-1.0.0.schema.json"
	quantBacktestParameterSchemaVersion             = "1.0.0"
	quantBacktestApplicabilityRuleRef               = "quant.backtest.parameters.valid"
	quantBacktestApplicabilityVersion               = "1.0.0"
	quantFactorResearchParameterSchemaRef           = "doc/researchflow/schema/quant-factor-research-parameters-1.0.0.schema.json"
	quantFactorResearchParameterSchemaVersion       = "1.0.0"
	quantFactorResearchApplicabilityRuleRef         = "quant.factor.research.parameters.valid"
	quantFactorResearchApplicabilityVersion         = "1.0.0"
	quantFactorResearchSeriesParameterSchemaRef     = "doc/researchflow/schema/quant-factor-research-series-parameters-1.0.0.schema.json"
	quantFactorResearchSeriesParameterSchemaVersion = "1.0.0"
	quantFactorResearchSeriesApplicabilityRuleRef   = "quant.factor.research.series.parameters.valid"
	quantFactorResearchSeriesApplicabilityVersion   = "1.0.0"
	quantStrategyApplicabilityRuleRef               = "quant.strategy.selected"
	quantStrategyApplicabilityVersion               = "1.0.0"
	quantResearchParameterSchemaRef                 = "doc/researchflow/schema/quant-research-parameters-2.0.0.schema.json"
	quantResearchParameterSchemaVersion             = "2.0.0"
	reportResearchParameterSchemaRef                = "doc/researchflow/schema/report-research-parameters-1.2.0.schema.json"
	reportResearchParameterSchemaVersion            = "1.2.0"
	newsPrepareEvidenceParameterSchemaRef           = "doc/researchflow/schema/news-prepare-evidence-parameters-1.0.0.schema.json"
	newsPrepareEvidenceParameterSchemaVersion       = "1.0.0"
)

var errUnsupportedNewsSearchApplicabilityRule = errors.New("unsupported News Search applicability rule")

type newsSearchParameterSchemaRegistry struct{}

func (newsSearchParameterSchemaRegistry) Get(ctx context.Context, ref string) (parameterschema.Definition, error) {
	if ref != newsSearchParameterSchemaRef {
		return parameterschema.Definition{}, fmt.Errorf("%w: %s", parameterschema.ErrSchemaNotFound, ref)
	}
	return loadResearchflowParameterSchema(ctx, ref, newsSearchParameterSchemaVersion)
}

type newsSearchApplicabilityEvaluator struct{}

func (newsSearchApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("News Search applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != newsSearchApplicabilityRuleRef || rule.RuleVersion != newsSearchApplicabilityVersion {
		return false, "", fmt.Errorf("%w: %s@%s", errUnsupportedNewsSearchApplicabilityRule, rule.RuleRef, rule.RuleVersion)
	}
	// This rule is intentionally unconditional: the first production workflow
	// represented by this rule is a News Search workflow, so its News discovery
	// stage is always part of the DAG. Conditional business variants require a
	// new immutable rule ref/version rather than changing this rule in place.
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("News Search applicability requires validated object parameters")
	}
	return true, "", nil
}

// limit 下限取三因子中最小算法窗口（momentum_5d 的 6 bars）；逐因子的精确
// 最小样本数由 Quant Stage Adapter 与 Registry Entry 判定，Schema 只做粗筛。
// limit 下限取 D1 周期集合的最长窗口（momentum_60d 的 61 bars）；方向判定周期
// 由决议固定，因此参数中不存在 window/period 字段，调用方无法改变周期集合。
// 只描述"评估哪只证券的哪个交易日"：门禁没有可调阈值，参数不得承载任何规则覆盖项。
// 四个 $defs 是四份既有子 Schema 约束关键字的逐字节复制，由契约测试锁定漂移。
// 校验器禁用外部 $ref，因此约束全部内联；每个 Stage 只收到自己 code 对应的子树。
// per-Stage 参数信封。各 Stage 子树通过同一 Registry 的 $ref 引用其归属 Schema，
// 本文件不复制任何字段定义。
type researchflowParameterSchemaRegistry struct{}

func (researchflowParameterSchemaRegistry) Get(ctx context.Context, ref string) (parameterschema.Definition, error) {
	versions := map[string]string{
		newsSearchParameterSchemaRef:                newsSearchParameterSchemaVersion,
		newsPrepareEvidenceParameterSchemaRef:       newsPrepareEvidenceParameterSchemaVersion,
		newsFeedParameterSchemaRef:                  newsFeedParameterSchemaVersion,
		quantSMA20ParameterSchemaRef:                quantSMA20ParameterSchemaVersion,
		quantFactorParameterSchemaRef:               quantFactorParameterSchemaVersion,
		quantTrendParameterSchemaRef:                quantTrendParameterSchemaVersion,
		quantRiskParameterSchemaRef:                 quantRiskParameterSchemaVersion,
		quantResearchParameterSchemaRef:             quantResearchParameterSchemaVersion,
		quantBacktestParameterSchemaRef:             quantBacktestParameterSchemaVersion,
		quantFactorResearchParameterSchemaRef:       quantFactorResearchParameterSchemaVersion,
		quantFactorResearchSeriesParameterSchemaRef: quantFactorResearchSeriesParameterSchemaVersion,
		reportResearchParameterSchemaRef:            reportResearchParameterSchemaVersion,
	}
	version, ok := versions[ref]
	if !ok {
		return parameterschema.Definition{}, fmt.Errorf("%w: %s", parameterschema.ErrSchemaNotFound, ref)
	}
	return loadResearchflowParameterSchema(ctx, ref, version)
}

func loadResearchflowParameterSchema(ctx context.Context, ref, version string) (parameterschema.Definition, error) {
	if ctx == nil {
		return parameterschema.Definition{}, errors.New("Researchflow parameter schema context is required")
	}
	if err := ctx.Err(); err != nil {
		return parameterschema.Definition{}, err
	}
	name := path.Base(ref)
	if name == "." || name == "/" || name == "" {
		return parameterschema.Definition{}, fmt.Errorf("%w: %s", parameterschema.ErrSchemaNotFound, ref)
	}
	document, err := researchflowParameterSchemaFiles.ReadFile("schema/" + name)
	if err != nil {
		return parameterschema.Definition{}, fmt.Errorf("%w: %s", parameterschema.ErrSchemaNotFound, ref)
	}
	return parameterschema.Definition{Ref: ref, Version: version, Document: json.RawMessage(document)}, nil
}

func newParameterSchemaValidator() (*parameterschema.Validator, error) {
	return parameterschema.NewValidator(researchflowParameterSchemaRegistry{})
}

type quantSMA20ApplicabilityEvaluator struct{}

func (quantSMA20ApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("Quant SMA20 applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != quantSMA20ApplicabilityRuleRef || rule.RuleVersion != quantSMA20ApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant SMA20 applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant SMA20 applicability requires validated object parameters")
	}
	return true, "", nil
}

type quantFactorApplicabilityEvaluator struct{}

func (quantFactorApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("Quant Factor applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != quantFactorApplicabilityRuleRef || rule.RuleVersion != quantFactorApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant Factor applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object struct {
		FactorCodes []string `json:"factor_codes"`
	}
	if err := json.Unmarshal(parameters, &object); err != nil {
		return false, "", errors.New("Quant Factor applicability requires validated object parameters")
	}
	// 策略只引用 SMA 时，Factor Stage 没有需要生产的指标，应在调度前排除。
	if len(object.FactorCodes) == 0 {
		return false, "quant_factor_not_required", nil
	}
	return true, "", nil
}

type quantTrendApplicabilityEvaluator struct{}

func (quantTrendApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("Quant Trend applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != quantTrendApplicabilityRuleRef || rule.RuleVersion != quantTrendApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant Trend applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant Trend applicability requires validated object parameters")
	}
	return true, "", nil
}

type quantRiskApplicabilityEvaluator struct{}

func (quantRiskApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("Quant Risk applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != quantRiskApplicabilityRuleRef || rule.RuleVersion != quantRiskApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant Risk applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant Risk applicability requires validated object parameters")
	}
	return true, "", nil
}

type quantBacktestApplicabilityEvaluator struct{}

func (quantBacktestApplicabilityEvaluator) Evaluate(
	ctx context.Context, rule template.ApplicabilityRule, parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("Quant backtest applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != quantBacktestApplicabilityRuleRef || rule.RuleVersion != quantBacktestApplicabilityVersion {
		return false, "", errors.New("unsupported Quant backtest applicability rule")
	}
	var value struct {
		Symbol          string `json:"symbol"`
		StartDate       string `json:"start_date"`
		EndDate         string `json:"end_date"`
		Limit           int    `json:"limit"`
		StrategyRef     string `json:"strategy_ref"`
		StrategyVersion uint64 `json:"strategy_version"`
	}
	if err := json.Unmarshal(parameters, &value); err != nil {
		return false, "", err
	}
	start, startErr := time.Parse("2006-01-02", value.StartDate)
	end, endErr := time.Parse("2006-01-02", value.EndDate)
	validSymbol := len(value.Symbol) == 9 && value.Symbol[6] == '.' &&
		(value.Symbol[7:] == "SH" || value.Symbol[7:] == "SZ" || value.Symbol[7:] == "BJ")
	if validSymbol {
		for _, digit := range value.Symbol[:6] {
			if digit < '0' || digit > '9' {
				validSymbol = false
				break
			}
		}
	}
	if !validSymbol || startErr != nil || endErr != nil || start.Format("2006-01-02") != value.StartDate ||
		end.Format("2006-01-02") != value.EndDate || value.StartDate > value.EndDate ||
		value.Limit < 1 || value.Limit > 1000 || strings.TrimSpace(value.StrategyRef) == "" ||
		value.StrategyVersion == 0 {
		return false, "quant_backtest_parameters_invalid", nil
	}
	return true, "", nil
}

// quantStrategyApplicabilityEvaluator 仅在用户明确选择策略版本时启用策略 Stage。
type quantStrategyApplicabilityEvaluator struct{}

func (quantStrategyApplicabilityEvaluator) Evaluate(
	ctx context.Context, rule template.ApplicabilityRule, parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("Quant strategy applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != quantStrategyApplicabilityRuleRef || rule.RuleVersion != quantStrategyApplicabilityVersion {
		return false, "", errors.New("unsupported Quant strategy applicability rule")
	}
	var value struct {
		StrategyRef     string `json:"strategy_ref"`
		StrategyVersion uint64 `json:"strategy_version"`
	}
	trimmedParameters := strings.TrimSpace(string(parameters))
	if trimmedParameters == "" || trimmedParameters == "{}" || trimmedParameters == "null" {
		return false, "strategy_not_selected", nil
	}
	if err := json.Unmarshal(parameters, &value); err != nil {
		return false, "", err
	}
	if value.StrategyRef == "" || value.StrategyVersion == 0 {
		return false, "", errors.New("strategy_ref and strategy_version are required when strategy evaluation is selected")
	}
	return true, "", nil
}

type researchflowApplicabilityEvaluator struct{}

func (researchflowApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	switch rule.RuleRef {
	case newsSearchApplicabilityRuleRef:
		return (newsSearchApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case quantSMA20ApplicabilityRuleRef:
		return (quantSMA20ApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case quantFactorApplicabilityRuleRef:
		return (quantFactorApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case quantFactorResearchApplicabilityRuleRef:
		return (quantFactorResearchApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case quantFactorResearchSeriesApplicabilityRuleRef:
		return (quantFactorResearchSeriesApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case quantTrendApplicabilityRuleRef:
		return (quantTrendApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case quantRiskApplicabilityRuleRef:
		return (quantRiskApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case quantStrategyApplicabilityRuleRef:
		return (quantStrategyApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case quantBacktestApplicabilityRuleRef:
		return (quantBacktestApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case newsFeedApplicabilityRuleRef:
		return (newsFeedApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	default:
		return false, "", fmt.Errorf("unsupported Researchflow applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
}

type newsFeedApplicabilityEvaluator struct{}

func (newsFeedApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("News Feed applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != newsFeedApplicabilityRuleRef || rule.RuleVersion != newsFeedApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported News Feed applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil || len(object) != 0 {
		return false, "", errors.New("News Feed applicability requires an empty validated parameter object")
	}
	return true, "", nil
}

type quantFactorResearchApplicabilityEvaluator struct{}

func (quantFactorResearchApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("Quant FactorResearch applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != quantFactorResearchApplicabilityRuleRef || rule.RuleVersion != quantFactorResearchApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant FactorResearch applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant FactorResearch applicability requires validated object parameters")
	}
	return true, "", nil
}

type quantFactorResearchSeriesApplicabilityEvaluator struct{}

func (quantFactorResearchSeriesApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	if ctx == nil {
		return false, "", errors.New("Quant FactorResearchSeries applicability context is required")
	}
	if err := ctx.Err(); err != nil {
		return false, "", err
	}
	if rule.RuleRef != quantFactorResearchSeriesApplicabilityRuleRef || rule.RuleVersion != quantFactorResearchSeriesApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant FactorResearchSeries applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant FactorResearchSeries applicability requires validated object parameters")
	}
	return true, "", nil
}
