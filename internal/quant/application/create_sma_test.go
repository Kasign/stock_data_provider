package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/metric"
	"example.com/stock-analysis-flow/internal/quant/registry"
	"example.com/stock-analysis-flow/internal/quant/result"
)

type createSMASnapshotReader struct {
	snapshot CloseSeriesSnapshot
	err      error
	calls    int
}

func (reader *createSMASnapshotReader) ReadAuthorizedCloseSeriesSnapshot(ctx context.Context, snapshotRef, authorizationRef, purposeCode string) (CloseSeriesSnapshot, error) {
	reader.calls++
	if err := ctx.Err(); err != nil {
		return CloseSeriesSnapshot{}, err
	}
	if snapshotRef == "" || authorizationRef == "" || purposeCode != smaPurposeCode {
		return CloseSeriesSnapshot{}, ErrInvalidCreateSMARequest
	}
	if reader.err != nil {
		return CloseSeriesSnapshot{}, reader.err
	}
	return reader.snapshot, nil
}

type createSMARecordingRepository struct {
	inner   *result.MemoryRepository
	records []result.Record
}

func (repository *createSMARecordingRepository) Save(ctx context.Context, record result.Record) error {
	if err := repository.inner.Save(ctx, record); err != nil {
		return err
	}
	repository.records = append(repository.records, record)
	return nil
}

func TestCreateSMAServicePersistsExactSnapshotBoundResult(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	reader := &createSMASnapshotReader{snapshot: snapshot}
	repository := &createSMARecordingRepository{inner: result.NewMemoryRepository()}
	service := newTestCreateSMAService(t, reader, repository, now)
	request := validCreateSMARequest()

	first, err := service.Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	second, err := service.Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("Execute() repeated error = %v", err)
	}
	if first.Manifest.ResultID != second.Manifest.ResultID || len(repository.records) != 2 {
		t.Fatalf("repeated Execute() result IDs or writes differ: first=%+v second=%+v writes=%d", first, second, len(repository.records))
	}
	if first.Manifest.ResultType != "indicator" || first.Manifest.Scope != "stock" || first.Manifest.SecurityID != snapshot.Symbol ||
		first.Manifest.TradeDate != snapshot.Bars[len(snapshot.Bars)-1].TradeDate || first.Manifest.SystemAsOf != snapshot.SystemAsOf ||
		len(first.Manifest.InputSnapshotRefs) != 1 || first.Manifest.InputSnapshotRefs[0] != snapshot.SnapshotRef {
		t.Fatalf("persisted SMA manifest is not bound to the source Snapshot: %+v", first)
	}
	var payload struct {
		IndicatorCode string          `json:"indicator_code"`
		Metrics       []metric.Metric `json:"metrics"`
	}
	if err := json.Unmarshal(repository.records[0].Payload, &payload); err != nil {
		t.Fatalf("decode persisted Indicator payload: %v", err)
	}
	if payload.IndicatorCode != "sma" || len(payload.Metrics) != 1 ||
		string(payload.Metrics[0].Value) != "\"0.105\"" ||
		payload.Metrics[0].MetricStatus != metric.StatusAvailable ||
		payload.Metrics[0].SampleCount == nil || *payload.Metrics[0].SampleCount != 20 ||
		string(first.Metric.Value) != "\"0.105\"" || first.ObservedBars != 20 || first.SnapshotRef != snapshot.SnapshotRef {
		t.Fatalf("persisted SMA Metric = %+v, want exact 0.105 with 20 bars", payload)
	}
}

func TestCreateSMAServiceCoverageUsesRequestedLimitAsDenominator(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	snapshot.Coverage.ExpectedTradingDays = 42
	snapshot.Coverage.RequestedLimit = 20
	snapshot.Coverage.MinimumRequiredBars = 13
	reader := &createSMASnapshotReader{snapshot: snapshot}
	service := newTestCreateSMAService(t, reader, result.NewMemoryRepository(), now)
	execution, err := service.Execute(context.Background(), validCreateSMARequest())
	if err != nil {
		t.Fatalf("complete 20-bar request must pass a wider date-range denominator: %v", err)
	}
	if execution.ObservedBars != 20 {
		t.Fatalf("ObservedBars = %d, want 20", execution.ObservedBars)
	}
}

func TestCreateSMAServicePersistsInsufficientDataForMissingBarsWithinRequestedLimit(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	snapshot.Bars = snapshot.Bars[:19]
	snapshot.Coverage.ExpectedTradingDays = 42
	snapshot.Coverage.RequestedLimit = 20
	snapshot.Coverage.MinimumRequiredBars = 13
	reader := &createSMASnapshotReader{snapshot: snapshot}
	repository := &createSMARecordingRepository{inner: result.NewMemoryRepository()}
	service := newTestCreateSMAService(t, reader, repository, now)
	execution, err := service.Execute(context.Background(), validCreateSMARequest())
	if err != nil {
		t.Fatalf("19 of 20 requested bars should produce an insufficient_data result, not block the Stage: %v", err)
	}
	if execution.Metric.MetricStatus != metric.StatusInsufficientData ||
		execution.Manifest.ResultStatus != "insufficient_data" ||
		execution.ObservedBars != 19 || len(repository.records) != 1 {
		t.Fatalf("partial coverage result = %+v persisted=%d, want insufficient_data with 19 bars and one persisted result",
			execution, len(repository.records))
	}
}

func TestCreateSMAServiceAllowsRequestedEndDateAfterCutoffWhenBarsAreHistorical(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	// 查询窗口允许延伸到未来；真正参与计算的每根日线仍必须不晚于研究截止日。
	snapshot.EndDate = "2026-12-30"
	service := newTestCreateSMAService(t, &createSMASnapshotReader{snapshot: snapshot},
		result.NewMemoryRepository(), now)
	if _, err := service.Execute(context.Background(), validCreateSMARequest()); err != nil {
		t.Fatalf("historical bars inside cutoff must be accepted even when requested EndDate is later: %v", err)
	}
}

func TestCreateSMAServiceUsesLastObservedTradingDateWhenQueryEndsOnNonTradingDay(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	snapshot.EndDate = "2026-10-21"
	reader := &createSMASnapshotReader{snapshot: snapshot}
	repository := &createSMARecordingRepository{inner: result.NewMemoryRepository()}
	service := newTestCreateSMAService(t, reader, repository, now)
	execution, err := service.Execute(context.Background(), validCreateSMARequest())
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if execution.Manifest.TradeDate != "2026-10-20" {
		t.Fatalf("TradeDate = %q, want last observed trading date 2026-10-20", execution.Manifest.TradeDate)
	}
}

func TestCreateSMAServiceRejectsSnapshotRunAsOfMismatch(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	reader := &createSMASnapshotReader{snapshot: validCreateSMASnapshot()}
	service := newTestCreateSMAService(t, reader, result.NewMemoryRepository(), now)
	request := validCreateSMARequest()
	request.SystemAsOf = request.SystemAsOf.Add(time.Minute)
	_, err := service.Execute(context.Background(), request)
	if !errors.Is(err, ErrSMASnapshotQuality) {
		t.Fatalf("Execute() error = %v, want ErrSMASnapshotQuality", err)
	}
	assertOptionalReasonCode(t, err, ReasonInputPITUnavailable)
}

func TestCreateSMAServiceRejectsDegradedAndIncompleteSnapshot(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name       string
		mutate     func(*CloseSeriesSnapshot)
		wantReason string
	}{
		{"degraded", func(snapshot *CloseSeriesSnapshot) { snapshot.QualityStatus = "degraded" }, ReasonInputQualityInvalid},
		{"calendar", func(snapshot *CloseSeriesSnapshot) { snapshot.Coverage.CalendarQualityStatus = "degraded" }, ReasonInputCalendarInvalid},
		{"insufficient coverage", func(snapshot *CloseSeriesSnapshot) { snapshot.Coverage.CoverageSufficient = false }, ReasonInputCoverageInsufficient},
		{"missing bar", func(snapshot *CloseSeriesSnapshot) { snapshot.Bars[0].QualityStatus = "unknown" }, ReasonInputBarQualityInvalid},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			snapshot := validCreateSMASnapshot()
			testCase.mutate(&snapshot)
			reader := &createSMASnapshotReader{snapshot: snapshot}
			service := newTestCreateSMAService(t, reader, result.NewMemoryRepository(), now)
			_, err := service.Execute(context.Background(), validCreateSMARequest())
			if !errors.Is(err, ErrSMASnapshotQuality) {
				t.Fatalf("Execute() error = %v, want ErrSMASnapshotQuality", err)
			}
			assertOptionalReasonCode(t, err, testCase.wantReason)
		})
	}
}

func TestCreateSMAServiceRejectsNonSMA20Parameters(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	reader := &createSMASnapshotReader{snapshot: validCreateSMASnapshot()}
	repository := &createSMARecordingRepository{inner: result.NewMemoryRepository()}
	service := newTestCreateSMAService(t, reader, repository, now)
	request := validCreateSMARequest()
	request.Parameters = json.RawMessage("{\"window\":3}")
	if _, err := service.Execute(context.Background(), request); !errors.Is(err, ErrInvalidCreateSMARequest) {
		t.Fatalf("Execute() error = %v, want ErrInvalidCreateSMARequest", err)
	}
	if len(repository.records) != 0 {
		t.Fatalf("non-SMA20 parameters must not persist a result; writes=%d", len(repository.records))
	}
}

func newTestCreateSMAService(t *testing.T, reader CloseSeriesSnapshotReader, repository result.Repository, now time.Time) *CreateSMAService {
	t.Helper()
	quantRegistry, err := registry.NewProductionRegistry()
	if err != nil {
		t.Fatalf("create production Quant Registry: %v", err)
	}
	service, err := NewCreateSMAService(reader, quantRegistry, repository, func() time.Time { return now })
	if err != nil {
		t.Fatalf("NewCreateSMAService() error = %v", err)
	}
	return service
}

func TestCreateSMAServiceAcceptsHistoricalBarsWithoutPublicationTimestamp(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	service := newTestCreateSMAService(t, &createSMASnapshotReader{snapshot: snapshot},
		result.NewMemoryRepository(), now)
	if _, err := service.Execute(context.Background(), validCreateSMARequest()); err != nil {
		t.Fatalf("historical daily bars must not require a publication timestamp: %v", err)
	}
}

func TestCreateSMAServiceIgnoresLocalAuditTimesForPIT(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	fetchedAt := "2026-11-24T08:00:00Z"
	normalizedAt := "2026-11-24T08:01:00Z"
	recordedAt := "2026-11-24T08:02:00Z"
	observedAt := "2026-11-24T08:03:00Z"
	snapshot.Bars[0].FetchedAt = &fetchedAt
	snapshot.Bars[0].NormalizedAt = &normalizedAt
	snapshot.Bars[0].RecordedAt = &recordedAt
	snapshot.Bars[0].SystemObservedAt = &observedAt
	service := newTestCreateSMAService(t, &createSMASnapshotReader{snapshot: snapshot},
		result.NewMemoryRepository(), now)
	if _, err := service.Execute(context.Background(), validCreateSMARequest()); err != nil {
		t.Fatalf("later local audit times must not reject historical daily bars: %v", err)
	}
}

func validCreateSMASnapshot() CloseSeriesSnapshot {
	bars := make([]CloseSeriesBar, 20)
	for index := range bars {
		bars[index] = CloseSeriesBar{
			TradeDate: time.Date(2026, 10, 1+index, 0, 0, 0, 0, time.UTC).Format("2006-01-02"),
			Close:     fmt.Sprintf("0.%02d", index+1), QualityStatus: "valid",
		}
	}
	return CloseSeriesSnapshot{
		SnapshotRef:           "data_snapshot:sha256:" + strings.Repeat("a", 64),
		ManifestSchemaVersion: "2.0.0", PayloadSchemaVersion: "1.5.0", PayloadKind: "daily_bars_close_series",
		CallerRef: "principal:service:researchflow", PurposeCode: "quant_analysis",
		Sources: []CloseSeriesSource{{SourceRef: "eastmoney", ProviderInterfaceVersion: "eastmoney-stock-api-v1"}},
		Symbol:  "600000.SH", StartDate: "2026-10-01", EndDate: "2026-10-20",
		AdjustmentBasis: "none", SystemAsOf: "2026-11-23T00:00:00Z", Interval: "1d",
		TradingCalendarRef: "trading_calendar:sha256:" + strings.Repeat("b", 64),
		QualityStatus:      "valid",
		Coverage: CloseSeriesCoverageEvidence{
			CalendarQualityStatus: "valid", ExpectedTradingDays: 20, RequestedLimit: 20,
			MinimumRequiredBars: 20, CoverageSufficient: true,
		},
		Bars: bars,
	}
}

func validCreateSMARequest() CreateSMARequest {
	return CreateSMARequest{
		SnapshotRef:          "data_snapshot:sha256:" + strings.Repeat("a", 64),
		AuthorizationRef:     "data_authorization:sha256:" + strings.Repeat("c", 64),
		SystemAsOf:           time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC),
		Parameters:           json.RawMessage("{\"window\":20}"),
		AllowedProviderCodes: []string{"eastmoney"},
	}
}

// TestCreateSMAServiceAcceptsAnyAnnouncedProvider 约束来源不再固定为单一 Provider：
// 只要快照声明的来源在调用方 allowlist 内且接口版本可追溯，就必须能算出结果。
func TestCreateSMAServiceAcceptsAnyAnnouncedProvider(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	snapshot.Sources = []CloseSeriesSource{{SourceRef: "pytdx", ProviderInterfaceVersion: "pytdx-injoyai-v0.0.86"}}
	reader := &createSMASnapshotReader{snapshot: snapshot}
	repository := &createSMARecordingRepository{inner: result.NewMemoryRepository()}
	service := newTestCreateSMAService(t, reader, repository, now)
	request := validCreateSMARequest()
	request.AllowedProviderCodes = []string{"pytdx"}

	if _, err := service.Execute(context.Background(), request); err != nil {
		t.Fatalf("Execute() error = %v, want an announced provider accepted", err)
	}
}

// TestCreateSMAServiceAcceptsMixedProviderSnapshot 约束混合来源快照：
// 一个序列由多个 Provider 组成时，Manifest 逐条声明来源，Quant 逐条对照 allowlist。
func TestCreateSMAServiceAcceptsMixedProviderSnapshot(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	snapshot.Sources = []CloseSeriesSource{
		{SourceRef: "eastmoney", ProviderInterfaceVersion: "eastmoney-stock-api-v1"},
		{SourceRef: "pytdx", ProviderInterfaceVersion: "pytdx-injoyai-v0.0.86"},
	}
	reader := &createSMASnapshotReader{snapshot: snapshot}
	repository := &createSMARecordingRepository{inner: result.NewMemoryRepository()}
	service := newTestCreateSMAService(t, reader, repository, now)
	request := validCreateSMARequest()
	request.AllowedProviderCodes = []string{"eastmoney", "pytdx"}

	if _, err := service.Execute(context.Background(), request); err != nil {
		t.Fatalf("Execute() error = %v, want a mixed-provider snapshot accepted", err)
	}
}

// TestCreateSMAServiceRejectsSnapshotSourceOutsideAllowlist 保留反向约束：
// 放开来源不等于放弃来源约束，allowlist 之外的来源仍必须拒绝。
func TestCreateSMAServiceRejectsSnapshotSourceOutsideAllowlist(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	snapshot := validCreateSMASnapshot()
	snapshot.Sources = []CloseSeriesSource{
		{SourceRef: "eastmoney", ProviderInterfaceVersion: "eastmoney-stock-api-v1"},
		{SourceRef: "pytdx", ProviderInterfaceVersion: "pytdx-injoyai-v0.0.86"},
	}
	reader := &createSMASnapshotReader{snapshot: snapshot}
	repository := &createSMARecordingRepository{inner: result.NewMemoryRepository()}
	service := newTestCreateSMAService(t, reader, repository, now)
	request := validCreateSMARequest()
	request.AllowedProviderCodes = []string{"eastmoney"}

	_, err := service.Execute(context.Background(), request)
	if !errors.Is(err, ErrInvalidSMASnapshot) {
		t.Fatalf("Execute() error = %v, want ErrInvalidSMASnapshot", err)
	}
}

func TestParseCloseSeriesUTCAcceptsEquivalentZeroOffsetFormats(t *testing.T) {
	want := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	for _, value := range []string{"2026-11-23T00:00:00Z", "2026-11-23T00:00:00+00:00"} {
		got, err := parseCloseSeriesUTC(value)
		if err != nil {
			t.Errorf("%q should be accepted: %v", value, err)
			continue
		}
		if !got.Equal(want) {
			t.Errorf("%q parsed as %s, want %s", value, got, want)
		}
	}
}

func TestParseCloseSeriesUTCRejectsNonZeroOffset(t *testing.T) {
	if _, err := parseCloseSeriesUTC("2026-11-23T08:00:00+08:00"); err == nil {
		t.Fatal("non-zero offset must not be accepted as UTC")
	}
}
