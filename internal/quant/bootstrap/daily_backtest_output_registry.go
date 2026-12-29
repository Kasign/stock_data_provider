package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// DailyBacktestOutputDescriptor 发布日线回测 Stage 的唯一输出校验定义。
func DailyBacktestOutputDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{
		Version: "1.1.0",
		Entries: []stageport.OutputEntry{{
			StageCode:               QuantDailyBacktestStageCode,
			OutputType:              quantstage.DailyBacktestOutputType,
			SchemaVersion:           quantstage.DailyBacktestSchemaVersion,
			PayloadSchemaRef:        "doc/quant/schema/QNT-QSR-007-daily-backtest-stage-output-1.1.0.schema.json",
			QualitySummarySchemaRef: "doc/quant/schema/QNT-QSR-007-daily-backtest-quality-summary-1.0.0.schema.json",
			PayloadValidator: stageport.PayloadValidator(func(value json.RawMessage) error {
				return validateDailyBacktestOutputSchemaVersion(value, "1.1.0")
			}),
			QualitySummaryValidator: stageport.PayloadValidator(func(value json.RawMessage) error {
				return validateDailyBacktestQualitySummary(value)
			}),
		}},
	}
}

// DailyBacktestOutputLegacyDescriptor 保留旧版 1.0.0 Registry，供历史 Run 读取不可变输出。
func DailyBacktestOutputLegacyDescriptor() stageport.OutputRegistryDescriptor {
	return stageport.OutputRegistryDescriptor{
		Version: "1.0.0",
		Entries: []stageport.OutputEntry{{
			StageCode:               QuantDailyBacktestStageCode,
			OutputType:              quantstage.DailyBacktestOutputType,
			SchemaVersion:           "1.0.0",
			PayloadSchemaRef:        "doc/quant/schema/QNT-QSR-007-daily-backtest-stage-output-1.0.0.schema.json",
			QualitySummarySchemaRef: "doc/quant/schema/QNT-QSR-007-daily-backtest-quality-summary-1.0.0.schema.json",
			PayloadValidator: stageport.PayloadValidator(func(value json.RawMessage) error {
				return validateDailyBacktestOutputSchemaVersion(value, "1.0.0")
			}),
			QualitySummaryValidator: stageport.PayloadValidator(func(value json.RawMessage) error {
				return validateDailyBacktestQualitySummary(value)
			}),
		}},
	}
}

func validateDailyBacktestOutputSchemaVersion(raw json.RawMessage, expected string) error {
	var header struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return err
	}
	if header.SchemaVersion != expected {
		return errors.New("daily backtest output schema version does not match its registry entry")
	}
	return quantstage.ValidateDailyBacktestOutputJSON(raw)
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
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var summary dailyBacktestQualitySummaryValidation
	if err := decoder.Decode(&summary); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("daily backtest quality summary contains trailing JSON")
	}
	if (summary.Status != "valid" && summary.Status != "degraded") ||
		summary.TradingDays < 1 || summary.TradeCount < 0 || summary.ExcludedBarCount < 0 || summary.Warnings == nil ||
		(summary.Status == "valid" && (!summary.CoverageSufficient || summary.ExcludedBarCount > 0)) {
		return errors.New("daily backtest quality summary is invalid")
	}
	return nil
}
