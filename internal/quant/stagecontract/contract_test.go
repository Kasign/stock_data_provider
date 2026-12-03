package stagecontract

import (
	"testing"

	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
)

func TestStageIdentityContractMatchesQuantAuthority(t *testing.T) {
	if SMA20StageCode != quantstage.SMA20StageCode ||
		FactorOutputType != quantstage.FactorOutputType ||
		TrendSchemaVersion != quantstage.TrendSchemaVersion ||
		RiskOutputType != quantstage.RiskOutputType {
		t.Fatal("stage identity constants drifted from quant/stage authority")
	}
}
