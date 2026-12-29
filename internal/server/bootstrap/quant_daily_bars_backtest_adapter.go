package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

type quantDailyBarsBacktestDataPort interface {
	CreateDailyBarsBacktestSnapshot(context.Context, marketdatacontract.DailyBarsQuery, string) (marketdatacontract.DailyBarsBacktestSnapshotReferences, error)
	ReadAuthorizedDailyBarsBacktestSnapshot(context.Context, string, string, string) (marketdatacontract.DailyBarsBacktestSnapshot, error)
	ReadDailyBarsBacktestSnapshot(context.Context, string, string) (marketdatacontract.DailyBarsBacktestSnapshot, error)
}

type quantDailyBarsBacktestAdapter struct {
	data quantDailyBarsBacktestDataPort
}

func newQuantDailyBarsBacktestAdapter(data quantDailyBarsBacktestDataPort) (*quantDailyBarsBacktestAdapter, error) {
	if data == nil {
		return nil, errors.New("Quant backtest Data adapter requires Market Data module")
	}
	return &quantDailyBarsBacktestAdapter{data: data}, nil
}

// CreateDailyBarsBacktestSnapshot 将 Run 的 PIT 查询交给 Data，Server 不读取 Provider 或拼接行情。
func (a *quantDailyBarsBacktestAdapter) CreateDailyBarsBacktestSnapshot(ctx context.Context, request quantcontract.SnapshotCreateRequest) (quantcontract.SnapshotReferences, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantcontract.SnapshotReferences{}, errors.New("Quant backtest Snapshot creator unavailable")
	}
	cutoff := request.SystemAsOf.UTC()
	refs, err := a.data.CreateDailyBarsBacktestSnapshot(ctx, marketdatacontract.DailyBarsQuery{
		Symbol: request.Symbol, StartDate: request.StartDate, EndDate: request.EndDate, Limit: request.Limit,
		AdjustmentBasis: marketdatacontract.AdjustmentNone, SystemObservedAtCutoff: &cutoff,
		AllowedProviderCodes: append([]string(nil), request.AllowedProviderCodes...),
	}, "quant_analysis")
	if err != nil {
		return quantcontract.SnapshotReferences{}, fmt.Errorf("Data CreateDailyBarsBacktestSnapshot: %w", err)
	}
	return quantcontract.SnapshotReferences{SnapshotRef: refs.SnapshotRef, AuthorizationRef: refs.AuthorizationRef}, nil
}

// VerifyPersistedDailyBacktestOutput 重新读取 Data 原始快照，验证历史回测输出确实使用了对应 OHLC。
func (a *quantDailyBarsBacktestAdapter) VerifyPersistedDailyBacktestOutput(ctx context.Context, raw json.RawMessage) error {
	if a == nil || a.data == nil || ctx == nil {
		return errors.New("Quant backtest historical Snapshot verifier unavailable")
	}
	var output struct {
		SchemaVersion       string `json:"schema_version"`
		SnapshotRef         string `json:"snapshot_ref"`
		ManifestFingerprint string `json:"manifest_fingerprint"`
		PayloadFingerprint  string `json:"payload_fingerprint"`
		Symbol              string `json:"symbol"`
		StartDate           string `json:"start_date"`
		EndDate             string `json:"end_date"`
		SystemAsOf          string `json:"system_as_of"`
		AdjustmentBasis     string `json:"adjustment_basis"`
		CoverageEvidence struct {
			CalendarQualityStatus string   `json:"calendar_quality_status"`
			ExpectedTradingDays   int      `json:"expected_trading_days"`
			RequestedLimit        int      `json:"requested_limit"`
			MinimumRequiredBars   int      `json:"minimum_required_bars"`
			CoverageBasis         string   `json:"coverage_basis"`
			CoverageSufficient    bool     `json:"coverage_sufficient"`
			Warnings              []string `json:"warnings"`
		} `json:"coverage_evidence"`
		ExcludedBars []struct {
			TradeDate string `json:"trade_date"`
			SourceRef string `json:"source_ref"`
			Reason    string `json:"reason"`
		} `json:"excluded_bars"`
		Warmup              struct {
			Status                     string `json:"status"`
			StartDate                  string `json:"start_date"`
			EndDate                    string `json:"end_date"`
			TradingCalendarRef         string `json:"trading_calendar_ref"`
			CoverageTradingCalendarRef string `json:"coverage_trading_calendar_ref"`
			CalendarQualityStatus      string `json:"calendar_quality_status"`
			TradingDayCount            int    `json:"trading_day_count"`
			UsableBarCount             int    `json:"usable_bar_count"`
			ExcludedBarCount           int    `json:"excluded_bar_count"`
			CoverageEvidence           struct {
				CalendarQualityStatus string   `json:"calendar_quality_status"`
				ExpectedTradingDays   int      `json:"expected_trading_days"`
				RequestedLimit        int      `json:"requested_limit"`
				MinimumRequiredBars   int      `json:"minimum_required_bars"`
				CoverageBasis         string   `json:"coverage_basis"`
				CoverageSufficient    bool     `json:"coverage_sufficient"`
				Warnings              []string `json:"warnings"`
			} `json:"coverage_evidence"`
			Warnings []string `json:"warnings"`
		} `json:"warmup"`
		Result struct {
			Daily []struct {
				TradeDate string `json:"trade_date"`
				Close     string `json:"close"`
			} `json:"daily"`
			Trades []struct {
				TradeDate     string `json:"trade_date"`
				ReferenceOpen string `json:"reference_open"`
			} `json:"trades"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &output); err != nil {
		return fmt.Errorf("decode persisted daily backtest output: %w", err)
	}
	if output.SchemaVersion != "1.1.0" {
		return errors.New("persisted daily backtest output schema version is unsupported")
	}
	if output.SnapshotRef == "" || output.ManifestFingerprint == "" || output.PayloadFingerprint == "" ||
		output.Symbol == "" || output.StartDate == "" || output.EndDate == "" || output.SystemAsOf == "" ||
		output.AdjustmentBasis != "none" || len(output.Result.Daily) == 0 {
		return errors.New("persisted daily backtest snapshot evidence is incomplete")
	}
	snapshot, err := a.data.ReadDailyBarsBacktestSnapshot(ctx, output.SnapshotRef, "quant_analysis")
	if err != nil {
		return fmt.Errorf("reauthorize and read original Data Snapshot: %w", err)
	}
	if err := snapshot.Verify(); err != nil {
		return fmt.Errorf("original Data Snapshot verification failed: %w", err)
	}
	m := snapshot.Manifest
	if m.SnapshotRef != output.SnapshotRef || m.ManifestFingerprint != output.ManifestFingerprint ||
		snapshot.PayloadFingerprint != output.PayloadFingerprint || m.Symbol != output.Symbol ||
		m.StartDate != output.StartDate || m.EndDate != output.EndDate ||
		m.SystemAsOf != output.SystemAsOf || string(m.AdjustmentBasis) != output.AdjustmentBasis {
		return errors.New("persisted daily backtest output does not match its original Data Snapshot")
	}
	warmup := snapshot.Payload.Warmup
	coverage := warmup.CoverageEvidence
	if output.Warmup.Status != warmup.Status ||
		output.Warmup.StartDate != warmup.StartDate || output.Warmup.EndDate != warmup.EndDate ||
		output.Warmup.TradingCalendarRef != warmup.TradingCalendarRef ||
		output.Warmup.CoverageTradingCalendarRef != warmup.CoverageTradingCalendarRef ||
		output.Warmup.CalendarQualityStatus != string(warmup.CalendarQualityStatus) ||
		output.Warmup.TradingDayCount != len(warmup.TradingDates) ||
		output.Warmup.UsableBarCount != len(warmup.Bars) ||
		output.Warmup.ExcludedBarCount != len(warmup.ExcludedBars) ||
		output.Warmup.CoverageEvidence.CalendarQualityStatus != string(coverage.CalendarQualityStatus) ||
		output.Warmup.CoverageEvidence.ExpectedTradingDays != coverage.ExpectedTradingDays ||
		output.Warmup.CoverageEvidence.RequestedLimit != coverage.RequestedLimit ||
		output.Warmup.CoverageEvidence.MinimumRequiredBars != coverage.MinimumRequiredBars ||
		output.Warmup.CoverageEvidence.CoverageBasis != coverage.CoverageBasis ||
		output.Warmup.CoverageEvidence.CoverageSufficient != coverage.CoverageSufficient ||
		!reflect.DeepEqual(output.Warmup.CoverageEvidence.Warnings, coverage.Warnings) ||
		!reflect.DeepEqual(output.Warmup.Warnings, warmup.Warnings) {
		return errors.New("persisted daily backtest warm-up summary does not match its original Data Snapshot")
	}
	coverage := snapshot.Payload.CoverageEvidence
	if output.CoverageEvidence.CalendarQualityStatus != string(coverage.CalendarQualityStatus) ||
		output.CoverageEvidence.ExpectedTradingDays != coverage.ExpectedTradingDays ||
		output.CoverageEvidence.RequestedLimit != coverage.RequestedLimit ||
		output.CoverageEvidence.MinimumRequiredBars != coverage.MinimumRequiredBars ||
		output.CoverageEvidence.CoverageBasis != coverage.CoverageBasis ||
		output.CoverageEvidence.CoverageSufficient != coverage.CoverageSufficient ||
		!reflect.DeepEqual(output.CoverageEvidence.Warnings, coverage.Warnings) {
		return errors.New("persisted daily backtest coverage evidence does not match its original Data Snapshot")
	}
	if len(output.ExcludedBars) != len(snapshot.Payload.ExcludedBars) {
		return errors.New("persisted daily backtest excluded-date evidence does not match its original Data Snapshot")
	}
	for index, excluded := range output.ExcludedBars {
		original := snapshot.Payload.ExcludedBars[index]
		if excluded.TradeDate != original.TradeDate || excluded.SourceRef != original.SourceRef || excluded.Reason != original.Reason {
			return fmt.Errorf("persisted daily backtest excluded-date evidence %d does not match its original Data Snapshot", index)
		}
	}
	if len(output.Result.Daily) != len(snapshot.Payload.Bars) {
		return errors.New("persisted daily backtest equity ledger does not cover the original Data Snapshot")
	}
	type dailyBarPrices struct {
		open  string
		close string
	}
	bars := make(map[string]dailyBarPrices, len(snapshot.Payload.Bars))
	for _, bar := range snapshot.Payload.Bars {
		bars[bar.TradeDate] = dailyBarPrices{open: bar.Open, close: bar.Close}
	}
	// 每日账本必须按原快照顺序逐日一一对应；仅比较数量和日期集合会漏掉重复日期替换缺失日期的问题。
	for index, point := range output.Result.Daily {
		bar := snapshot.Payload.Bars[index]
		if point.TradeDate != bar.TradeDate || point.Close != bar.Close {
			return fmt.Errorf("daily backtest row %d does not match original Data Snapshot date or close", index)
		}
	}
	for _, trade := range output.Result.Trades {
		bar, ok := bars[trade.TradeDate]
		if !ok || trade.ReferenceOpen != bar.open {
			return fmt.Errorf("daily backtest reference open on %s does not match original Data Snapshot", trade.TradeDate)
		}
	}
	return nil
}

// ReadAuthorizedDailyBarsBacktestSnapshot 只做契约映射；数据真实性和指纹由 Data Snapshot.Verify 负责。
func (a *quantDailyBarsBacktestAdapter) ReadAuthorizedDailyBarsBacktestSnapshot(ctx context.Context, snapshotRef, authorizationRef, purpose string) (quantcontract.DailyBarsBacktestSnapshot, error) {
	if a == nil || a.data == nil || ctx == nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, errors.New("Quant backtest Snapshot reader unavailable")
	}
	s, err := a.data.ReadAuthorizedDailyBarsBacktestSnapshot(ctx, snapshotRef, authorizationRef, purpose)
	if err != nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, fmt.Errorf("Data ReadAuthorizedDailyBarsBacktestSnapshot: %w", err)
	}
	if err = s.Verify(); err != nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, fmt.Errorf("Data returned invalid backtest Snapshot: %w", err)
	}
	m := s.Manifest
	if m.SnapshotRef != snapshotRef || m.PurposeCode != purpose {
		return quantcontract.DailyBarsBacktestSnapshot{}, errors.New("Data backtest Snapshot identity mismatch")
	}
	payloadJSON, err := json.Marshal(s.Payload)
	if err != nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, err
	}
	var payload quantcontract.DailyBarsBacktestPayload
	if err := json.Unmarshal(payloadJSON, &payload); err != nil {
		return quantcontract.DailyBarsBacktestSnapshot{}, fmt.Errorf("decode Data backtest Payload contract: %w", err)
	}
	if payload.SchemaVersion != quantcontract.DailyBarsBacktestPayloadSchemaVersion ||
		payload.PayloadKind != quantcontract.DailyBarsBacktestPayloadKind {
		return quantcontract.DailyBarsBacktestSnapshot{}, errors.New("Data backtest Payload schema identity mismatch")
	}
	sources := make([]quantcontract.DailyBarsBacktestSource, len(m.Sources))
	for i, v := range m.Sources {
		var version *string
		if v.SourceVersion != nil {
			x := *v.SourceVersion
			version = &x
		}
		sources[i] = quantcontract.DailyBarsBacktestSource{SourceRef: v.SourceRef, SourceVersion: version, ProviderInterfaceVersion: v.ProviderInterfaceVersion}
	}
	return quantcontract.DailyBarsBacktestSnapshot{
		SnapshotRef: m.SnapshotRef, ManifestFingerprint: m.ManifestFingerprint, ManifestSchemaVersion: m.SchemaVersion, PayloadSchemaVersion: s.Payload.SchemaVersion,
		PayloadKind: s.Payload.PayloadKind, CallerRef: m.CallerRef, PurposeCode: m.PurposeCode, Symbol: m.Symbol,
		StartDate: m.StartDate, EndDate: m.EndDate, AdjustmentBasis: string(m.AdjustmentBasis), SystemAsOf: m.SystemAsOf,
		Sources: sources, PayloadFingerprint: s.PayloadFingerprint, Payload: payload,
	}, nil
}

var _ quantcontract.DailyBarsBacktestSnapshotCreator = (*quantDailyBarsBacktestAdapter)(nil)
var _ quantcontract.DailyBarsBacktestSnapshotReader = (*quantDailyBarsBacktestAdapter)(nil)
