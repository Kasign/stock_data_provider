package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"example.com/stock-analysis-flow/internal/news/app"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
)

// TestNewsPublishedAtPITMariaDBIntegration 验证精确时间和日期级时间的历史准入边界。
// Observation 即使晚于研究截止点，只要来源发布时间符合对应精度的 PIT 规则，仍可用于历史回放。
func TestNewsPublishedAtPITMariaDBIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News PublishedAt PIT integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, "news", Migrations()); err != nil {
		t.Fatalf("apply News migrations: %v", err)
	}
	repository, err := NewMySQLRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	newsID := "published-at-pit-news-" + suffix
	observationID := "published-at-pit-observation-" + suffix
	versionID := "published-at-pit-version-" + suffix
	now := time.Now().UTC().Truncate(time.Microsecond)
	publishedAt := now.Add(-2 * time.Hour).Truncate(time.Second)
	// 模拟新闻在历史截止点之后才被采集；观察时间不得替代发布时间，也不得阻断历史读取。
	observedAt := now.Add(-time.Minute)
	cutoff := publishedAt.Add(time.Second)
	retentionUntil := now.Add(time.Hour)

	if err := insertIntegrationNewsItem(ctx, db, newsID); err != nil {
		t.Fatalf("insert News item: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE news_items SET published_at = ? WHERE news_id = ?", publishedAt, newsID); err != nil {
		t.Fatalf("set News published_at: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_observations
		(observation_id, idempotency_key, source_id, provider_code, candidate_json,
		 observed_at, identity_status, news_id, retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		observationID, observationID+"-key", "published-at-pit-source", "test-provider",
		[]byte(`{"title":"PublishedAt PIT fixture"}`), observedAt, "matched", newsID, retentionUntil,
	); err != nil {
		t.Fatalf("insert Observation: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_item_versions
		(version_id, news_id, version_no, fingerprint, title, content_json, published_at, observed_at, observation_id)
		VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?)`,
		versionID, newsID, strings.Repeat("a", 64), "PublishedAt PIT fixture",
		[]byte(`{"title":"PublishedAt PIT fixture"}`), publishedAt, observedAt, observationID,
	); err != nil {
		t.Fatalf("insert Version: %v", err)
	}

	beforePublication, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: newsID, VersionID: versionID, SystemAsOf: publishedAt.Add(-time.Second),
	})
	if !errors.Is(err, app.ErrEvidencePITNotFound) {
		t.Fatalf("read before PublishedAt returned record=%+v err=%v, want PIT not found", beforePublication, err)
	}

	record, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: newsID, VersionID: versionID, SystemAsOf: cutoff,
	})
	if err != nil {
		t.Fatalf("late-observed historical news should be readable by PublishedAt: %v", err)
	}
	if record.Version.PublishedAt == nil || !record.Version.PublishedAt.Equal(publishedAt) {
		t.Fatalf("Version.PublishedAt = %v, want %s", record.Version.PublishedAt, publishedAt)
	}
	if record.Version.PublishedAt == nil || !record.Version.PublishedAt.Equal(publishedAt) {
		t.Fatalf("Version.PublishedAt = %v, want %s", record.Version.PublishedAt, publishedAt)
	}

	// 同一 NewsID 后来产生了一个发布时间晚于研究日的新版本。
	// Run 的真实 SystemAsOf 可以更晚，但历史研究仍必须使用 TradeDate 的 PublishedAt 截止点。
	laterObservationID := observationID + "-later"
	laterVersionID := versionID + "-later"
	laterPublishedAt := publishedAt.Add(24 * time.Hour)
	if _, err := db.ExecContext(ctx, `INSERT INTO news_observations
		(observation_id, idempotency_key, source_id, provider_code, candidate_json,
		 observed_at, identity_status, news_id, retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		laterObservationID, laterObservationID+"-key", "published-at-pit-source", "test-provider",
		[]byte(`{"title":"Later version"}`), observedAt.Add(time.Hour), "matched", newsID, retentionUntil.Add(time.Hour),
	); err != nil {
		t.Fatalf("insert later Observation: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_item_versions
		(version_id, news_id, version_no, fingerprint, title, content_json, published_at, observed_at, observation_id)
		VALUES (?, ?, 2, ?, ?, ?, ?, ?, ?)`,
		laterVersionID, newsID, strings.Repeat("b", 64), "Later version",
		[]byte(`{"title":"Later version"}`), laterPublishedAt, observedAt.Add(time.Hour), laterObservationID,
	); err != nil {
		t.Fatalf("insert later Version: %v", err)
	}
	laterSystemAsOf := now.Add(48 * time.Hour)
	historical, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: newsID, SystemAsOf: laterSystemAsOf, PublishedAtTo: &cutoff,
	})
	if err != nil {
		t.Fatalf("historical read with TradeDate cutoff: %v", err)
	}
	if historical.Version.ID != versionID {
		t.Fatalf("historical read selected version %q, want pre-cutoff version %q", historical.Version.ID, versionID)
	}

	// 如果 TradeDate 日末晚于 Run 创建时点，实际可见上限仍必须由 SystemAsOf 收紧。
	futureTradeDateCutoff := laterPublishedAt.Add(time.Hour)
	earlySystemAsOf := publishedAt.Add(time.Hour)
	earlySystemRead, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: newsID, SystemAsOf: earlySystemAsOf, PublishedAtTo: &futureTradeDateCutoff,
	})
	if err != nil {
		t.Fatalf("read with future TradeDate cutoff and earlier SystemAsOf: %v", err)
	}
	if earlySystemRead.Version.ID != versionID {
		t.Fatalf("effective cutoff ignored SystemAsOf: selected version %q, want %q", earlySystemRead.Version.ID, versionID)
	}

	records, err := repository.ListEvidenceVersionsAt(ctx, app.ListEvidenceRequest{
		CallerRef: "service:research", PurposeCode: app.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: app.EvidenceContentMetadata, SystemAsOf: cutoff,
		Filters: &app.EvidenceQueryFilters{NewsIDs: []string{newsID}}, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("list historical News by PublishedAt: %v", err)
	}
	if len(records) != 1 || records[0].Version.ID != versionID {
		t.Fatalf("historical versions count=%d, got version=%q want=%q", len(records), func() string {
			if len(records) == 0 {
				return ""
			}
			return records[0].Version.ID
		}(), versionID)
	}
}

func TestNewsPublishedDatePITMariaDBIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News PublishedDate PIT integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, "news", Migrations()); err != nil {
		t.Fatalf("apply News migrations: %v", err)
	}
	repository, err := NewMySQLRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	newsID := "published-date-pit-news-" + suffix
	observationID := "published-date-pit-observation-" + suffix
	versionID := "published-date-pit-version-" + suffix
	publishedDate := "2026-11-04"
	sameDayCutoff := time.Date(2026, 11, 4, 15, 59, 59, 0, time.UTC)
	nextDayCutoff := time.Date(2026, 11, 4, 16, 0, 0, 0, time.UTC)
	observedAt := time.Now().UTC().Add(time.Minute)
	retentionUntil := observedAt.Add(time.Hour)
	if err := insertIntegrationNewsItem(ctx, db, newsID); err != nil {
		t.Fatalf("insert News item: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE news_items SET published_date = ?, published_at = NULL WHERE news_id = ?", publishedDate, newsID); err != nil {
		t.Fatalf("set News published_date: %v", err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO news_observations (observation_id, idempotency_key, source_id, provider_code, candidate_json, observed_at, identity_status, news_id, retention_until) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		observationID, observationID+"-key", "published-date-pit-source", "test-provider",
		[]byte("{\"title\":\"PublishedDate PIT fixture\",\"published_date\":\"2026-11-04\"}"), observedAt, "matched", newsID, retentionUntil); err != nil {
		t.Fatalf("insert date-only Observation: %v", err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO news_item_versions (version_id, news_id, version_no, fingerprint, title, content_json, published_date, observed_at, observation_id) VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?)",
		versionID, newsID, strings.Repeat("c", 64), "PublishedDate PIT fixture",
		[]byte("{\"title\":\"PublishedDate PIT fixture\"}"), publishedDate, observedAt, observationID); err != nil {
		t.Fatalf("insert date-only Version: %v", err)
	}
	if _, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{NewsID: newsID, VersionID: versionID, SystemAsOf: sameDayCutoff}); !errors.Is(err, app.ErrEvidencePITNotFound) {
		t.Fatalf("date-only News must be hidden before Shanghai day end, got %v", err)
	}
	record, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{NewsID: newsID, VersionID: versionID, SystemAsOf: nextDayCutoff})
	if err != nil {
		t.Fatalf("date-only News should be visible after Shanghai day end: %v", err)
	}
	if record.Version.PublishedAt != nil || record.Version.PublishedDate != publishedDate {
		t.Fatalf("date-only publication was changed: %+v", record.Version)
	}

	// 日期级发布时间不能证明发生在同一天的盘中查询起点之后；只有上海零点起点可以包含整天。
	middayFrom := time.Date(2026, 11, 4, 4, 0, 0, 0, time.UTC)    // 上海时间 12:00
	midnightFrom := time.Date(2026, 11, 3, 16, 0, 0, 0, time.UTC) // 上海时间 11 月 4 日 00:00
	rangeRequest := app.ListEvidenceRequest{
		CallerRef: "service:research", PurposeCode: app.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: app.EvidenceContentMetadata, SystemAsOf: nextDayCutoff,
		Filters:  &app.EvidenceQueryFilters{NewsIDs: []string{newsID}, PublishedAtFrom: &middayFrom},
		PageSize: 10,
	}
	middayRecords, err := repository.ListEvidenceVersionsAt(ctx, rangeRequest)
	if err != nil {
		t.Fatalf("list date-only News from midday: %v", err)
	}
	if len(middayRecords) != 0 {
		t.Fatalf("date-only News must not be included after an unprovable same-day lower bound, got %d", len(middayRecords))
	}
	rangeRequest.Filters.PublishedAtFrom = &midnightFrom
	midnightRecords, err := repository.ListEvidenceVersionsAt(ctx, rangeRequest)
	if err != nil {
		t.Fatalf("list date-only News from Shanghai midnight: %v", err)
	}
	if len(midnightRecords) != 1 {
		t.Fatalf("date-only News should be included from Shanghai midnight, got %d", len(midnightRecords))
	}

	// 同一上海自然日内，日期级记录与精确时刻记录无法证明先后，必须整体标记歧义。
	exactVersionID := versionID + "-exact"
	exactPublishedAt := time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC) // 上海时间 16:00
	exactObservationID := observationID + "-exact"
	if _, err := db.ExecContext(ctx, "INSERT INTO news_observations (observation_id, idempotency_key, source_id, provider_code, candidate_json, observed_at, identity_status, news_id, retention_until) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		exactObservationID, exactObservationID+"-key", "published-date-pit-source", "test-provider",
		[]byte("{\"title\":\"Exact time version\"}"), observedAt.Add(time.Second), "matched", newsID, retentionUntil); err != nil {
		t.Fatalf("insert exact-time Observation: %v", err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO news_item_versions (version_id, news_id, version_no, fingerprint, title, content_json, published_at, observed_at, observation_id) VALUES (?, ?, 2, ?, ?, ?, ?, ?, ?)",
		exactVersionID, newsID, strings.Repeat("d", 64), "Exact time version",
		[]byte("{\"title\":\"Exact time version\"}"), exactPublishedAt, observedAt.Add(time.Second), exactObservationID); err != nil {
		t.Fatalf("insert exact-time Version: %v", err)
	}
	if _, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{NewsID: newsID, SystemAsOf: nextDayCutoff}); !errors.Is(err, app.ErrEvidenceVersionAmbiguous) {
		t.Fatalf("same Shanghai date without comparable precision must be ambiguous, got %v", err)
	}
	request := app.ListEvidenceRequest{
		CallerRef: "service:research", PurposeCode: app.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: app.EvidenceContentMetadata, SystemAsOf: nextDayCutoff,
		Filters: &app.EvidenceQueryFilters{NewsIDs: []string{newsID}, PublishedAtTo: &nextDayCutoff}, PageSize: 10,
	}
	count, err := repository.CountAmbiguousEvidenceVersionsAt(ctx, request)
	if err != nil || count != 1 {
		t.Fatalf("ambiguous date-only/exact versions count=%d err=%v, want 1", count, err)
	}
	listed, err := repository.ListEvidenceVersionsAt(ctx, request)
	if err != nil {
		t.Fatalf("list ambiguous date-only versions: %v", err)
	}
	if len(listed) != 0 {
		t.Fatalf("ambiguous same-day versions must be excluded from List, got %+v", listed)
	}
}
