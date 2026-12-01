package stagecontract

import (
	"testing"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
)

func TestStageContractAliasesMatchAuthority(t *testing.T) {
	if SMA20StageCode != quantstage.SMA20StageCode ||
		FactorOutputType != quantstage.FactorOutputType ||
		TrendSchemaVersion != quantstage.TrendSchemaVersion ||
		RiskOutputType != quantstage.RiskOutputType ||
		QuantProviderCode != quantstage.QuantProviderCode {
		t.Fatal("stage identity constants drifted from quant/stage authority")
	}
}

func TestStageValidatorsArePresent(t *testing.T) {
	if ValidateSMA20OutputJSON == nil || ValidateSMA20QualitySummaryJSON == nil ||
		ValidateFactorStageOutputJSON == nil || ValidateFactorQualitySummaryJSON == nil ||
		ValidateTrendStageOutputJSON == nil || ValidateTrendQualitySummaryJSON == nil ||
		ValidateRiskStageOutputJSON == nil || ValidateRiskQualitySummaryJSON == nil {
		t.Fatal("all validator aliases must be non-nil")
	}
}
