package bootstrap

import (
	"encoding/json"
	"errors"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// DailyBacktestOutputDescriptor 发布日线回测 Stage 的唯一输出校验定义。
func DailyBacktestOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{
		Version: "1.0.0",
		Entries: []stageport.OutputEntry{{
			StageCode: QuantDailyBacktestStageCode,
			OutputType: quantstage.DailyBacktestOutputType,
			SchemaVersion: quantstage.DailyBacktestSchemaVersion,
			PayloadSchemaRef: "doc/quant/schema/QNT-QSR-007-daily-backtest-stage-output-1.0.0.schema.json",
			QualitySummarySchemaRef: "doc/quant/schema/QNT-QSR-007-daily-backtest-quality-summary-1.0.0.schema.json",
			PayloadValidator: stageport.PayloadValidator(func(value json.RawMessage) error {
				return quantstage.ValidateDailyBacktestOutputJSON(value)
			}),
			QualitySummaryValidator: stageport.PayloadValidator(func(value json.RawMessage) error {
				return validateDailyBacktestQualitySummary(value)
			}),
		}},
	}
}

type dailyBacktestQualitySummaryValidation struct {
	Status             string   `json:"status"`
	TradingDays        int      `json:"trading_days"`
	TradeCount         int      `json:"trade_count"`
	ExcludedBarCount   int      `json:"excluded_bar_count"`
	CoverageSufficient bool     `json:"coverage_sufficient"`
	Warnings           []string `json:"warnings"`
}

func validateDailyBacktestQualitySummary(raw json.RawMessage) error {
	var summary dailyBacktestQualitySummaryValidation
	if err := json.Unmarshal(raw, &summary); err != nil {
		return err
	}
	if (summary.Status != "valid" && summary.Status != "degraded") ||
		summary.TradingDays < 1 || summary.TradeCount < 0 || summary.ExcludedBarCount < 0 {
		return errors.New("daily backtest quality summary is invalid")
	}
	return nil
}
