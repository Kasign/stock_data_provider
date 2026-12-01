package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

const (
	NewsSearchParameterSchemaRef        = "doc/researchflow/schema/news-search-parameters-1.0.0.schema.json"
	NewsSearchParameterSchemaVersion    = "1.0.0"
	NewsSearchApplicabilityRuleRef      = "news.search_candidates.always"
	NewsSearchApplicabilityVersion      = "1.0.0"
	NewsFeedParameterSchemaRef          = "doc/researchflow/schema/news-feed-collection-parameters-1.0.0.schema.json"
	NewsFeedParameterSchemaVersion      = "1.0.0"
	NewsFeedApplicabilityRuleRef        = "news.feed_collection.configured_sources"
	NewsFeedApplicabilityVersion        = "1.0.0"
	QuantSMA20ParameterSchemaRef        = "doc/researchflow/schema/quant-sma20-parameters-1.0.0.schema.json"
	QuantSMA20ParameterSchemaVersion    = "1.0.0"
	QuantSMA20ApplicabilityRuleRef      = "quant.sma20.always"
	QuantSMA20ApplicabilityVersion      = "1.0.0"
	QuantFactorParameterSchemaRef       = "doc/researchflow/schema/quant-factor-parameters-1.0.0.schema.json"
	QuantFactorParameterSchemaVersion   = "1.0.0"
	QuantFactorApplicabilityRuleRef     = "quant.factor.always"
	QuantFactorApplicabilityVersion     = "1.0.0"
	QuantTrendParameterSchemaRef        = "doc/researchflow/schema/quant-trend-parameters-1.0.0.schema.json"
	QuantTrendParameterSchemaVersion    = "1.0.0"
	QuantTrendApplicabilityRuleRef      = "quant.trend.always"
	QuantTrendApplicabilityVersion      = "1.0.0"
	QuantRiskParameterSchemaRef         = "doc/researchflow/schema/quant-risk-parameters-1.0.0.schema.json"
	QuantRiskParameterSchemaVersion     = "1.0.0"
	QuantRiskApplicabilityRuleRef       = "quant.risk.always"
	QuantRiskApplicabilityVersion       = "1.0.0"
	QuantResearchParameterSchemaRef     = "doc/researchflow/schema/quant-research-parameters-1.0.0.schema.json"
	QuantResearchParameterSchemaVersion = "1.0.0"
)

var ErrUnsupportedNewsSearchApplicabilityRule = errors.New("unsupported News Search applicability rule")

const NewsSearchParameterSchemaDocument = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "urn:kasign:researchflow:news-search-parameters:1.0.0",
  "title": "News Search Parameters",
  "type": "object",
  "properties": {
    "query": {
      "type": "string",
      "minLength": 1,
      "pattern": "\\S"
    },
    "query_dimension": {
      "type": "string"
    },
    "limit": {
      "type": "integer",
      "minimum": 1,
      "maximum": 100
    }
  },
  "required": ["query", "limit"],
  "additionalProperties": false
}`

const NewsFeedParameterSchemaDocument = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "urn:kasign:researchflow:news-feed-collection-parameters:1.0.0",
  "title": "News Feed Collection Parameters",
  "type": "object",
  "properties": {},
  "additionalProperties": false
}`

type NewsSearchParameterSchemaRegistry struct{}

func (NewsSearchParameterSchemaRegistry) Get(ctx context.Context, ref string) (parameterschema.Definition, error) {
	if ctx == nil {
		return parameterschema.Definition{}, errors.New("News Search parameter schema context is required")
	}
	if err := ctx.Err(); err != nil {
		return parameterschema.Definition{}, err
	}
	if ref != NewsSearchParameterSchemaRef {
		return parameterschema.Definition{}, fmt.Errorf("%w: %s", parameterschema.ErrSchemaNotFound, ref)
	}
	return parameterschema.Definition{
		Ref: NewsSearchParameterSchemaRef, Version: NewsSearchParameterSchemaVersion,
		Document: json.RawMessage(NewsSearchParameterSchemaDocument),
	}, nil
}

type NewsSearchApplicabilityEvaluator struct{}

func (NewsSearchApplicabilityEvaluator) Evaluate(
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
	if rule.RuleRef != NewsSearchApplicabilityRuleRef || rule.RuleVersion != NewsSearchApplicabilityVersion {
		return false, "", fmt.Errorf("%w: %s@%s", ErrUnsupportedNewsSearchApplicabilityRule, rule.RuleRef, rule.RuleVersion)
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

const QuantSMA20ParameterSchemaDocument = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "urn:kasign:researchflow:quant-sma20-parameters:1.0.0",
  "title": "Quant SMA20 Parameters",
  "type": "object",
  "properties": {
    "symbol": {"type": "string", "pattern": "^[0-9]{6}\\.(SH|SZ|BJ)$"},
    "start_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
    "end_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
    "limit": {"type": "integer", "minimum": 20, "maximum": 1000}
  },
  "required": ["symbol", "start_date", "end_date", "limit"],
  "additionalProperties": false
}`

// QuantFactorParameterSchemaDocument 是 Quant Factor 参数的冻结定义。
// limit 下限取三因子中最小算法窗口（momentum_5d 的 6 bars）；逐因子的精确
// 最小样本数由 Quant Stage Adapter 与 Registry Entry 判定，Schema 只做粗筛。
const QuantFactorParameterSchemaDocument = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "urn:kasign:researchflow:quant-factor-parameters:1.0.0",
  "title": "Quant Factor Parameters",
  "type": "object",
  "properties": {
    "factor_code": {
      "type": "string",
      "enum": ["ma20_distance", "momentum_5d", "momentum_20d"]
    },
    "symbol": {"type": "string", "pattern": "^[0-9]{6}\\.(SH|SZ|BJ)$"},
    "start_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
    "end_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
    "limit": {"type": "integer", "minimum": 6, "maximum": 1000}
  },
  "required": ["factor_code", "symbol", "start_date", "end_date", "limit"],
  "additionalProperties": false
}`

// QuantTrendParameterSchemaDocument 是 Quant Trend 参数的冻结定义。
// limit 下限取 D1 周期集合的最长窗口（momentum_60d 的 61 bars）；方向判定周期
// 由决议固定，因此参数中不存在 window/period 字段，调用方无法改变周期集合。
const QuantTrendParameterSchemaDocument = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "urn:kasign:researchflow:quant-trend-parameters:1.0.0",
  "title": "Quant Trend Parameters",
  "type": "object",
  "properties": {
    "symbol": {"type": "string", "pattern": "^[0-9]{6}\\.(SH|SZ|BJ)$"},
    "start_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
    "end_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
    "limit": {"type": "integer", "minimum": 61, "maximum": 1000}
  },
  "required": ["symbol", "start_date", "end_date", "limit"],
  "additionalProperties": false
}`

// QuantRiskParameterSchemaDocument 是 Quant Risk 参数的冻结定义。
// 只描述"评估哪只证券的哪个交易日"：门禁没有可调阈值，参数不得承载任何规则覆盖项。
const QuantRiskParameterSchemaDocument = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "urn:kasign:researchflow:quant-risk-parameters:1.0.0",
  "title": "Quant Risk Parameters",
  "type": "object",
  "properties": {
    "symbol": {"type": "string", "pattern": "^[0-9]{6}\\.(SH|SZ|BJ)$"},
    "trade_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"}
  },
  "required": ["symbol", "trade_date"],
  "additionalProperties": false
}`

// QuantResearchParameterSchemaDocument 是 per-Stage 模板的参数信封定义（D1）。
// 四个 $defs 是四份既有子 Schema 约束关键字的逐字节复制，由契约测试锁定漂移。
// 校验器禁用外部 $ref，因此约束全部内联；每个 Stage 只收到自己 code 对应的子树。
const QuantResearchParameterSchemaDocument = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "urn:kasign:researchflow:quant-research-parameters:1.0.0",
  "title": "Quant Research Parameters (per-Stage envelope)",
  "description": "Per-Stage parameter envelope for the quant.research template (D1). The Worker delivers only the subtree addressed by each Stage code. The four $defs are byte-faithful copies of the constraint keywords (type/properties/required/additionalProperties) of quant-sma20/factor/trend/risk-parameters-1.0.0; a contract test fails on any drift. External $ref is disabled by the validator, so all constraints are inlined.",
  "type": "object",
  "properties": {
    "stages": {
      "type": "object",
      "properties": {
        "quant.sma20": {"$ref": "#/$defs/quantSMA20"},
        "quant.factor": {"$ref": "#/$defs/quantFactor"},
        "quant.trend": {"$ref": "#/$defs/quantTrend"},
        "quant.risk": {"$ref": "#/$defs/quantRisk"}
      },
      "required": ["quant.sma20", "quant.factor", "quant.trend", "quant.risk"],
      "additionalProperties": false
    }
  },
  "required": ["stages"],
  "additionalProperties": false,
  "$defs": {
    "quantSMA20": {
      "type": "object",
      "properties": {
        "symbol": {"type": "string", "pattern": "^[0-9]{6}\\.(SH|SZ|BJ)$"},
        "start_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
        "end_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
        "limit": {"type": "integer", "minimum": 20, "maximum": 1000}
      },
      "required": ["symbol", "start_date", "end_date", "limit"],
      "additionalProperties": false
    },
    "quantFactor": {
      "type": "object",
      "properties": {
        "factor_code": {
          "type": "string",
          "enum": ["ma20_distance", "momentum_5d", "momentum_20d"]
        },
        "symbol": {"type": "string", "pattern": "^[0-9]{6}\\.(SH|SZ|BJ)$"},
        "start_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
        "end_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
        "limit": {"type": "integer", "minimum": 6, "maximum": 1000}
      },
      "required": ["factor_code", "symbol", "start_date", "end_date", "limit"],
      "additionalProperties": false
    },
    "quantTrend": {
      "type": "object",
      "properties": {
        "symbol": {"type": "string", "pattern": "^[0-9]{6}\\.(SH|SZ|BJ)$"},
        "start_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
        "end_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"},
        "limit": {"type": "integer", "minimum": 61, "maximum": 1000}
      },
      "required": ["symbol", "start_date", "end_date", "limit"],
      "additionalProperties": false
    },
    "quantRisk": {
      "type": "object",
      "properties": {
        "symbol": {"type": "string", "pattern": "^[0-9]{6}\\.(SH|SZ|BJ)$"},
        "trade_date": {"type": "string", "pattern": "^[0-9]{4}-[0-9]{2}-[0-9]{2}$"}
      },
      "required": ["symbol", "trade_date"],
      "additionalProperties": false
    }
  }
}`

type ResearchflowParameterSchemaRegistry struct{}

func (ResearchflowParameterSchemaRegistry) Get(ctx context.Context, ref string) (parameterschema.Definition, error) {
	if ctx == nil {
		return parameterschema.Definition{}, errors.New("Researchflow parameter schema context is required")
	}
	if err := ctx.Err(); err != nil {
		return parameterschema.Definition{}, err
	}
	switch ref {
	case NewsSearchParameterSchemaRef:
		return NewsSearchParameterSchemaRegistry{}.Get(ctx, ref)
	case NewsFeedParameterSchemaRef:
		return parameterschema.Definition{
			Ref: NewsFeedParameterSchemaRef, Version: NewsFeedParameterSchemaVersion,
			Document: json.RawMessage(NewsFeedParameterSchemaDocument),
		}, nil
	case QuantSMA20ParameterSchemaRef:
		return parameterschema.Definition{
			Ref: QuantSMA20ParameterSchemaRef, Version: QuantSMA20ParameterSchemaVersion,
			Document: json.RawMessage(QuantSMA20ParameterSchemaDocument),
		}, nil
	case QuantFactorParameterSchemaRef:
		return parameterschema.Definition{
			Ref: QuantFactorParameterSchemaRef, Version: QuantFactorParameterSchemaVersion,
			Document: json.RawMessage(QuantFactorParameterSchemaDocument),
		}, nil
	case QuantTrendParameterSchemaRef:
		return parameterschema.Definition{
			Ref: QuantTrendParameterSchemaRef, Version: QuantTrendParameterSchemaVersion,
			Document: json.RawMessage(QuantTrendParameterSchemaDocument),
		}, nil
	case QuantRiskParameterSchemaRef:
		return parameterschema.Definition{
			Ref: QuantRiskParameterSchemaRef, Version: QuantRiskParameterSchemaVersion,
			Document: json.RawMessage(QuantRiskParameterSchemaDocument),
		}, nil
	case QuantResearchParameterSchemaRef:
		return parameterschema.Definition{
			Ref: QuantResearchParameterSchemaRef, Version: QuantResearchParameterSchemaVersion,
			Document: json.RawMessage(QuantResearchParameterSchemaDocument),
		}, nil
	default:
		return parameterschema.Definition{}, fmt.Errorf("%w: %s", parameterschema.ErrSchemaNotFound, ref)
	}
}

func NewParameterSchemaValidator() (*parameterschema.Validator, error) {
	return parameterschema.NewValidator(ResearchflowParameterSchemaRegistry{})
}

type QuantSMA20ApplicabilityEvaluator struct{}

func (QuantSMA20ApplicabilityEvaluator) Evaluate(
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
	if rule.RuleRef != QuantSMA20ApplicabilityRuleRef || rule.RuleVersion != QuantSMA20ApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant SMA20 applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant SMA20 applicability requires validated object parameters")
	}
	return true, "", nil
}

type QuantFactorApplicabilityEvaluator struct{}

func (QuantFactorApplicabilityEvaluator) Evaluate(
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
	if rule.RuleRef != QuantFactorApplicabilityRuleRef || rule.RuleVersion != QuantFactorApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant Factor applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant Factor applicability requires validated object parameters")
	}
	return true, "", nil
}

type QuantTrendApplicabilityEvaluator struct{}

func (QuantTrendApplicabilityEvaluator) Evaluate(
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
	if rule.RuleRef != QuantTrendApplicabilityRuleRef || rule.RuleVersion != QuantTrendApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant Trend applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant Trend applicability requires validated object parameters")
	}
	return true, "", nil
}

type QuantRiskApplicabilityEvaluator struct{}

func (QuantRiskApplicabilityEvaluator) Evaluate(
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
	if rule.RuleRef != QuantRiskApplicabilityRuleRef || rule.RuleVersion != QuantRiskApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported Quant Risk applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil {
		return false, "", errors.New("Quant Risk applicability requires validated object parameters")
	}
	return true, "", nil
}

type ResearchflowApplicabilityEvaluator struct{}

func (ResearchflowApplicabilityEvaluator) Evaluate(
	ctx context.Context,
	rule template.ApplicabilityRule,
	parameters json.RawMessage,
) (bool, string, error) {
	switch rule.RuleRef {
	case NewsSearchApplicabilityRuleRef:
		return (NewsSearchApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case QuantSMA20ApplicabilityRuleRef:
		return (QuantSMA20ApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case QuantFactorApplicabilityRuleRef:
		return (QuantFactorApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case QuantTrendApplicabilityRuleRef:
		return (QuantTrendApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case QuantRiskApplicabilityRuleRef:
		return (QuantRiskApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	case NewsFeedApplicabilityRuleRef:
		return (NewsFeedApplicabilityEvaluator{}).Evaluate(ctx, rule, parameters)
	default:
		return false, "", fmt.Errorf("unsupported Researchflow applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
}



type NewsFeedApplicabilityEvaluator struct{}

func (NewsFeedApplicabilityEvaluator) Evaluate(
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
	if rule.RuleRef != NewsFeedApplicabilityRuleRef || rule.RuleVersion != NewsFeedApplicabilityVersion {
		return false, "", fmt.Errorf("unsupported News Feed applicability rule: %s@%s", rule.RuleRef, rule.RuleVersion)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &object); err != nil || object == nil || len(object) != 0 {
		return false, "", errors.New("News Feed applicability requires an empty validated parameter object")
	}
	return true, "", nil
}
