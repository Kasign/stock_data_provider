package bootstrap

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/application"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	"example.com/stock-analysis-flow/internal/marketdata/markettime"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/repository"
	"example.com/stock-analysis-flow/internal/platform/security"
)

// This file seeds a synthetic but internally legal historical data set for
// TestQuantResearchMariaDBRedisL3. Snapshots and authorization policies use production
// repository APIs. Daily-bar versions use test-only SQL to set recorded_at before the
// historical cutoff because production UpsertBars correctly stamps the current DB clock.
// No production gate is relaxed; the fixture models data that was already observed then.

const (
	l3SeedSymbol          = "600036.SH"
	l3SeedSource          = "eastmoney"
	l3SeedSourceVer       = "eastmoney-stock-api-v1"
	l3SeedStart           = "2026-09-01"
	l3SeedEnd             = "2026-10-30"
	l3SeedSMAStart        = "2026-10-01"
	l3SeedSMATrading      = 6 // factor limit=6 and Quant minimum_coverage=1 share this calendar
	l3SeedStatusDate      = "2026-12-15"
	l3SeedBarsCount       = 36 // 2026-09-01..09-30 plus 2026-10-25..10-30, matching both calendars
	l3SeedPolicyDaily     = "policy-l3-daily-v1"
	l3SeedPolicyFacts     = "policy-l3-facts-v1"
	l3SeedPolicyOrderBook = "policy-l3-order-book-v1"
	l3SeedPolicyLimitPool = "policy-l3-limit-pool-v1"
	l3SeedRiskTradeDate   = "2026-12-15"
)

// l3SeedCloses is 61 two-decimal closes generated deterministically so the series is
// reproducible across runs. Values are realistic magnitudes; exact-value evidence
// binds every close as an observed decimal token (not a float reconstruction).
func l3SeedCloses(count int) []string {
	closes := make([]string, count)
	base := 3800 // 38.00 CNY in cents
	for i := 0; i < count; i++ {
		cents := base + (i%17)*7 - (i%5)*3
		closes[i] = fmt.Sprintf("%d.%02d", cents/100, cents%100)
	}
	return closes
}

// l3SeedTradingDates returns the synthetic exchange trading days shared by the
// trend and sma/factor windows: 2026-09-01..09-30 plus 2026-10-25..10-30.
// The sma/factor calendar marks only the final six of these dates as trading
// days; bars exist only on this same set. This keeps calendar, coverage
// evidence and bars mutually coherent while respecting Quant's 100% coverage
// policy and the factor limit of six. Trend sees 36 bars, so its 61-bar
// threshold is a legitimate degradation with a persisted result_id, not a
// Stage failure. This is a legal synthetic fixture (doc/quant/14 D1).
func l3SeedTradingDates(t *testing.T, count int) []string {
	t.Helper()
	start, err := time.Parse("2006-01-02", l3SeedStart)
	if err != nil {
		t.Fatal(err)
	}
	smaStart, err := time.Parse("2006-01-02", l3SeedSMAStart)
	if err != nil {
		t.Fatal(err)
	}
	last, err := time.Parse("2006-01-02", l3SeedEnd)
	if err != nil {
		t.Fatal(err)
	}
	dates := make([]string, 0, count)
	for day := start; !day.After(last) && len(dates) < count; day = day.AddDate(0, 0, 1) {
		if !day.Before(smaStart) && day.Before(smaStart.AddDate(0, 0, 24)) {
			continue
		}
		dates = append(dates, day.Format("2006-01-02"))
	}
	if len(dates) != count {
		t.Fatalf("seed trading day count = %d, want %d", len(dates), count)
	}
	if parsed, _ := time.Parse("2006-01-02", dates[len(dates)-1]); parsed.After(last) {
		t.Fatalf("seed trading days overshoot %s: last=%s", l3SeedEnd, dates[len(dates)-1])
	}
	return dates
}

func l3SeedFraction(v int) *int { return &v }

func l3SeedCloseEvidence(token string) *model.DailyBarDecimalEvidence {
	two := 2
	return &model.DailyBarDecimalEvidence{
		EvidenceKind:         model.DailyBarPrecisionEvidenceObservedToken,
		SourceToken:          token,
		SourceFractionDigits: l3SeedFraction(two),
	}
}

func l3SeedMarshalDailyBarMetadata(bar model.DailyBar) ([]byte, error) {
	exactValues := bar.ExactValues
	bar.ExactValues = nil
	return json.Marshal(struct {
		model.DailyBar
		ExactValues *model.DailyBarExactValues `json:"exact_values,omitempty"`
	}{DailyBar: bar, ExactValues: exactValues})
}

func l3SeedMarshalSecurityStatusMetadata(snapshot model.SecurityTradingStatusSnapshot) ([]byte, error) {
	return json.Marshal(struct {
		model.SecurityTradingStatusSnapshot
		QualityDiagnostics []model.SecurityTradingStatusQualityDiagnostic `json:"quality_diagnostics,omitempty"`
	}{
		SecurityTradingStatusSnapshot: snapshot,
		QualityDiagnostics:            append([]model.SecurityTradingStatusQualityDiagnostic(nil), snapshot.QualityDiagnostics...),
	})
}

// seedQuantResearchL3Bars writes historical PIT revisions with recorded_at before the
// Run cutoff. UpsertBars correctly stamps UTC_TIMESTAMP(6), so the test fixture inserts
// these version rows directly without changing production persistence semantics.
func seedQuantResearchL3Bars(t *testing.T, ctx context.Context, db *sql.DB, observedAt time.Time) {
	t.Helper()
	dates := l3SeedTradingDates(t, l3SeedBarsCount)
	closes := l3SeedCloses(l3SeedBarsCount)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin historical L3 bar seed transaction: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM market_data_daily_bar_versions WHERE symbol=? AND source=?", l3SeedSymbol, l3SeedSource); err != nil {
		t.Fatalf("clear historical L3 bar seed rows: %v", err)
	}
	for i, date := range dates {
		closeToken := closes[i]
		var close float64
		_, _ = fmt.Sscanf(closeToken, "%f", &close)
		fetchedAt := observedAt.Add(-3 * time.Hour)
		normalizedAt := observedAt.Add(-2 * time.Hour)
		sysObserved := observedAt.Add(-time.Hour)
		volume := int64(1000000)
		amount := close * float64(volume)
		bar := model.DailyBar{
			Symbol: l3SeedSymbol, TradeDate: date, Period: "1d",
			Open: close - 0.1, High: close + 0.2, Low: close - 0.2, Close: close,
			AdjustmentBasis: model.AdjustmentNone,
			Source:          l3SeedSource, SourceVersion: l3SeedSourceVer,
			Volume: &volume, VolumeUnit: "shares", Amount: &amount, AmountUnit: "CNY",
			FetchedAt: fetchedAt, NormalizedAt: normalizedAt,
			SystemObservedAt: &sysObserved,
			QualityStatus:    model.QualityValid, NormalizationVer: normalize.Version,
			ExactValues: &model.DailyBarExactValues{
				Open: fmt.Sprintf("%.2f", close-0.1), High: fmt.Sprintf("%.2f", close+0.2),
				Low: fmt.Sprintf("%.2f", close-0.2), Close: closeToken, RawVolume: "1000000",
				CloseEvidence: l3SeedCloseEvidence(closeToken),
				OpenEvidence:  l3SeedCloseEvidence(fmt.Sprintf("%.2f", close-0.1)),
				HighEvidence:  l3SeedCloseEvidence(fmt.Sprintf("%.2f", close+0.2)),
				LowEvidence:   l3SeedCloseEvidence(fmt.Sprintf("%.2f", close-0.2)),
			},
		}
		metadata, err := l3SeedMarshalDailyBarMetadata(bar)
		if err != nil {
			t.Fatalf("marshal historical L3 bar %s: %v", date, err)
		}
		fingerprint := bar
		fingerprint.FetchedAt = time.Time{}
		fingerprint.NormalizedAt = time.Time{}
		fingerprint.SystemObservedAt = nil
		fingerprintMetadata, err := l3SeedMarshalDailyBarMetadata(fingerprint)
		if err != nil {
			t.Fatalf("marshal historical L3 bar fingerprint %s: %v", date, err)
		}
		revisionHash := sha256.Sum256(fingerprintMetadata)
		_, err = tx.ExecContext(ctx, `INSERT INTO market_data_daily_bar_versions (
			symbol,trade_date,period,adjustment_basis,source,revision_hash,recorded_at,
			open_price,high_price,low_price,close_price,volume_shares,amount_cny,change_percent,
			fetched_at,normalized_at,quality_status,metadata
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			bar.Symbol, bar.TradeDate, bar.Period, string(bar.AdjustmentBasis), bar.Source,
			hex.EncodeToString(revisionHash[:]), sysObserved.UTC().Format("2006-01-02 15:04:05.999999"),
			bar.Open, bar.High, bar.Low, bar.Close, bar.Volume, bar.Amount, bar.ChangePercent,
			bar.FetchedAt.UTC().Format("2006-01-02 15:04:05.999999"),
			bar.NormalizedAt.UTC().Format("2006-01-02 15:04:05.999999"), string(bar.QualityStatus), metadata,
		)
		if err != nil {
			t.Fatalf("seed historical L3 bar revision %s: %v", date, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit historical L3 bar seed transaction: %v", err)
	}
}

// seedQuantResearchL3Calendar writes valid trading calendar snapshots for the
// exact query windows used by quant.research Stages. Calendar snapshots are
// looked up by an exact start/end match, so sma20/factor (2026-10-01..10-30)
// and trend (2026-09-01..10-30) each need their own immutable ref.
func seedQuantResearchL3Calendar(t *testing.T, ctx context.Context, store *repository.Store, observedAt time.Time) {
	t.Helper()
	allDates := l3SeedTradingDates(t, l3SeedBarsCount)
	start, err := time.Parse("2006-01-02", l3SeedStart)
	if err != nil {
		t.Fatal(err)
	}
	smaStart, err := time.Parse("2006-01-02", l3SeedSMAStart)
	if err != nil {
		t.Fatal(err)
	}
	end, err := time.Parse("2006-01-02", l3SeedEnd)
	if err != nil {
		t.Fatal(err)
	}
	trendWindowDates := make([]string, 0, 60)
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		trendWindowDates = append(trendWindowDates, day.Format("2006-01-02"))
	}
	smaWindowDates := make([]string, 0, 30)
	for day := smaStart; !day.After(end); day = day.AddDate(0, 0, 1) {
		smaWindowDates = append(smaWindowDates, day.Format("2006-01-02"))
	}
	// Quant requires len(bars)/ExpectedTradingDays >= 1 while sma20/factor share
	// one calendar and factor's limit is 6. Mark only the final six dates as
	// trading days so factor computes a real value and sma20 legitimately
	// degrades to insufficient_data (20-bar window vs 6 available bars).
	smaTrading := map[string]bool{}
	for _, date := range smaWindowDates[len(smaWindowDates)-l3SeedSMATrading:] {
		smaTrading[date] = true
	}
	seedTrading := map[string]bool{}
	for _, date := range allDates {
		seedTrading[date] = true
	}
	windows := []struct {
		dates         []string
		trading       map[string]bool
		sourceVersion string
	}{
		{dates: trendWindowDates, trading: seedTrading, sourceVersion: "l3-seed-calendar-trend-v1"},
		{dates: smaWindowDates, trading: smaTrading, sourceVersion: "l3-seed-calendar-sma-v1"},
	}
	for _, window := range windows {
		items := make([]model.TradingCalendarDay, 0, len(window.dates))
		tradingDays := 0
		for _, date := range window.dates {
			isTrading := window.trading == nil || window.trading[date]
			items = append(items, model.TradingCalendarDay{Date: date, IsTradingDay: isTrading})
			if isTrading {
				tradingDays++
			}
		}
		snapshot := &model.TradingCalendarSnapshot{
			Market: "cn_a_share", StartDate: window.dates[0], EndDate: window.dates[len(window.dates)-1],
			TotalDays: len(items), TradingDays: tradingDays, Items: items,
			Source: "l3-seed-calendar", SourceVersion: window.sourceVersion,
			FetchedAt: observedAt.Add(-3 * time.Hour), QualityStatus: model.QualityValid,
		}
		if _, _, err := store.SaveTradingCalendarSnapshot(ctx, snapshot, observedAt.Add(-time.Hour)); err != nil {
			t.Fatalf("seed L3 trading calendar %s: %v", window.sourceVersion, err)
		}
	}
}

func l3SeedPublishPolicy(
	t *testing.T, ctx context.Context, store *repository.Store,
	policyRef, policyVersion string, allowedPurpose string, effectiveAt time.Time,
) {
	t.Helper()
	// Worker 使用服务主体；DailyBars 回测历史结果由 Owner 回读时，
	// Data Policy 还必须显式允许 principal:owner，Owner 仍只持有 data:read。
	allowedSubjects := []string{"principal:service:quant"}
	if policyRef == authorization.DailyBarsV2PolicyRef {
		allowedSubjects = append(allowedSubjects, "principal:owner")
	}
	sort.Strings(allowedSubjects)
	policy := authorization.DataAccessPolicy{
		SchemaVersion:   authorization.DataAccessPolicySchemaVersion,
		Status:          authorization.PolicyApproved,
		AllowedSubjects: allowedSubjects,
		AllowedPurposes: []string{allowedPurpose},
		RequiredScopes:  []string{security.ScopeDataRead},
		EffectiveAt:     effectiveAt.UTC(),
	}
	payload, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	version := authorization.PolicyVersion{
		PolicyType: authorization.DataAccessPolicyType, PolicyRef: policyRef,
		PolicyVersion: policyVersion, Payload: payload,
		PayloadHash: hex.EncodeToString(sum[:]), CreatedAt: effectiveAt.UTC(),
	}
	audit := app.DataAuthorizationPolicyPublicationAudit{
		ActorRef: "principal:owner", RequestID: "l3-seed-policy-" + policyVersion,
		OccurredAt: effectiveAt.UTC(),
	}
	expectedCurrentVersion := ""
	current, err := store.ResolveCurrentDataAuthorizationPolicyByRef(ctx, policyRef)
	if err == nil {
		expectedCurrentVersion = current.Version.PolicyVersion
	} else if !errors.Is(err, app.ErrDataAuthorizationPolicyNotPublished) {
		t.Fatalf("resolve L3 authorization policy %s: %v", policyRef, err)
	}
	// 新增数据类可以从未发布状态开始；已有数据类则按当前版本做 CAS，
	// 两种情况都通过生产 Policy Repository 发布，不伪造数据库记录。
	if err := store.PublishDataAuthorizationPolicyVersion(ctx, expectedCurrentVersion, version, audit); err != nil {
		t.Fatalf("seed L3 authorization policy %s: %v", policyRef, err)
	}
}

// seedQuantResearchL3StatusFacts writes a valid trading-status revision so the risk
// Stage can create an authorized facts Snapshot. After R2, tradable_volume comes from
// the live Eastmoney order-book Provider; the decision still rejects because
// price_limit remains unavailable.
func seedQuantResearchL3StatusFacts(t *testing.T, ctx context.Context, db *sql.DB, observedAt time.Time) {
	t.Helper()
	observed := observedAt.Add(-time.Hour)
	statusDate, err := time.Parse("2006-01-02", l3SeedStatusDate)
	if err != nil {
		t.Fatalf("parse L3 status trade date: %v", err)
	}
	// 测试来源明确提供了交易日当晚的业务可用时间；本地采集/观察仍晚于 Run cutoff。
	availableAt := time.Date(statusDate.Year(), statusDate.Month(), statusDate.Day(), 15, 0, 0, 0, time.UTC)
	snapshot := model.SecurityTradingStatusSnapshot{
		Symbol: l3SeedSymbol, TradeDate: l3SeedStatusDate,
		AvailableAt:             &availableAt,
		RiskWarningStatus:       model.RiskWarningNormal,
		SecurityName:            "招商银行",
		NameEffectiveFrom:       "1991-01-01",
		DelistingStatus:         model.DelistingStatusNormal,
		ListingDate:             "1991-01-01",
		ListingStatusKnown:      true,
		ListingTradingDayNumber: 1,
		IsTradingDay:            true,
		TradingDayKnown:         true,
		SuspensionStatus:        model.SuspensionStatusNoEvent,
		Source:                  l3SeedSource, SourceVersion: l3SeedSourceVer,
		FetchedAt: observed.Add(-time.Hour), QualityStatus: model.QualityValid,
	}
	metadataSnapshot := snapshot
	metadataSnapshot.SystemObservedAt = nil
	metadata, err := l3SeedMarshalSecurityStatusMetadata(metadataSnapshot)
	if err != nil {
		t.Fatalf("marshal historical L3 trading-status revision: %v", err)
	}
	fingerprint := metadataSnapshot
	fingerprint.FetchedAt = time.Time{}
	fingerprintMetadata, err := l3SeedMarshalSecurityStatusMetadata(fingerprint)
	if err != nil {
		t.Fatalf("marshal historical L3 trading-status fingerprint: %v", err)
	}
	revisionHash := sha256.Sum256(fingerprintMetadata)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin historical L3 trading-status seed transaction: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM market_data_security_trading_status_versions WHERE symbol=? AND trade_date=? AND source=?",
		snapshot.Symbol, snapshot.TradeDate, snapshot.Source); err != nil {
		t.Fatalf("clear historical L3 trading-status seed rows: %v", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO market_data_security_trading_status_versions
(symbol,trade_date,source,revision_hash,recorded_at,fetched_at,quality_status,metadata)
VALUES (?,?,?,?,?,?,?,?)`,
		snapshot.Symbol, snapshot.TradeDate, snapshot.Source,
		hex.EncodeToString(revisionHash[:]),
		observed.UTC().Format("2006-01-02 15:04:05.999999"),
		snapshot.FetchedAt.UTC().Format("2006-01-02 15:04:05.999999"),
		string(snapshot.QualityStatus), metadata,
	)
	if err != nil {
		t.Fatalf("seed historical L3 trading-status revision: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit historical L3 trading-status seed transaction: %v", err)
	}
}

// l3OrderBookReader 是 L3 隔离库的确定性五档盘口来源。
// 它只提供带真实来源时间的盘口，不复制任何授权或快照构建逻辑。
type l3OrderBookReader struct {
	book model.OrderBook
}

func (r l3OrderBookReader) FetchOrderBook(_ context.Context, symbol string) (*model.OrderBook, error) {
	if symbol != l3SeedSymbol {
		return nil, fmt.Errorf("unexpected order-book symbol %q", symbol)
	}
	book := r.book
	return &book, nil
}

// seedQuantResearchL3OrderBook 将来源观察时间早于 Run 截止时间的历史盘口固化到隔离库。
// Collector 使用零 system_as_of，让快照时点来自 Provider 的 SystemObservedAt；
// Risk Stage 只能按 Run cutoff 复用该快照，不允许用实时 Provider 补齐。
func seedQuantResearchL3OrderBook(
	t *testing.T, ctx context.Context, store *repository.Store, tradeDate string, runSystemAsOf time.Time,
) (string, time.Time) {
	t.Helper()
	tradeDay, err := time.ParseInLocation("2006-01-02", tradeDate, markettime.Location())
	if err != nil {
		t.Fatalf("parse L3 order-book trade date: %v", err)
	}
	observed := time.Date(tradeDay.Year(), tradeDay.Month(), tradeDay.Day(), 15, 1, 0, 0, markettime.Location()).UTC()
	systemObserved := observed.Add(time.Second)
	if !systemObserved.Before(runSystemAsOf) {
		t.Fatalf("L3 order-book observation %s is not earlier than Run system_as_of %s", systemObserved, runSystemAsOf)
	}
	book := model.OrderBook{
		Symbol: l3SeedSymbol,
		Bids: []model.OrderBookLevel{
			{Price: 38.10, Volume: 1200}, {Price: 38.09, Volume: 3500},
			{Price: 38.08, Volume: 4800}, {Price: 38.07, Volume: 6100},
			{Price: 38.06, Volume: 7400},
		},
		Asks: []model.OrderBookLevel{
			{Price: 38.11, Volume: 900}, {Price: 38.12, Volume: 1700},
			{Price: 38.13, Volume: 2500}, {Price: 38.14, Volume: 3300},
			{Price: 38.15, Volume: 4100},
		},
		ObservedAt: observed, SystemObservedAt: systemObserved,
		Source: l3SeedSource, QualityStatus: model.QualityValid,
	}
	collectorCtx, err := security.WithPrincipal(ctx, security.Principal{
		Kind: security.IdentityService, AuthMethod: security.AuthMethodServiceBearer,
		Subject: "quant", Scopes: []string{security.ScopeDataRead},
	})
	if err != nil {
		t.Fatalf("create L3 order-book collector principal: %v", err)
	}
	collector, err := application.NewOrderBookFactsSnapshotCollector(l3OrderBookReader{book: book}, store)
	if err != nil {
		t.Fatalf("create L3 order-book collector: %v", err)
	}
	snapshotRef, err := collector.Persist(collectorCtx, l3SeedSymbol, time.Time{}, "risk_review")
	if err != nil {
		t.Fatalf("seed historical L3 order-book facts: %v", err)
	}
	snapshot, err := store.GetOrderBookFactsSnapshot(ctx, snapshotRef)
	if err != nil {
		t.Fatalf("read historical L3 order-book facts: %v", err)
	}
	manifestAsOf, err := time.Parse(time.RFC3339Nano, snapshot.Manifest.SystemAsOf)
	if err != nil {
		t.Fatalf("parse historical L3 order-book system_as_of: %v", err)
	}
	if !manifestAsOf.Equal(systemObserved) || !manifestAsOf.Before(runSystemAsOf) {
		t.Fatalf("order-book system_as_of=%s, want source observation %s before Run cutoff %s", manifestAsOf, systemObserved, runSystemAsOf)
	}
	return snapshotRef, manifestAsOf
}

// l3LimitPoolReader 是 L3 隔离库的确定性全量池来源。两池均为零事件但 HasData=true，
// 走的是生产载荷层同一套「交易日可用 + 零事件池」语义，不伪造部分池。
type l3LimitPoolReader struct {
	source            string
	fetchedAt         time.Time
	providerTimestamp time.Time
}

func (r l3LimitPoolReader) FetchFullLimitPool(_ context.Context, poolType, tradeDate string) (*model.LimitPoolSnapshot, error) {
	if poolType != "up" && poolType != "down" {
		return nil, fmt.Errorf("unexpected limit pool type %q", poolType)
	}
	return &model.LimitPoolSnapshot{
		PoolType: poolType, TradeDate: tradeDate, Total: 0, HasData: true,
		ProviderTimestamp: &r.providerTimestamp,
		Source:            r.source, FetchedAt: r.fetchedAt, QualityStatus: model.QualityValid,
	}, nil
}

// seedQuantResearchL3LimitPool 将来源数据就绪时间早于 Run 截止时间的历史涨跌停事实固化到隔离库。
// Collector 使用零 system_as_of，让快照时点来自 ProviderTimestamp；
// Risk Stage 只能按 Run cutoff 复用该快照，不允许用实时 Provider 补齐。
func seedQuantResearchL3LimitPool(
	t *testing.T, ctx context.Context, store *repository.Store, symbol, tradeDate string, runSystemAsOf time.Time,
) (string, time.Time) {
	t.Helper()
	tradeDay, err := time.ParseInLocation("2006-01-02", tradeDate, markettime.Location())
	if err != nil {
		t.Fatalf("parse L3 limit-pool trade date: %v", err)
	}
	providerTimestamp := time.Date(tradeDay.Year(), tradeDay.Month(), tradeDay.Day(), 15, 1, 0, 0, markettime.Location()).UTC()
	fetchedAt := providerTimestamp.Add(time.Minute)
	if !providerTimestamp.Before(runSystemAsOf) {
		t.Fatalf("L3 limit-pool source data-ready time %s is not earlier than Run system_as_of %s", providerTimestamp, runSystemAsOf)
	}
	collectorCtx, err := security.WithPrincipal(ctx, security.Principal{
		Kind: security.IdentityService, AuthMethod: security.AuthMethodServiceBearer,
		Subject: "quant", Scopes: []string{security.ScopeDataRead},
	})
	if err != nil {
		t.Fatalf("create L3 limit-pool collector principal: %v", err)
	}
	collector, err := application.NewLimitPoolFactsSnapshotCollector(
		l3LimitPoolReader{
			source: l3SeedSource, fetchedAt: fetchedAt, providerTimestamp: providerTimestamp,
		}, store,
	)
	if err != nil {
		t.Fatalf("create L3 limit-pool collector: %v", err)
	}
	snapshotRef, err := collector.Persist(collectorCtx, symbol, tradeDate, time.Time{}, "risk_review")
	if err != nil {
		t.Fatalf("seed historical L3 limit-pool facts: %v", err)
	}
	snapshot, err := store.GetLimitPoolFactsSnapshot(ctx, snapshotRef)
	if err != nil {
		t.Fatalf("read historical L3 limit-pool facts: %v", err)
	}
	manifestAsOf, err := time.Parse(time.RFC3339Nano, snapshot.Manifest.SystemAsOf)
	if err != nil {
		t.Fatalf("parse historical L3 limit-pool system_as_of: %v", err)
	}
	manifestObservedAt, err := time.Parse(time.RFC3339Nano, snapshot.Manifest.ObservedAt)
	if err != nil {
		t.Fatalf("parse historical L3 limit-pool observed_at: %v", err)
	}
	if !manifestObservedAt.Equal(providerTimestamp) {
		t.Fatalf("limit-pool observed_at=%s, want source data-ready time %s", manifestObservedAt, providerTimestamp)
	}
	if !snapshot.Payload.SystemObservedAt.Equal(fetchedAt) {
		t.Fatalf("limit-pool payload system_observed_at=%s, want actual collection time %s", snapshot.Payload.SystemObservedAt, fetchedAt)
	}
	// 预采集快照尚未绑定具体 Run，零值 systemAsOf 按采集时刻落 Manifest；
	// 来源业务可用时间单独由 Manifest.ObservedAt 表示，不能混用两个时间。
	if !manifestAsOf.Equal(fetchedAt) || !manifestAsOf.Before(runSystemAsOf) {
		t.Fatalf("limit-pool system_as_of=%s, want pre-run collection time %s before Run cutoff %s", manifestAsOf, fetchedAt, runSystemAsOf)
	}
	return snapshotRef, manifestAsOf
}

// seedQuantResearchL3 writes all real PIT seeds into the isolated L3 database.
func seedQuantResearchL3(t *testing.T, ctx context.Context, db *sql.DB, store *repository.Store) {
	t.Helper()
	observedAt := time.Date(2026, 12, 15, 15, 30, 0, 0, time.UTC)
	seedQuantResearchL3Bars(t, ctx, db, observedAt)
	seedQuantResearchL3Calendar(t, ctx, store, observedAt)
	l3SeedPublishPolicy(t, ctx, store, authorization.DailyBarsV2PolicyRef, l3SeedPolicyDaily, "quant_analysis", observedAt.Add(-24*time.Hour))
	l3SeedPublishPolicy(t, ctx, store, authorization.CrossSectionalResearchPolicyRef, "policy-l3-cross-sectional-v1", "quant_analysis", observedAt.Add(-24*time.Hour))
	l3SeedPublishPolicy(t, ctx, store, authorization.SecurityStatusFactsPolicyRef, l3SeedPolicyFacts, "risk_review", observedAt.Add(-24*time.Hour))
	l3SeedPublishPolicy(t, ctx, store, authorization.OrderBookFactsPolicyRef, l3SeedPolicyOrderBook, "risk_review", observedAt.Add(-24*time.Hour))
	l3SeedPublishPolicy(t, ctx, store, authorization.LimitPoolFactsPolicyRef, l3SeedPolicyLimitPool, "risk_review", observedAt.Add(-24*time.Hour))
	seedQuantResearchL3StatusFacts(t, ctx, db, observedAt)
}

var _ = marketdatabootstrap.Dependencies{}
