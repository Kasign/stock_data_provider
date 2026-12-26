package stage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/quant/backtest"
)

const (
	DailyBacktestStageCode     = "quant.backtest"
	DailyBacktestOutputType    = "quant.daily_backtest"
	DailyBacktestSchemaVersion = "1.0.0"
)

var dailyBacktestDecimalPattern = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)

// DailyBacktestSource 保留回测输入的行情来源证据。
type DailyBacktestSource struct {
	SourceRef                string  `json:"source_ref"`
	SourceVersion            *string `json:"source_version,omitempty"`
	ProviderInterfaceVersion string  `json:"provider_interface_version"`
}

// DailyBacktestCoverage 保存回测输入的覆盖证据。
type DailyBacktestCoverage struct {
	CalendarQualityStatus string   `json:"calendar_quality_status"`
	ExpectedTradingDays   int      `json:"expected_trading_days"`
	RequestedLimit        int      `json:"requested_limit"`
	MinimumRequiredBars   int      `json:"minimum_required_bars"`
	CoverageBasis         string   `json:"coverage_basis"`
	CoverageSufficient    bool     `json:"coverage_sufficient"`
	Warnings              []string `json:"warnings"`
}

// DailyBacktestExcludedBar 记录未进入回测的日线及排除原因。
type DailyBacktestExcludedBar struct {
	TradeDate string `json:"trade_date,omitempty"`
	SourceRef string `json:"source_ref,omitempty"`
	Reason    string `json:"reason"`
}

// DailyBacktestOutput 是一次完整日线模拟的持久化结果，不把快照输入误报成 Quant Result。
type DailyBacktestOutput struct {
	SchemaVersion       string                     `json:"schema_version"`
	RunRef              string                     `json:"run_ref"`
	StrategyRef         string                     `json:"strategy_ref"`
	StrategyVersion     uint64                     `json:"strategy_version"`
	Symbol              string                     `json:"symbol"`
	StartDate           string                     `json:"start_date"`
	EndDate             string                     `json:"end_date"`
	SystemAsOf          string                     `json:"system_as_of"`
	SnapshotRef         string                     `json:"snapshot_ref"`
	ManifestFingerprint string                     `json:"manifest_fingerprint"`
	PayloadFingerprint  string                     `json:"payload_fingerprint"`
	Sources             []DailyBacktestSource      `json:"sources"`
	AdjustmentBasis     string                     `json:"adjustment_basis"`
	QualityStatus       string                     `json:"quality_status"`
	CoverageEvidence    DailyBacktestCoverage      `json:"coverage_evidence"`
	ExcludedBars        []DailyBacktestExcludedBar `json:"excluded_bars"`
	Warnings            []string                   `json:"warnings"`
	Config              backtest.Config            `json:"config"`
	Result              backtest.Result            `json:"result"`
}

// ValidateDailyBacktestOutputJSON 校验回测输出身份、输入指纹和模拟账本的基本一致性。
func ValidateDailyBacktestOutputJSON(raw json.RawMessage) error {
	if len(raw) == 0 || !json.Valid(raw) {
		return errors.New("daily backtest output must be valid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var output DailyBacktestOutput
	if err := decoder.Decode(&output); err != nil {
		return fmt.Errorf("decode daily backtest output: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("daily backtest output contains trailing JSON")
	}
	if output.SchemaVersion != DailyBacktestSchemaVersion ||
		strings.TrimSpace(output.RunRef) == "" || strings.TrimSpace(output.StrategyRef) == "" ||
		output.StrategyVersion == 0 || !validDailyBacktestSymbol(output.Symbol) ||
		!validDailyBacktestDate(output.StartDate) || !validDailyBacktestDate(output.EndDate) ||
		output.StartDate > output.EndDate || !validDailyBacktestUTC(output.SystemAsOf) ||
		strings.TrimSpace(output.SnapshotRef) == "" ||
		strings.TrimSpace(output.ManifestFingerprint) == "" ||
		strings.TrimSpace(output.PayloadFingerprint) == "" ||
		output.AdjustmentBasis != "none" ||
		(output.QualityStatus != "valid" && output.QualityStatus != "degraded") ||
		(output.QualityStatus == "valid" && (!output.CoverageEvidence.CoverageSufficient || len(output.ExcludedBars) > 0)) ||
		output.Sources == nil || len(output.Sources) == 0 || output.ExcludedBars == nil || output.Warnings == nil || output.CoverageEvidence.Warnings == nil ||
		strings.TrimSpace(output.CoverageEvidence.CoverageBasis) == "" {
		return errors.New("daily backtest output identity or input evidence is invalid")
	}
	for _, source := range output.Sources {
		if strings.TrimSpace(source.SourceRef) == "" {
			return errors.New("daily backtest source provenance is invalid")
		}
	}
	if len(output.Result.Daily) == 0 || output.Result.Trades == nil ||
		output.Result.DecisionOutcomes == nil || output.Result.Limitations == nil ||
		output.Result.ExecutionModel != "next_available_trading_day_open_plus_slippage" ||
		output.Result.AdjustmentBasis != "none_raw_price_return" {
		return errors.New("daily backtest ledger is incomplete")
	}
	previousDate := ""
	for _, point := range output.Result.Daily {
		if !validDailyBacktestDate(point.TradeDate) || point.TradeDate <= previousDate ||
			!dailyBacktestDecimalPattern.MatchString(point.Cash) ||
			!dailyBacktestDecimalPattern.MatchString(point.Close) ||
			!dailyBacktestDecimalPattern.MatchString(point.MarketValue) ||
			!dailyBacktestDecimalPattern.MatchString(point.Equity) {
			return errors.New("daily backtest equity ledger is invalid")
		}
		previousDate = point.TradeDate
	}
	if output.Result.Daily[0].TradeDate < output.StartDate ||
		output.Result.Daily[len(output.Result.Daily)-1].TradeDate > output.EndDate {
		return errors.New("daily backtest ledger exceeds the requested date range")
	}
	if err := validateDailyBacktestLedger(output.Config, output.Result); err != nil {
		return fmt.Errorf("daily backtest ledger reconciliation failed: %w", err)
	}
	return nil
}

// validateDailyBacktestLedger 委托给回测领域复算，避免 Stage 另存一套资金舍入逻辑。
func validateDailyBacktestLedger(config backtest.Config, result backtest.Result) error {
	return backtest.ValidateResultLedger(config, result)
}

func validDailyBacktestDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validDailyBacktestUTC(value string) bool {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	return err == nil && strings.HasSuffix(value, "Z") && parsed.UTC().Format(time.RFC3339Nano) == value
}

func validDailyBacktestSymbol(value string) bool {
	if len(value) != 9 || value[6] != '.' {
		return false
	}
	for _, digit := range value[:6] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	suffix := value[7:]
	return suffix == "SH" || suffix == "SZ" || suffix == "BJ"
}
