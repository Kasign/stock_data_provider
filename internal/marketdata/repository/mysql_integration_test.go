package repository

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
)

func TestMariaDBRevisionPersistenceAndPointInTimeQueries(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store, err := OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB: %v", err)
	}
	if err := platformstorage.ApplyMigrations(ctx, store.db, MigrationNamespace, MigrationDefinitions()); err != nil {
		store.Close()
		t.Fatalf("first migration: %v", err)
	}
	if err := platformstorage.ApplyMigrations(ctx, store.db, MigrationNamespace, MigrationDefinitions()); err != nil {
		store.Close()
		t.Fatalf("idempotent migration: %v", err)
	}

	symbol := fmt.Sprintf("T%014d", time.Now().UnixNano()%100000000000000)
	availableAt := time.Now().UTC().Add(-time.Minute)
	fetchedAt := time.Now().UTC().Add(-2 * time.Second)
	observedAt := fetchedAt.Add(time.Second)
	factorV1 := model.AdjustmentFactor{
		Symbol: symbol, TradeDate: "2026-10-29", Factor: 1.25,
		Basis: model.AdjustmentFactorShared, Source: "integration-fixture", SourceVersion: "v1",
		AvailableAt: &availableAt, FetchedAt: fetchedAt, SystemObservedAt: &observedAt, QualityStatus: model.QualityDegraded,
	}
	if err := store.SaveAdjustmentFactors(ctx, []model.AdjustmentFactor{factorV1}); err != nil {
		store.Close()
		t.Fatalf("save first factor revision: %v", err)
	}
	firstAsOf := time.Now().UTC()
	// 相同内容重复采集不得制造新版本。
	factorDuplicate := factorV1
	factorDuplicate.FetchedAt = fetchedAt.Add(time.Second)
	if err := store.SaveAdjustmentFactors(ctx, []model.AdjustmentFactor{factorDuplicate}); err != nil {
		store.Close()
		t.Fatalf("save duplicate factor: %v", err)
	}
	firstFactors, err := store.ListAdjustmentFactorsAsOf(ctx, symbol, "", "", firstAsOf)
	if err != nil || len(firstFactors) != 1 || firstFactors[0].Factor != 1.25 {
		store.Close()
		t.Fatalf("first factor revision should remain stable: rows=%+v err=%v", firstFactors, err)
	}
	if firstFactors[0].SystemObservedAt == nil || !firstFactors[0].SystemObservedAt.Equal(observedAt) ||
		firstFactors[0].RecordedAt == nil || !firstFactors[0].RecordedAt.After(observedAt) {
		store.Close()
		t.Fatalf("factor query must preserve source observation and distinct DB insertion timestamps: %+v", firstFactors[0])
	}

	factorV2 := factorV1
	factorV2.Factor = 1.5
	factorV2.SourceVersion = "v2"
	factorV2.FetchedAt = time.Now().UTC()
	factorV2.SystemObservedAt = nil
	// 版本切换按来源可证明的业务可用时间判断，不使用系统入库时间。
	v2AvailableAt := firstAsOf.Add(time.Second)
	factorV2.AvailableAt = &v2AvailableAt
	if err := store.SaveAdjustmentFactors(ctx, []model.AdjustmentFactor{factorV2}); err != nil {
		store.Close()
		t.Fatalf("save revised factor: %v", err)
	}
	secondAsOf := v2AvailableAt.Add(time.Second)
	secondFactors, err := store.ListAdjustmentFactorsAsOf(ctx, symbol, "", "", secondAsOf)
	if err != nil || len(secondFactors) != 1 ||
		secondFactors[0].Factor != 1.5 || secondFactors[0].SourceVersion != "v2" {
		store.Close()
		t.Fatalf("latest source-available factor revision should replace the earlier adapter revision: rows=%+v err=%v", secondFactors, err)
	}
	historicalFactors, err := store.ListAdjustmentFactorsAsOf(ctx, symbol, "", "", firstAsOf)
	if err != nil || len(historicalFactors) != 1 || historicalFactors[0].Factor != 1.25 {
		store.Close()
		t.Fatalf("as_of before revision must restore v1: rows=%+v err=%v", historicalFactors, err)
	}

	// 新版本已被系统观察，但 Provider 声明它在 as_of 之后才可用；
	// PIT 必须回退到此前已可用的旧版本，而不是将整条记录过滤掉。
	fallbackSymbol := fmt.Sprintf("F%014d", time.Now().UnixNano()%100000000000000)
	fallbackFetched := time.Now().UTC()
	fallbackAvailable := fallbackFetched.Add(-time.Minute)
	fallbackFactor := model.AdjustmentFactor{
		Symbol: fallbackSymbol, TradeDate: "2026-10-29", Factor: 1.1,
		Basis: model.AdjustmentFactorShared, Source: "integration-fallback", SourceVersion: "v1",
		AvailableAt: &fallbackAvailable, FetchedAt: fallbackFetched, QualityStatus: model.QualityValid,
	}
	if err := store.SaveAdjustmentFactors(ctx, []model.AdjustmentFactor{fallbackFactor}); err != nil {
		store.Close()
		t.Fatalf("save available fallback factor: %v", err)
	}
	time.Sleep(3 * time.Millisecond)
	fallbackFactor.Factor = 1.2
	fallbackFactor.SourceVersion = "v2"
	fallbackFactor.FetchedAt = time.Now().UTC()
	futureAvailable := fallbackFactor.FetchedAt.Add(time.Hour)
	fallbackFactor.AvailableAt = &futureAvailable
	if err := store.SaveAdjustmentFactors(ctx, []model.AdjustmentFactor{fallbackFactor}); err != nil {
		store.Close()
		t.Fatalf("save not-yet-available factor revision: %v", err)
	}
	fallbackAsOf := time.Now().UTC()
	fallbackFactors, err := store.ListAdjustmentFactorsAsOf(ctx, fallbackSymbol, "", "", fallbackAsOf)
	if err != nil || len(fallbackFactors) != 1 || fallbackFactors[0].Factor != 1.1 || fallbackFactors[0].SourceVersion != "v1" {
		store.Close()
		t.Fatalf("PIT must fall back to latest provider-available factor revision: rows=%+v err=%v", fallbackFactors, err)
	}

	// 同一证券、交易日和来源允许 forward/backward 两种独立因子口径并存；
	// BaoStock 未提供 AvailableAt 时仍应保存原始观测，但 PIT 服务层不得将其视为可见。
	basisSymbol := fmt.Sprintf("B%014d", time.Now().UnixNano()%100000000000000)
	basisFetchedAt := time.Now().UTC()
	forwardFactor := model.AdjustmentFactor{
		Symbol: basisSymbol, TradeDate: "2026-10-30", Factor: 0.95,
		Basis: model.AdjustmentFactorForward, Source: "baostock", SourceVersion: "baostock-public-tcp-v1",
		FetchedAt: basisFetchedAt, QualityStatus: model.QualityDegraded,
		QualityReasons: []string{"provider_available_at_not_exposed_by_query_adjust_factor"},
	}
	backwardFactor := forwardFactor
	backwardFactor.Basis = model.AdjustmentFactorBackward
	backwardFactor.Factor = 5.4
	if err := store.SaveAdjustmentFactors(ctx, []model.AdjustmentFactor{forwardFactor, backwardFactor}); err != nil {
		store.Close()
		t.Fatalf("save independent BaoStock factor bases: %v", err)
	}
	var persistedBasisCount int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM market_data_adjustment_factor_versions
WHERE symbol=? AND trade_date=? AND source=?`, basisSymbol, "2026-10-30", "baostock").Scan(&persistedBasisCount); err != nil || persistedBasisCount != 2 {
		store.Close()
		t.Fatalf("forward/backward factor bases must both persist: count=%d err=%v", persistedBasisCount, err)
	}
	basisRows, err := store.ListAdjustmentFactorsAsOf(ctx, basisSymbol, "2026-10-30", "2026-10-30", time.Now().UTC())
	if err != nil || len(basisRows) != 0 {
		store.Close()
		t.Fatalf("BaoStock factors without available_at must remain excluded from PIT queries: rows=%+v err=%v", basisRows, err)
	}

	cashV1 := 0.5
	action := model.CorporateAction{
		Symbol: symbol, ProviderEventID: "integration-dividend-1",
		EventType: "cash_dividend", EventStatus: "implementation",
		AnnouncementDate: "2026-08-01", ExDate: "2026-10-29",
		CashDividendCNY: &cashV1, Source: "integration-fixture",
		SourceVersion: "v1", AvailableAt: &availableAt,
		FetchedAt: time.Now().UTC(), QualityStatus: model.QualityDegraded,
	}
	if err := store.SaveCorporateActions(ctx, []model.CorporateAction{action}); err != nil {
		store.Close()
		t.Fatalf("save first corporate-action revision: %v", err)
	}
	actionFirstAsOf := time.Now().UTC()
	cashV2 := 0.8
	action.CashDividendCNY = &cashV2
	action.SourceVersion = "v2"
	action.FetchedAt = time.Now().UTC()
	// 修订版本必须使用独立、可验证且晚于 v1 的业务可用时间；
	// 不能复用 v1 的 AvailableAt，否则历史截止点无法区分两个内容版本。
	actionV2AvailableAt := actionFirstAsOf.Add(time.Second)
	action.AvailableAt = &actionV2AvailableAt
	time.Sleep(3 * time.Millisecond)
	if err := store.SaveCorporateActions(ctx, []model.CorporateAction{action}); err != nil {
		store.Close()
		t.Fatalf("save revised corporate action: %v", err)
	}
	// 截止点必须晚于 v2 的来源可用时间，不能只晚于本地采集时间。
	actionSecondAsOf := actionV2AvailableAt.Add(time.Second)
	oldActions, err := store.ListCorporateActionsAsOf(ctx, symbol, "", "", actionFirstAsOf)
	if err != nil || len(oldActions) != 1 || oldActions[0].CashDividendCNY == nil || *oldActions[0].CashDividendCNY != 0.5 {
		store.Close()
		t.Fatalf("corporate-action as_of must restore v1: rows=%+v err=%v", oldActions, err)
	}
	newActions, err := store.ListCorporateActionsAsOf(ctx, symbol, "", "", actionSecondAsOf)
	if err != nil || len(newActions) != 1 || newActions[0].CashDividendCNY == nil || *newActions[0].CashDividendCNY != 0.8 {
		store.Close()
		t.Fatalf("corporate-action query must return v2: rows=%+v err=%v", newActions, err)
	}

	// 公司行动采用相同的 PIT 可见性规则：未到供应商可用时间的修订不能遮蔽旧版本。
	actionFallback := model.CorporateAction{
		Symbol: symbol, ProviderEventID: "integration-future-availability",
		EventType: "cash_dividend", EventStatus: "implementation",
		AnnouncementDate: "2026-08-02", ExDate: "2026-10-30",
		Source: "integration-fallback", SourceVersion: "v1",
		AvailableAt: &fallbackAvailable, FetchedAt: time.Now().UTC(), QualityStatus: model.QualityValid,
	}
	actionFallback.CashDividendCNY = &cashV1
	if err := store.SaveCorporateActions(ctx, []model.CorporateAction{actionFallback}); err != nil {
		store.Close()
		t.Fatalf("save available corporate-action fallback: %v", err)
	}
	time.Sleep(3 * time.Millisecond)
	actionFallback.SourceVersion = "v2"
	actionFallback.CashDividendCNY = &cashV2
	actionFallback.FetchedAt = time.Now().UTC()
	actionFutureAvailable := actionFallback.FetchedAt.Add(time.Hour)
	actionFallback.AvailableAt = &actionFutureAvailable
	if err := store.SaveCorporateActions(ctx, []model.CorporateAction{actionFallback}); err != nil {
		store.Close()
		t.Fatalf("save not-yet-available corporate-action revision: %v", err)
	}
	actionFallbackAsOf := time.Now().UTC()
	actionFallbackRows, err := store.ListCorporateActionsAsOf(ctx, symbol, "", "", actionFallbackAsOf)
	if err != nil {
		store.Close()
		t.Fatalf("query corporate-action fallback: %v", err)
	}
	var selectedFallback *model.CorporateAction
	for i := range actionFallbackRows {
		if actionFallbackRows[i].ProviderEventID == "integration-future-availability" {
			selectedFallback = &actionFallbackRows[i]
			break
		}
	}
	if selectedFallback == nil || selectedFallback.SourceVersion != "v1" ||
		selectedFallback.CashDividendCNY == nil || *selectedFallback.CashDividendCNY != cashV1 {
		store.Close()
		t.Fatalf("PIT must fall back to latest provider-available corporate-action revision: rows=%+v", actionFallbackRows)
	}

	barVolume := int64(1000)
	barAmount := 10000.0
	barFetchedAt := time.Now().UTC()
	makeIntegrationBar := func(tradeDate string) model.DailyBar {
		return model.DailyBar{
			Symbol: symbol, TradeDate: tradeDate, Period: "1d", AdjustmentBasis: model.AdjustmentNone,
			Source: "integration-fixture", SourceVersion: "integration-bars-v1",
			Open: 10, High: 11, Low: 9, Close: 10.5, Volume: &barVolume, Amount: &barAmount,
			VolumeUnit: "shares", AmountUnit: "CNY", FetchedAt: barFetchedAt, NormalizedAt: barFetchedAt,
			QualityStatus: model.QualityDegraded, NormalizationVer: "4",
		}
	}
	if err := store.UpsertBars(ctx, []model.DailyBar{
		makeIntegrationBar("2026-10-19"), makeIntegrationBar("2026-10-20"),
		makeIntegrationBar("2026-10-21"), makeIntegrationBar("2026-10-22"),
	}); err != nil {
		t.Fatalf("save daily-bar range fixtures: %v", err)
	}
	boundedBars, err := store.ListBars(ctx, symbol, "2026-10-20", "2026-10-21", model.AdjustmentNone, 0)
	if err != nil || len(boundedBars) != 2 || boundedBars[0].TradeDate != "2026-10-21" || boundedBars[1].TradeDate != "2026-10-20" {
		t.Fatalf("current daily-bar query must use inclusive date bounds: bars=%+v err=%v", boundedBars, err)
	}
	barsAsOf, err := store.ListBarsAsOf(ctx, symbol, "2026-10-20", "2026-10-21", model.AdjustmentNone, time.Now().UTC().Add(time.Second), 0)
	if err != nil || len(barsAsOf) != 2 {
		t.Fatalf("PIT daily-bar query must use the same inclusive date bounds: bars=%+v err=%v", barsAsOf, err)
	}
	barsBeforeObservation, err := store.ListBarsAsOf(ctx, symbol, "2026-10-20", "2026-10-21", model.AdjustmentNone, barFetchedAt.Add(-time.Second), 0)
	if err != nil || len(barsBeforeObservation) != 2 {
		t.Fatalf("historical daily-bar query must retain real trade-date facts collected after the research cutoff: bars=%+v err=%v", barsBeforeObservation, err)
	}
	for _, bar := range barsBeforeObservation {
		if bar.SystemObservedAt == nil || !bar.SystemObservedAt.Equal(barFetchedAt) ||
			bar.RecordedAt == nil || !bar.RecordedAt.After(*bar.SystemObservedAt) {
			t.Fatalf("daily-bar fetched/observed/recorded times must remain distinct audit fields: %+v", bar)
		}
	}

	// Fundamentals：验证来源修订、available_at 精确时间和 as_of 历史版本读取。
	fundamentalAvailableAtV1 := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	fundamentalValueV1 := 100.0
	fundamentalV1 := model.FundamentalsSnapshot{
		Symbol: symbol, Year: 2026, Quarter: 3, HasData: true,
		Source: "integration-fundamentals", SourceVersion: "integration-fundamentals-v1",
		FetchedAt: time.Now().UTC(), QualityStatus: model.QualityValid,
		Sections: []model.FundamentalSection{{
			Category: "profitability", ReportDate: "2026-09-30", PublicationDate: "2026-10-30",
			AvailableAt: &fundamentalAvailableAtV1, HasData: true, QualityStatus: model.QualityValid,
			Metrics: []model.FundamentalMetric{{
				Key: "net_profit", Name: "净利润", Value: fundamentalValueV1, Unit: "CNY", SourceField: "net_profit",
			}},
		}},
	}
	if err := store.SaveFundamentals(ctx, &fundamentalV1); err != nil {
		t.Fatalf("save first fundamentals revision: %v", err)
	}
	// 只改变采集时间属于重复观察，不应新增内容修订。
	fundamentalDuplicate := fundamentalV1
	fundamentalDuplicate.FetchedAt = fundamentalV1.FetchedAt.Add(time.Minute)
	if err := store.SaveFundamentals(ctx, &fundamentalDuplicate); err != nil {
		t.Fatalf("save duplicate fundamentals observation: %v", err)
	}
	var fundamentalRevisionCount int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM market_data_fundamental_versions
WHERE symbol=? AND report_year=? AND report_quarter=? AND source=?`,
		symbol, fundamentalV1.Year, fundamentalV1.Quarter, fundamentalV1.Source).Scan(&fundamentalRevisionCount); err != nil {
		t.Fatalf("count fundamentals revisions after duplicate save: %v", err)
	}
	if fundamentalRevisionCount != 1 {
		t.Fatalf("identical fundamentals content must produce one revision, got %d", fundamentalRevisionCount)
	}
	fundamentalAvailableAtV2 := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	// 研究截止点早于 v2 的来源可用时间；即使 v2 在截止点之后才采集入库，也必须保留为候选审计记录。
	fundamentalsFirstAsOf := fundamentalAvailableAtV2.Add(-time.Second)
	time.Sleep(5 * time.Millisecond)
	fundamentalValueV2 := 120.0
	fundamentalV2 := fundamentalV1
	fundamentalV2.SourceVersion = "integration-fundamentals-v2"
	fundamentalV2.FetchedAt = time.Now().UTC()
	fundamentalV2.Sections = append([]model.FundamentalSection(nil), fundamentalV1.Sections...)
	fundamentalV2.Sections[0].AvailableAt = &fundamentalAvailableAtV2
	fundamentalV2.Sections[0].PublicationDate = "2026-11-10"
	fundamentalV2.Sections[0].Metrics = append([]model.FundamentalMetric(nil), fundamentalV1.Sections[0].Metrics...)
	fundamentalV2.Sections[0].Metrics[0].Value = fundamentalValueV2
	if err := store.SaveFundamentals(ctx, &fundamentalV2); err != nil {
		t.Fatalf("save second fundamentals revision: %v", err)
	}
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM market_data_fundamental_versions
WHERE symbol=? AND report_year=? AND report_quarter=? AND source=?`,
		symbol, fundamentalV2.Year, fundamentalV2.Quarter, fundamentalV2.Source).Scan(&fundamentalRevisionCount); err != nil {
		t.Fatalf("count fundamentals revisions after content change: %v", err)
	}
	if fundamentalRevisionCount != 2 {
		t.Fatalf("changed fundamentals content must create a second revision, got %d", fundamentalRevisionCount)
	}
	fundamentalsCandidates, err := store.ListFundamentalsAsOf(ctx, symbol, 2026, 3, fundamentalsFirstAsOf)
	if err != nil || len(fundamentalsCandidates) != 2 {
		t.Fatalf("fundamentals repository must retain both source revisions for business-time selection, rows=%+v err=%v", fundamentalsCandidates, err)
	}
	var foundV1, foundV2 bool
	for _, candidate := range fundamentalsCandidates {
		switch candidate.SourceVersion {
		case fundamentalV1.SourceVersion:
			foundV1 = candidate.Sections[0].Metrics[0].Value == fundamentalValueV1 &&
				candidate.Sections[0].AvailableAt != nil &&
				candidate.Sections[0].AvailableAt.Equal(fundamentalAvailableAtV1)
		case fundamentalV2.SourceVersion:
			foundV2 = candidate.Sections[0].Metrics[0].Value == fundamentalValueV2 &&
				candidate.Sections[0].AvailableAt != nil &&
				candidate.Sections[0].AvailableAt.Equal(fundamentalAvailableAtV2) &&
				candidate.SystemObservedAt != nil && candidate.SystemObservedAt.After(fundamentalsFirstAsOf) &&
				candidate.RecordedAt != nil && candidate.RecordedAt.After(*candidate.SystemObservedAt)
		}
	}
	if !foundV1 || !foundV2 {
		t.Fatalf("repository must retain exact source availability and post-cutoff observation audit for both revisions: rows=%+v", fundamentalsCandidates)
	}
	fundamentalsSecondAsOf := time.Now().UTC()

	// Valuations：验证批量请求指纹、来源修订和 as_of 版本选择。
	peV1 := 12.5
	valuationFetchedAtV1 := time.Now().UTC()
	valuationV1 := model.ValuationSnapshot{
		RequestedSymbols: []string{symbol}, Total: 1, Source: "integration-valuations",
		SourceVersion: "integration-valuations-v1", FetchedAt: valuationFetchedAtV1,
		QualityStatus: model.QualityValid,
		Items: []model.ValuationItem{{
			Symbol: symbol, Code: symbol, PETTM: &peV1, Source: "integration-valuations",
			SourceVersion: "integration-valuations-v1", FetchedAt: valuationFetchedAtV1,
			QualityStatus: model.QualityValid,
		}},
	}
	if err := store.SaveValuations(ctx, &valuationV1); err != nil {
		t.Fatalf("save first valuation revision: %v", err)
	}
	// 批量估值快照及条目的采集时间变化不应制造内容修订。
	valuationDuplicate := valuationV1
	valuationDuplicate.FetchedAt = valuationV1.FetchedAt.Add(time.Minute)
	valuationDuplicate.Items = append([]model.ValuationItem(nil), valuationV1.Items...)
	valuationDuplicate.Items[0].FetchedAt = valuationV1.Items[0].FetchedAt.Add(time.Minute)
	if err := store.SaveValuations(ctx, &valuationDuplicate); err != nil {
		t.Fatalf("save duplicate valuation observation: %v", err)
	}
	valuationFingerprint, err := valuationRequestFingerprint(valuationV1.RequestedSymbols)
	if err != nil {
		t.Fatalf("fingerprint valuation request: %v", err)
	}
	var valuationRevisionCount int
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM market_data_valuation_versions
WHERE request_fingerprint=? AND source=?`,
		valuationFingerprint, valuationV1.Source).Scan(&valuationRevisionCount); err != nil {
		t.Fatalf("count valuation revisions after duplicate save: %v", err)
	}
	if valuationRevisionCount != 1 {
		t.Fatalf("identical valuation content must produce one revision, got %d", valuationRevisionCount)
	}
	valuationsFirstAsOf := time.Now().UTC()
	time.Sleep(5 * time.Millisecond)
	peV2 := 13.75
	valuationV2 := valuationV1
	valuationV2.SourceVersion = "integration-valuations-v2"
	valuationV2.FetchedAt = time.Now().UTC()
	// 新内容版本必须记录自己的首次观察时间，不能继承上一版本的观察时间。
	valuationV2.SystemObservedAt = nil
	valuationV2.Items = append([]model.ValuationItem(nil), valuationV1.Items...)
	valuationV2.Items[0].PETTM = &peV2
	valuationV2.Items[0].SourceVersion = valuationV2.SourceVersion
	valuationV2.Items[0].FetchedAt = valuationV2.FetchedAt
	if err := store.SaveValuations(ctx, &valuationV2); err != nil {
		t.Fatalf("save second valuation revision: %v", err)
	}
	if err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM market_data_valuation_versions
WHERE request_fingerprint=? AND source=?`,
		valuationFingerprint, valuationV2.Source).Scan(&valuationRevisionCount); err != nil {
		t.Fatalf("count valuation revisions after content change: %v", err)
	}
	if valuationRevisionCount != 2 {
		t.Fatalf("changed valuation content must create a second revision, got %d", valuationRevisionCount)
	}
	valuationsSecondAsOf := time.Now().UTC()
	// 仓储保留全部来源修订与 recorded_at 审计信息；历史业务版本由 Service 按 ProviderTimestamp/ProviderReportDate 筛选。
	valuationCandidates, err := store.ListValuationsAsOf(ctx, []string{symbol}, valuationsFirstAsOf)
	if err != nil || len(valuationCandidates) != 2 {
		t.Fatalf("valuation repository must retain both revisions for source-business-time selection, rows=%+v err=%v", valuationCandidates, err)
	}
	var foundValuationV1, foundValuationV2 bool
	for _, candidate := range valuationCandidates {
		switch candidate.SourceVersion {
		case valuationV1.SourceVersion:
			foundValuationV1 = len(candidate.Items) == 1 && candidate.Items[0].PETTM != nil && *candidate.Items[0].PETTM == peV1
		case valuationV2.SourceVersion:
			foundValuationV2 = len(candidate.Items) == 1 && candidate.Items[0].PETTM != nil &&
				*candidate.Items[0].PETTM == peV2 && candidate.SystemObservedAt != nil &&
				candidate.SystemObservedAt.After(valuationsFirstAsOf) && candidate.RecordedAt != nil &&
				candidate.RecordedAt.After(*candidate.SystemObservedAt)
		}
	}
	if !foundValuationV1 || !foundValuationV2 {
		t.Fatalf("valuation repository must preserve both contents and post-cutoff observation audit: rows=%+v", valuationCandidates)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("close MariaDB connection: %v", err)
	}
	reopened, err := OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("reopen MariaDB after connection restart: %v", err)
	}
	defer reopened.Close()
	persisted, err := reopened.ListAdjustmentFactorsAsOf(ctx, symbol, "", "", secondAsOf)
	if err != nil || len(persisted) != 1 || persisted[0].SourceVersion != "v2" || persisted[0].Factor != 1.5 {
		t.Fatalf("factor PIT read must select the latest source-available revision after connection restart: rows=%+v err=%v", persisted, err)
	}
	persistedFundamentals, err := reopened.ListFundamentalsAsOf(ctx, symbol, 2026, 3, fundamentalsSecondAsOf)
	if err != nil || len(persistedFundamentals) != 2 {
		t.Fatalf("both fundamentals revisions must persist across connection restart: rows=%+v err=%v", persistedFundamentals, err)
	}
	persistedValuations, err := reopened.ListValuationsAsOf(ctx, []string{symbol}, valuationsSecondAsOf)
	if err != nil || len(persistedValuations) != 2 {
		t.Fatalf("both valuation revisions must persist across connection restart: rows=%+v err=%v", persistedValuations, err)
	}

	// 损坏的最新交易状态修订必须使 PIT Repository 读取失败，不能跳过后回退到旧状态。
	status := model.SecurityTradingStatusSnapshot{
		Symbol: symbol, TradeDate: "2026-10-29",
		Source: "integration-security-status", SourceVersion: "v1",
		AvailableAt: &availableAt, FetchedAt: fetchedAt, SystemObservedAt: &observedAt,
		QualityStatus: model.QualityDegraded,
	}
	if err := reopened.SaveSecurityTradingStatus(ctx, &status); err != nil {
		t.Fatalf("save first security trading-status revision: %v", err)
	}
	time.Sleep(3 * time.Millisecond)
	revisedStatus := status
	revisedStatus.SourceVersion = "v2"
	revisedStatus.SecurityName = "修订后的证券名称"
	revisedFetchedAt := time.Now().UTC()
	revisedStatus.FetchedAt = revisedFetchedAt
	revisedStatus.SystemObservedAt = &revisedFetchedAt
	if err := reopened.SaveSecurityTradingStatus(ctx, &revisedStatus); err != nil {
		t.Fatalf("save revised security trading-status revision: %v", err)
	}
	statusRevisions, err := reopened.ListSecurityTradingStatusAsOf(ctx, symbol, "2026-10-29", time.Now().UTC())
	if err != nil || len(statusRevisions) != 2 {
		t.Fatalf("both security trading-status revisions must be visible before corruption: rows=%+v err=%v", statusRevisions, err)
	}
	if _, err := reopened.db.ExecContext(ctx,
		"UPDATE market_data_security_trading_status_versions SET metadata=? WHERE symbol=? AND trade_date=? AND source=? ORDER BY recorded_at DESC, id DESC LIMIT 1",
		[]byte("{\"quality_diagnostics\":\"invalid\"}"), symbol, "2026-10-29", "integration-security-status"); err != nil {
		t.Fatalf("corrupt latest security trading-status revision fixture: %v", err)
	}
	if _, err := reopened.ListSecurityTradingStatusAsOf(ctx, symbol, "2026-10-29", time.Now().UTC()); err == nil {
		t.Fatal("PIT Repository must fail when latest security trading-status metadata is corrupt")
	}
	probeRun := &model.ProviderProbeRun{
		RunID: fmt.Sprintf("probe-%d", time.Now().UnixNano()),
		Scope: "all", Status: "completed", Persisted: true,
		StartedAt: time.Now().UTC().Add(-time.Second), FinishedAt: time.Now().UTC(),
		RequestedCapabilities: []string{"daily_bars"},
		RequestedChecks:       []string{"cross_provider"},
		CheckResults: []model.ProviderProbeCheckResult{{
			Check: "cross_provider", Status: "skipped",
			AdjustmentBasis: "backward_adjusted",
			LeftProvider:    "eastmoney", RightProvider: "baostock",
			LeftAdjustmentMethod:   "eastmoney_fqt_2",
			RightAdjustmentMethod:  "baostock_pct_change",
			LeftAdjustmentRefDate:  "2026-11-03",
			RightAdjustmentRefDate: "2026-11-03",
			NotComparableCount:     1,
			FieldComparisons: []model.ProviderProbeFieldComparison{{
				Field: "close", Status: "not_comparable",
				Reason: "adjustment_method_mismatch",
			}},
			CheckedAt: time.Now().UTC(),
		}},
		Items: []model.ProviderProbeItem{{
			Provider: "eastmoney", Capability: "daily_bars",
			Status: "returned", AdjustmentBasis: model.AdjustmentBackward,
			QualityStatus: model.QualityValid, CheckedAt: time.Now().UTC(),
		}},
	}
	if err := reopened.SaveProviderProbeRun(ctx, probeRun); err != nil {
		t.Fatalf("save provider-probe run: %v", err)
	}
	probeHistory, err := reopened.ListProviderProbeRuns(ctx, 10)
	if err != nil {
		t.Fatalf("read provider-probe history: %v", err)
	}
	assertProbeAdjustmentEvidence := func(items []model.ProviderProbeRun) {
		t.Helper()
		for _, item := range items {
			if item.RunID != probeRun.RunID {
				continue
			}
			if len(item.CheckResults) != 1 {
				t.Fatalf("persisted probe check results were lost: %+v", item)
			}
			check := item.CheckResults[0]
			if check.LeftAdjustmentMethod != "eastmoney_fqt_2" ||
				check.RightAdjustmentMethod != "baostock_pct_change" ||
				check.LeftAdjustmentRefDate != "2026-11-03" ||
				check.RightAdjustmentRefDate != "2026-11-03" ||
				len(check.FieldComparisons) != 1 ||
				check.FieldComparisons[0].Reason != "adjustment_method_mismatch" {
				t.Fatalf("persisted adjustment evidence changed: %+v", check)
			}
			if len(item.Items) != 1 || item.Items[0].AdjustmentBasis != model.AdjustmentBackward {
				t.Fatalf("persisted provider probe items changed: %+v", item.Items)
			}
			return
		}
		t.Fatalf("provider-probe run %q was not returned in history: %+v", probeRun.RunID, items)
	}
	assertProbeAdjustmentEvidence(probeHistory)

	if err := reopened.Close(); err != nil {
		t.Fatalf("close MariaDB before unavailable check: %v", err)
	}
	probeReopened, err := OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("reopen MariaDB for provider-probe history: %v", err)
	}
	persistedProbeHistory, err := probeReopened.ListProviderProbeRuns(ctx, 10)
	if err != nil {
		probeReopened.Close()
		t.Fatalf("read provider-probe history after connection restart: %v", err)
	}
	assertProbeAdjustmentEvidence(persistedProbeHistory)
	if err := probeReopened.Close(); err != nil {
		t.Fatalf("close MariaDB after provider-probe history verification: %v", err)
	}
	if _, err := reopened.ListAdjustmentFactorsAsOf(ctx, symbol, "", "", secondAsOf); err == nil {
		t.Fatal("closed database connection must return an explicit storage error")
	}
}

func TestMariaDBCorporateActionAndTradingStatusKeepDistinctAuditTimes(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx := context.Background()
	store, err := OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB: %v", err)
	}
	defer store.Close()

	symbol := fmt.Sprintf("T%013d", time.Now().UnixNano()%10_000_000_000_000)
	fetchedAt := time.Now().UTC().Add(-2 * time.Second)
	observedAt := fetchedAt.Add(time.Second)
	availableAt := time.Date(2026, 10, 28, 23, 59, 59, 0, time.UTC)
	asOf := time.Date(2026, 12, 17, 23, 59, 59, 0, time.UTC)

	action := model.CorporateAction{
		Symbol:           symbol,
		ProviderEventID:  fmt.Sprintf("audit-%d", time.Now().UnixNano()),
		EventType:        "cash_dividend",
		AnnouncementDate: "2026-10-28",
		ExDate:           "2026-10-30",
		HolderScope:      model.CorporateActionHolderScopeAllShareholders,
		Source:           "integration-audit",
		SourceVersion:    "v1",
		AvailableAt:      &availableAt,
		FetchedAt:        fetchedAt,
		SystemObservedAt: &observedAt,
		QualityStatus:    model.QualityDegraded,
	}
	if err := store.SaveCorporateActions(ctx, []model.CorporateAction{action}); err != nil {
		t.Fatalf("save corporate action revision: %v", err)
	}
	actions, err := store.ListCorporateActionsAsOf(ctx, symbol, "2026-10-28", "2026-10-30", asOf)
	if err != nil || len(actions) != 1 {
		t.Fatalf("read corporate action revision: rows=%+v err=%v", actions, err)
	}
	if actions[0].SystemObservedAt == nil || !actions[0].SystemObservedAt.Equal(observedAt) ||
		actions[0].RecordedAt == nil || !actions[0].RecordedAt.After(observedAt) {
		t.Fatalf("corporate action must preserve separate first-observed and DB-recorded times: %+v", actions[0])
	}

	status := model.SecurityTradingStatusSnapshot{
		Symbol:           symbol,
		TradeDate:        "2026-10-29",
		Source:           "integration-audit",
		SourceVersion:    "v1",
		AvailableAt:      &availableAt,
		FetchedAt:        fetchedAt,
		SystemObservedAt: &observedAt,
		QualityStatus:    model.QualityDegraded,
	}
	if err := store.SaveSecurityTradingStatus(ctx, &status); err != nil {
		t.Fatalf("save security trading-status revision: %v", err)
	}
	statuses, err := store.ListSecurityTradingStatusAsOf(ctx, symbol, "2026-10-29", asOf)
	if err != nil || len(statuses) != 1 {
		t.Fatalf("read security trading-status revision: rows=%+v err=%v", statuses, err)
	}
	if statuses[0].SystemObservedAt == nil || !statuses[0].SystemObservedAt.Equal(observedAt) ||
		statuses[0].RecordedAt == nil || !statuses[0].RecordedAt.After(observedAt) {
		t.Fatalf("security trading status must preserve separate first-observed and DB-recorded times: %+v", statuses[0])
	}

}
