package bootstrap

import (
	"encoding/json"
	"testing"
)

func TestValidateDailyBacktestQualitySummaryKeepsStatusConsistentWithCoverage(t *testing.T) {
	tests := []struct {
		name    string
		summary dailyBacktestQualitySummaryValidation
		wantErr bool
	}{
		{
			name: "valid complete coverage",
			summary: dailyBacktestQualitySummaryValidation{
				Status: "valid", TradingDays: 20, TradeCount: 2,
				CoverageSufficient: true, Warnings: []string{},
			},
		},
		{
			name: "valid status with insufficient coverage",
			summary: dailyBacktestQualitySummaryValidation{
				Status: "valid", TradingDays: 20, TradeCount: 2,
				CoverageSufficient: false, Warnings: []string{},
			},
			wantErr: true,
		},
		{
			name: "valid status with excluded bars",
			summary: dailyBacktestQualitySummaryValidation{
				Status: "valid", TradingDays: 20, TradeCount: 2, ExcludedBarCount: 1,
				CoverageSufficient: true, Warnings: []string{},
			},
			wantErr: true,
		},
		{
			name: "degraded status preserves partial coverage",
			summary: dailyBacktestQualitySummaryValidation{
				Status: "degraded", TradingDays: 20, TradeCount: 2, ExcludedBarCount: 1,
				CoverageSufficient: false, Warnings: []string{"部分行情被排除"},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw, err := json.Marshal(test.summary)
			if err != nil {
				t.Fatal(err)
			}
			err = validateDailyBacktestQualitySummary(raw)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateDailyBacktestQualitySummary() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}


func TestDailyBacktestOutputRegistryRetainsLegacyAndCurrentVersions(t *testing.T) {
	legacy := DailyBacktestOutputLegacyDescriptor()
	current := DailyBacktestOutputDescriptor()
	if legacy.Version != "1.0.0" || current.Version != "1.1.0" ||
		len(legacy.Entries) != 1 || len(current.Entries) != 1 {
		t.Fatalf("unexpected backtest output registry versions: legacy=%+v current=%+v", legacy, current)
	}
	if legacy.Entries[0].SchemaVersion != "1.0.0" ||
		legacy.Entries[0].PayloadSchemaRef != "doc/quant/schema/QNT-QSR-007-daily-backtest-stage-output-1.0.0.schema.json" ||
		current.Entries[0].SchemaVersion != "1.1.0" ||
		current.Entries[0].PayloadSchemaRef != "doc/quant/schema/QNT-QSR-007-daily-backtest-stage-output-1.1.0.schema.json" {
		t.Fatalf("legacy and current schema bindings must remain immutable: legacy=%+v current=%+v", legacy, current)
	}
}
