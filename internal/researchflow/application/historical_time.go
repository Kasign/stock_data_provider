package application

import (
	"encoding/json"
	"fmt"
	"time"

	platformtime "example.com/stock-analysis-flow/internal/platform/time"
)

const (
	historicalReportResearchTemplateRef = "report.research"
	historicalQuantResearchTemplateRef  = "quant.research"
)

type historicalResearchParameterEnvelope struct {
	Stages map[string]json.RawMessage `json:"stages"`
}

type historicalResearchRiskParameters struct {
	TradeDate string `json:"trade_date"`
}

func resolveHistoricalResearchSystemAsOf(templateRef string, parameters json.RawMessage) (time.Time, bool, error) {
	if templateRef != historicalReportResearchTemplateRef && templateRef != historicalQuantResearchTemplateRef {
		return time.Time{}, false, nil
	}
	var envelope historicalResearchParameterEnvelope
	if err := json.Unmarshal(parameters, &envelope); err != nil {
		return time.Time{}, true, fmt.Errorf("decode stage parameters: %w", err)
	}
	rawRisk := envelope.Stages["quant.risk"]
	if len(rawRisk) == 0 {
		return time.Time{}, true, fmt.Errorf("quant.risk.trade_date is required")
	}
	var risk historicalResearchRiskParameters
	if err := json.Unmarshal(rawRisk, &risk); err != nil {
		return time.Time{}, true, fmt.Errorf("decode quant.risk parameters: %w", err)
	}
	cutoff, err := platformtime.EndOfDayUTC(risk.TradeDate, "Asia/Shanghai")
	if err != nil {
		return time.Time{}, true, err
	}
	return cutoff, true, nil
}
