package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	sourceadapter "example.com/stock-analysis-flow/internal/news/adapters/source"
	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
)

func insertIntegrationNewsItem(ctx context.Context, db *sql.DB, newsID string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO news_items
		(news_id, title, content_json, content_fingerprint)
		VALUES (?, 'integration fixture', JSON_OBJECT(), REPEAT('0', 64))`, newsID)
	return err
}

// integrationFeedTransport 只替代外部网络；采集、授权复核和正式入库仍走真实 Application 用例。
type integrationFeedTransport struct {
	body string
}

func (t integrationFeedTransport) Do(_ context.Context, _ string, _ string, request *http.Request) (*http.Response, error) {
	if request == nil || request.URL == nil || request.URL.Host != "feed.example" {
		return nil, errors.New("unexpected integration feed request")
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/rss+xml; charset=utf-8"}},
		Body:       io.NopCloser(strings.NewReader(t.body)),
		Request:    request,
	}, nil
}

func integrationFeedPayload(candidate domain.Candidate, content domain.ContentLayers) string {
	description := content.SourceSummary
	if description == "" {
		description = candidate.ProviderSummary
	}
	publishedAt := candidate.PublishedAtRaw
	if publishedAt == "" && candidate.PublishedAt != nil {
		publishedAt = candidate.PublishedAt.UTC().Format(time.RFC3339)
	}
	item := "<item>"
	if candidate.SourceItemID != "" {
		item += "<guid isPermaLink=\"false\">" + html.EscapeString(candidate.SourceItemID) + "</guid>"
	}
	if candidate.Title != "" {
		item += "<title>" + html.EscapeString(candidate.Title) + "</title>"
	}
	if candidate.RawURL != "" {
		item += "<link>" + html.EscapeString(candidate.RawURL) + "</link>"
	}
	if description != "" {
		item += "<description>" + html.EscapeString(description) + "</description>"
	}
	if publishedAt != "" {
		item += "<pubDate>" + html.EscapeString(publishedAt) + "</pubDate>"
	}
	item += "</item>"
	return "<?xml version=\"1.0\"?><rss version=\"2.0\"><channel><title>Integration Feed</title>" + item + "</channel></rss>"
}

// ingestIntegrationFeed 通过真实 CollectSource 和 IngestCollectedSource 驱动 MariaDB。
// 只有 HTTP 传输被替换为固定 RSS 响应；身份解析、事务、策略校验和版本写入均为生产实现。
func ingestIntegrationFeed(
	ctx context.Context,
	repository *MySQLRepository,
	publisher *app.PublishNewsPolicyVersion,
	newID func() string,
	sourceID, idempotencyPrefix string,
	candidate domain.Candidate,
	urlPolicy domain.SourceURLPolicy,
	contentLayers ...domain.ContentLayers,
) (domain.Observation, error) {
	const retention = 24 * time.Hour
	sourcePolicy := domain.SourcePolicy{
		Status:               domain.AuthorizationApproved,
		AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
		AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:  []domain.ContentKind{domain.ContentAbstract},
		AllowedStorageModes:  []domain.StorageMode{domain.StorageTransient, domain.StoragePersistentExcerpt},
		MaxRetention:         retention,
		EvidenceRef:          "integration-source-evidence",
	}
	policyPayload, err := json.Marshal(sourcePolicy)
	if err != nil {
		return domain.Observation{}, err
	}
	if err := publisher.Execute(ctx, domain.NewsPolicyTypeSource, sourceID, "integration-source-v1", policyPayload); err != nil {
		return domain.Observation{}, fmt.Errorf("publish integration source policy: %w", err)
	}
	endpointRetention := retention
	endpointPolicy := &domain.EndpointPolicy{
		Status:               domain.AuthorizationApproved,
		AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
		AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:  []domain.ContentKind{domain.ContentAbstract},
		AllowedStorageModes:  []domain.StorageMode{domain.StorageTransient, domain.StoragePersistentExcerpt},
		MaxRetention:         &endpointRetention,
		EvidenceRef:          "integration-endpoint-evidence",
	}
	endpointPayload, err := json.Marshal(endpointPolicy)
	if err != nil {
		return domain.Observation{}, err
	}
	if err := publisher.Execute(ctx, domain.NewsPolicyTypeEndpoint, "rss-main", "integration-endpoint-v1", endpointPayload); err != nil {
		return domain.Observation{}, fmt.Errorf("publish integration endpoint policy: %w", err)
	}

	allowedSchemes := append([]string(nil), urlPolicy.AllowedSchemes...)
	if len(allowedSchemes) == 0 {
		allowedSchemes = []string{"https"}
	}
	allowedHosts := append([]string(nil), urlPolicy.AllowedHosts...)
	allowedHosts = append(allowedHosts, "feed.example")
	registration := app.SourceEndpointRegistration{
		SourceID: sourceID, EndpointID: "rss-main", Enabled: true,
		URL: "https://feed.example/rss", PublisherName: candidate.PublisherName,
		PublisherDomain: candidate.PublisherDomain, AccessMethod: domain.AccessRSS,
		SourcePolicy: sourcePolicy, SourcePolicyVersionID: "integration-source-v1",
		EndpointPolicy: endpointPolicy, EndpointPolicyVersionID: "integration-endpoint-v1",
		URLPolicy: domain.SourceURLPolicy{AllowedSchemes: allowedSchemes, AllowedHosts: allowedHosts},
	}
	if registration.PublisherName == "" {
		registration.PublisherName = "Integration Publisher"
	}
	if registration.PublisherDomain == "" {
		registration.PublisherDomain = "integration.example"
	}
	catalog, err := sourceadapter.NewStaticSourceCatalog([]app.SourceEndpointRegistration{registration})
	if err != nil {
		return domain.Observation{}, fmt.Errorf("create integration source catalog: %w", err)
	}
	content := domain.ContentLayers{}
	if len(contentLayers) > 0 {
		content = domain.NormalizeContentLayers(contentLayers[0])
	}
	collector, err := app.NewCollectSourceWithPolicyResolver(
		catalog, integrationFeedTransport{body: integrationFeedPayload(candidate, content)}, repository,
	)
	if err != nil {
		return domain.Observation{}, err
	}
	collection, err := collector.Execute(ctx, app.CollectSourceRequest{
		SourceID: sourceID, EndpointID: "rss-main",
		Purpose: domain.PurposeInternalPersonalResearch, ContentKind: domain.ContentAbstract,
		StorageMode: domain.StorageTransient, Retention: retention, MaxEntries: 10,
	})
	if err != nil {
		return domain.Observation{}, fmt.Errorf("collect integration RSS: %w", err)
	}
	ingester, err := app.NewIngestCollectedSource(repository, newID, catalog)
	if err != nil {
		return domain.Observation{}, err
	}
	observations, err := ingester.Execute(ctx, app.IngestCollectedSourceRequest{
		Collection: collection, IdempotencyPrefix: idempotencyPrefix,
		Purpose: domain.PurposeInternalPersonalResearch, Retention: retention,
	})
	if err != nil {
		return domain.Observation{}, err
	}
	if len(observations) != 1 {
		return domain.Observation{}, fmt.Errorf("formal feed ingest returned %d observations, want 1", len(observations))
	}
	return observations[0], nil
}

func canonicalHashForIntegration(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func loadPersistedObservationTime(t *testing.T, ctx context.Context, db *sql.DB, observationID string) time.Time {
	t.Helper()
	var observedAt time.Time
	if err := db.QueryRowContext(ctx, "SELECT observed_at FROM news_observations WHERE observation_id = ?", observationID).Scan(&observedAt); err != nil {
		t.Fatalf("read persisted Observation timestamp %s: %v", observationID, err)
	}
	return observedAt
}

func applyNewsBaselineAndVerifySchema(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	migrations := Migrations()
	if len(migrations) != 1 || migrations[0].Version != 1 || len(migrations[0].Statements) != 7 {
		t.Fatalf("News migration baseline = %#v, want one V1 with seven tables", migrations)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, MigrationNamespace, migrations); err != nil {
		t.Fatalf("apply News baseline: %v", err)
	}
	if err := ValidateSchema(ctx, db); err != nil {
		t.Fatalf("validate News baseline schema: %v", err)
	}
	for _, column := range []string{
		"canonical_url", "canonical_url_hash", "title", "content_json", "content_fingerprint",
	} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns
			WHERE table_schema = DATABASE() AND table_name = 'news_items' AND column_name = ?`, column,
		).Scan(&count); err != nil {
			t.Fatalf("inspect News baseline column %s: %v", column, err)
		}
		if count != 1 {
			t.Fatalf("News baseline is missing news_items.%s", column)
		}
	}
}

func TestNewsMariaDBApplicationIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(8)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		t.Fatalf("MariaDB ping failed: %v", err)
	}
	defer db.Close()

	applyNewsBaselineAndVerifySchema(t, ctx, db)
	// Re-applying the same immutable migration set must be a no-op.
	if err := platformstorage.ApplyMigrations(ctx, db, "news", Migrations()); err != nil {
		t.Fatalf("re-apply News migrations: %v", err)
	}

	repository, err := NewMySQLRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.Ping(ctx); err != nil {
		t.Fatalf("News storage ping: %v", err)
	}
	missingTables, err := repository.MissingSchemaTables(ctx)
	if err != nil {
		t.Fatalf("News schema probe: %v", err)
	}
	if len(missingTables) != 0 {
		t.Fatalf("News schema missing tables: %v", missingTables)
	}

	publisher, err := app.NewPublishNewsPolicyVersion(repository)
	if err != nil {
		t.Fatal(err)
	}

	snapshotCreatedAt := time.Now().UTC()
	snapshot := app.EvidenceSnapshot{
		SnapshotRef:           fmt.Sprintf("news-snapshot-it-%d", time.Now().UnixNano()),
		CallerRef:             "service:researchflow",
		PurposeCode:           app.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: app.EvidenceContentSummary,
		FiltersFingerprint:    strings.Repeat("a", 64),
		PageSize:              20,
		SystemAsOf:            snapshotCreatedAt.Add(-time.Minute),
		SortVersion:           "news-evidence-v1",
		CreatedAt:             snapshotCreatedAt,
		ExpiresAt:             snapshotCreatedAt.Add(app.EvidenceSnapshotTTL),
		Items: []app.EvidenceSnapshotItem{{
			NewsID: "news-it-item-1", VersionID: "news-it-version-1",
			ObservationID:    "news-it-observation-1",
			SystemObservedAt: snapshotCreatedAt.Add(-2 * time.Minute),
		}},
	}
	if err := repository.CreateEvidenceSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("create evidence snapshot: %v", err)
	}
	if err := repository.CreateEvidenceSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("idempotent evidence snapshot create: %v", err)
	}

	// Concurrent retries with the same immutable reference and payload must
	// converge to the already persisted row instead of surfacing duplicate-key errors.
	const snapshotRetryWorkers = 8
	snapshotRetryErrors := make(chan error, snapshotRetryWorkers)
	var snapshotRetryWait sync.WaitGroup
	for index := 0; index < snapshotRetryWorkers; index++ {
		snapshotRetryWait.Add(1)
		go func() {
			defer snapshotRetryWait.Done()
			snapshotRetryErrors <- repository.CreateEvidenceSnapshot(ctx, snapshot)
		}()
	}
	snapshotRetryWait.Wait()
	close(snapshotRetryErrors)
	for retryErr := range snapshotRetryErrors {
		if retryErr != nil {
			t.Fatalf("concurrent idempotent evidence snapshot create: %v", retryErr)
		}
	}
	loadedSnapshot, err := repository.GetEvidenceSnapshot(ctx, snapshot.SnapshotRef, snapshot.CallerRef, snapshotCreatedAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("get evidence snapshot: %v", err)
	}
	if len(loadedSnapshot.Items) != 1 ||
		loadedSnapshot.Items[0].VersionID != snapshot.Items[0].VersionID ||
		loadedSnapshot.PurposeCode != snapshot.PurposeCode ||
		loadedSnapshot.RequestedContentLevel != snapshot.RequestedContentLevel {
		t.Fatalf("evidence snapshot payload changed: %+v", loadedSnapshot)
	}

	var storedEvidenceHash string
	if err := db.QueryRowContext(ctx,
		"SELECT payload_hash FROM news_evidence_snapshots WHERE snapshot_ref = ?",
		snapshot.SnapshotRef,
	).Scan(&storedEvidenceHash); err != nil {
		t.Fatalf("read evidence payload hash: %v", err)
	}
	tamperedEvidenceHash := strings.Repeat("0", 64)
	if storedEvidenceHash == tamperedEvidenceHash {
		tamperedEvidenceHash = strings.Repeat("1", 64)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET payload_hash = ? WHERE snapshot_ref = ?",
		tamperedEvidenceHash, snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("tamper evidence snapshot payload hash: %v", err)
	}
	_, evidenceTamperErr := repository.GetEvidenceSnapshot(ctx, snapshot.SnapshotRef, snapshot.CallerRef, snapshotCreatedAt.Add(time.Minute))
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET payload_hash = ? WHERE snapshot_ref = ?",
		storedEvidenceHash, snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("restore evidence snapshot payload hash: %v", err)
	}
	if !errors.Is(evidenceTamperErr, app.ErrInvalidEvidenceSnapshot) {
		t.Fatalf("tampered evidence snapshot error = %v, want invalid snapshot", evidenceTamperErr)
	}
	// The denormalized lookup columns are part of the immutable snapshot
	// envelope and must agree with the hash-verified JSON payload.
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET page_size = page_size + 1 WHERE snapshot_ref = ?",
		snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("tamper evidence snapshot metadata: %v", err)
	}
	_, evidenceMetadataTamperErr := repository.GetEvidenceSnapshot(ctx, snapshot.SnapshotRef, snapshot.CallerRef, snapshotCreatedAt.Add(time.Minute))
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET page_size = ? WHERE snapshot_ref = ?",
		snapshot.PageSize, snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("restore evidence snapshot metadata: %v", err)
	}
	if !errors.Is(evidenceMetadataTamperErr, app.ErrInvalidEvidenceSnapshot) {
		t.Fatalf("tampered evidence snapshot metadata error = %v, want invalid snapshot", evidenceMetadataTamperErr)
	}
	// Idempotent replay must reject a matching payload hash with a corrupted
	// denormalized envelope instead of reporting a successful create.
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET caller_ref = ? WHERE snapshot_ref = ?",
		"service:tampered", snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("tamper evidence snapshot caller envelope: %v", err)
	}
	if err := repository.CreateEvidenceSnapshot(ctx, snapshot); !errors.Is(err, app.ErrInvalidEvidenceSnapshot) {
		t.Fatalf("idempotent create with tampered envelope error = %v, want invalid snapshot", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET caller_ref = ? WHERE snapshot_ref = ?",
		snapshot.CallerRef, snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("restore evidence snapshot caller envelope: %v", err)
	}
	if err := repository.CreateEvidenceSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("idempotent create after envelope restoration: %v", err)
	}
	var originalEvidencePayload []byte
	if err := db.QueryRowContext(ctx,
		"SELECT payload_json FROM news_evidence_snapshots WHERE snapshot_ref = ?",
		snapshot.SnapshotRef,
	).Scan(&originalEvidencePayload); err != nil {
		t.Fatalf("read original evidence payload: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET payload_json = JSON_OBJECT('tampered', 'payload') WHERE snapshot_ref = ?",
		snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("tamper evidence snapshot payload: %v", err)
	}
	if err := repository.CreateEvidenceSnapshot(ctx, snapshot); !errors.Is(err, app.ErrInvalidEvidenceSnapshot) {
		t.Fatalf("idempotent create with tampered payload error = %v, want invalid snapshot", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET payload_json = ? WHERE snapshot_ref = ?",
		originalEvidencePayload, snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("restore evidence snapshot payload: %v", err)
	}
	if err := repository.CreateEvidenceSnapshot(ctx, snapshot); err != nil {
		t.Fatalf("idempotent create after payload restoration: %v", err)
	}
	// Read must independently verify the payload bytes and enforce the same
	// size ceiling as Create/replay before hashing or JSON decoding.
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET payload_json = JSON_OBJECT('tampered', 'payload') WHERE snapshot_ref = ?",
		snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("tamper evidence payload before read: %v", err)
	}
	if _, err := repository.GetEvidenceSnapshot(ctx, snapshot.SnapshotRef, snapshot.CallerRef, snapshotCreatedAt.Add(time.Minute)); !errors.Is(err, app.ErrInvalidEvidenceSnapshot) {
		t.Fatalf("get tampered evidence payload error = %v, want invalid snapshot", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET payload_json = ? WHERE snapshot_ref = ?",
		originalEvidencePayload, snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("restore evidence payload after read tamper: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET payload_json = JSON_OBJECT('padding', REPEAT('x', ?)) WHERE snapshot_ref = ?",
		maximumEvidenceSnapshotBytes+1, snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("oversize evidence payload before read: %v", err)
	}
	if _, err := repository.GetEvidenceSnapshot(ctx, snapshot.SnapshotRef, snapshot.CallerRef, snapshotCreatedAt.Add(time.Minute)); !errors.Is(err, app.ErrInvalidEvidenceSnapshot) {
		t.Fatalf("get oversized evidence payload error = %v, want invalid snapshot", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE news_evidence_snapshots SET payload_json = ? WHERE snapshot_ref = ?",
		originalEvidencePayload, snapshot.SnapshotRef,
	); err != nil {
		t.Fatalf("restore evidence payload after size test: %v", err)
	}
	conflictingSnapshot := snapshot
	conflictingSnapshot.PageSize++
	if err := repository.CreateEvidenceSnapshot(ctx, conflictingSnapshot); !errors.Is(err, app.ErrEvidenceSnapshotConflict) {
		t.Fatalf("conflicting evidence snapshot create error = %v", err)
	}
	if _, err := repository.GetEvidenceSnapshot(ctx, snapshot.SnapshotRef, "different-caller", snapshotCreatedAt.Add(time.Minute)); !errors.Is(err, app.ErrEvidenceSnapshotUnavailable) {
		t.Fatalf("snapshot caller mismatch error = %v", err)
	}
	if _, err := repository.GetEvidenceSnapshot(ctx, snapshot.SnapshotRef, snapshot.CallerRef, snapshot.ExpiresAt); !errors.Is(err, app.ErrEvidenceSnapshotUnavailable) {
		t.Fatalf("expired evidence snapshot error = %v", err)
	}
	deleted, err := repository.DeleteExpiredEvidenceSnapshots(ctx, snapshot.ExpiresAt, 100)
	if err != nil || deleted < 1 {
		t.Fatalf("delete expired evidence snapshots: deleted=%d err=%v", deleted, err)
	}
	var remainingSnapshotRows int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM news_evidence_snapshots WHERE snapshot_ref = ?",
		snapshot.SnapshotRef,
	).Scan(&remainingSnapshotRows); err != nil {
		t.Fatalf("count deleted evidence snapshot: %v", err)
	}
	if remainingSnapshotRows != 0 {
		t.Fatalf("expired evidence snapshot rows remaining=%d, want 0", remainingSnapshotRows)
	}
	// 清理完成后，读取端必须将已删除的 Snapshot 视为不可用，
	// 不得因为 payload 曾经存在而返回缓存或残留内容。
	if _, err := repository.GetEvidenceSnapshot(ctx, snapshot.SnapshotRef, snapshot.CallerRef, snapshot.ExpiresAt); !errors.Is(err, app.ErrEvidenceSnapshotUnavailable) {
		t.Fatalf("get deleted evidence snapshot error = %v, want unavailable", err)
	}
	repeatedDeleted, err := repository.DeleteExpiredEvidenceSnapshots(ctx, snapshot.ExpiresAt, 100)
	if err != nil || repeatedDeleted != 0 {
		t.Fatalf("repeat expired snapshot cleanup: deleted=%d err=%v, want 0 and nil", repeatedDeleted, err)
	}

	// 并发清理 Worker 使用不同请求处理同一批到期 Snapshot；总删除数必须
	// 等于到期记录数，且每个 Worker 不得超过自己的批次上限。
	concurrentSnapshotCreatedAt := time.Now().UTC().Add(-time.Second)
	concurrentSnapshots := make([]app.EvidenceSnapshot, 4)
	for index := range concurrentSnapshots {
		concurrentSnapshot := snapshot
		concurrentSnapshot.SnapshotRef = fmt.Sprintf("news-snapshot-cleanup-concurrent-%d-%d", time.Now().UnixNano(), index)
		concurrentSnapshot.CreatedAt = concurrentSnapshotCreatedAt
		concurrentSnapshot.SystemAsOf = concurrentSnapshotCreatedAt.Add(-time.Minute)
		concurrentSnapshot.ExpiresAt = concurrentSnapshotCreatedAt.Add(app.EvidenceSnapshotTTL)
		concurrentSnapshot.Items = append([]app.EvidenceSnapshotItem(nil), snapshot.Items...)
		concurrentSnapshot.Items[0].SystemObservedAt = concurrentSnapshotCreatedAt.Add(-2 * time.Minute)
		concurrentSnapshots[index] = concurrentSnapshot
		if err := repository.CreateEvidenceSnapshot(ctx, concurrentSnapshot); err != nil {
			t.Fatalf("create concurrent cleanup snapshot %d: %v", index, err)
		}
	}
	concurrentCleanupAt := concurrentSnapshots[0].ExpiresAt
	type snapshotCleanupOutcome struct {
		deleted int64
		err     error
	}
	const snapshotCleanupWorkers = 2
	snapshotCleanupOutcomes := make(chan snapshotCleanupOutcome, snapshotCleanupWorkers)
	var snapshotCleanupWait sync.WaitGroup
	for worker := 0; worker < snapshotCleanupWorkers; worker++ {
		snapshotCleanupWait.Add(1)
		go func() {
			defer snapshotCleanupWait.Done()
			deleted, cleanupErr := repository.DeleteExpiredEvidenceSnapshots(ctx, concurrentCleanupAt, 2)
			snapshotCleanupOutcomes <- snapshotCleanupOutcome{deleted: deleted, err: cleanupErr}
		}()
	}
	snapshotCleanupWait.Wait()
	close(snapshotCleanupOutcomes)
	var concurrentDeleted int64
	for outcome := range snapshotCleanupOutcomes {
		if outcome.err != nil {
			t.Fatalf("concurrent evidence snapshot cleanup failed: %v", outcome.err)
		}
		if outcome.deleted < 0 || outcome.deleted > 2 {
			t.Fatalf("concurrent evidence snapshot cleanup deleted=%d, want 0..2", outcome.deleted)
		}
		concurrentDeleted += outcome.deleted
	}
	if concurrentDeleted != int64(len(concurrentSnapshots)) {
		t.Fatalf("concurrent evidence snapshot cleanup total=%d, want %d", concurrentDeleted, len(concurrentSnapshots))
	}
	for _, concurrentSnapshot := range concurrentSnapshots {
		var remaining int
		if err := db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM news_evidence_snapshots WHERE snapshot_ref = ?",
			concurrentSnapshot.SnapshotRef,
		).Scan(&remaining); err != nil {
			t.Fatalf("count concurrent cleanup snapshot %s: %v", concurrentSnapshot.SnapshotRef, err)
		}
		if remaining != 0 {
			t.Fatalf("concurrent cleanup snapshot %s remains: %d rows", concurrentSnapshot.SnapshotRef, remaining)
		}
	}
	repeatedConcurrentCleanup, err := repository.DeleteExpiredEvidenceSnapshots(ctx, concurrentCleanupAt, 2)
	if err != nil || repeatedConcurrentCleanup != 0 {
		t.Fatalf("repeat concurrent snapshot cleanup deleted=%d err=%v, want 0 and nil", repeatedConcurrentCleanup, err)
	}
	testRunID := time.Now().UnixNano()
	var idSequence atomic.Uint64
	newID := func() string { return fmt.Sprintf("news-it-%d-%d", testRunID, idSequence.Add(1)) }
	sourceID := fmt.Sprintf("news-it-source-%d", testRunID)
	const workers = 6

	candidate := domain.Candidate{
		SourceItemID:   "native-item-001",
		Title:          "News integration title",
		PublisherName:  "Integration Publisher",
		PublishedAtRaw: "2026-11-06T01:02:03Z",
	}
	observations := make([]domain.Observation, workers)
	errs := make(chan error, workers)
	var wait sync.WaitGroup
	for index := 0; index < workers; index++ {
		index := index
		wait.Add(1)
		go func() {
			defer wait.Done()
			observation, err := ingestIntegrationFeed(ctx, repository, publisher, newID, sourceID, fmt.Sprintf("news-it-key-%d", index), candidate, domain.SourceURLPolicy{})
			if err != nil {
				errs <- err
				return
			}
			observations[index] = observation
		}()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent formal Application ingest failed: %v", err)
	}

	newsID := observations[0].NewsID
	if newsID == "" {
		t.Fatal("identity repository transaction did not create a NewsID")
	}
	for index, observation := range observations {
		if observation.NewsID != newsID {
			t.Fatalf("observation %d NewsID = %q, want %q", index, observation.NewsID, newsID)
		}
	}
	var itemCount int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(DISTINCT news_id) FROM news_observations WHERE source_id = ? AND news_id IS NOT NULL", sourceID,
	).Scan(&itemCount); err != nil {
		t.Fatal(err)
	}
	if itemCount != 1 {
		t.Fatalf("concurrent Application ingests created %d News items, want 1", itemCount)
	}

	// 不同来源并发发现同一规范 URL，必须全局复用同一个新闻主体。
	urlPolicy := domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"news.example"}}
	urlCandidate := domain.Candidate{
		SourceItemID: "same-native-id", RawURL: "https://news.example/global-story", Title: "Global URL identity",
	}
	urlObservations := make([]domain.Observation, 2)
	urlErrors := make(chan error, 2)
	var urlWait sync.WaitGroup
	for index := 0; index < 2; index++ {
		index := index
		urlWait.Add(1)
		go func() {
			defer urlWait.Done()
			source := fmt.Sprintf("%s-url-source-%d", sourceID, index)
			observation, ingestErr := ingestIntegrationFeed(ctx, repository, publisher, newID, source, fmt.Sprintf("url-global-key-%d", index), urlCandidate, urlPolicy)
			if ingestErr != nil {
				urlErrors <- ingestErr
				return
			}
			urlObservations[index] = observation
		}()
	}
	urlWait.Wait()
	close(urlErrors)
	for ingestErr := range urlErrors {
		t.Fatalf("cross-source canonical URL ingest failed: %v", ingestErr)
	}
	if urlObservations[0].NewsID == "" || urlObservations[0].NewsID != urlObservations[1].NewsID {
		t.Fatalf("cross-source URL did not resolve to one NewsID: %+v", urlObservations)
	}
	var globalURLItemCount, globalURLIdentityCount int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM news_items WHERE canonical_url_hash = ?",
		canonicalHashForIntegration("https://news.example/global-story"),
	).Scan(&globalURLItemCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM news_identifiers WHERE news_id = ?", urlObservations[0].NewsID,
	).Scan(&globalURLIdentityCount); err != nil {
		t.Fatal(err)
	}
	if globalURLItemCount != 1 || globalURLIdentityCount != 2 {
		t.Fatalf("global URL deduplication produced items=%d source identities=%d, want 1 and 2",
			globalURLItemCount, globalURLIdentityCount)
	}
	conflictObservation, err := ingestIntegrationFeed(
		ctx, repository, publisher, newID, fmt.Sprintf("%s-url-source-%d", sourceID, 0), "url-native-id-conflict",
		domain.Candidate{
			SourceItemID: "same-native-id", RawURL: "https://news.example/different-story",
			Title: "Different URL",
		}, urlPolicy,
	)
	if err != nil {
		t.Fatalf("same-source native ID / different URL conflict: %v", err)
	}
	if conflictObservation.IdentityStatus != domain.ObservationConflict ||
		conflictObservation.ReasonCode != "news.identity.canonical_url_mismatch" ||
		conflictObservation.NewsID != "" {
		t.Fatalf("same-source native ID was incorrectly merged across different URLs: %+v", conflictObservation)
	}

	replayed, err := ingestIntegrationFeed(ctx, repository, publisher, newID, sourceID, "news-it-key-0", candidate, domain.SourceURLPolicy{})
	if err != nil {
		t.Fatalf("same-payload idempotency replay failed: %v", err)
	}
	if replayed.ID != observations[0].ID || replayed.NewsID != newsID {
		t.Fatalf("idempotency replay returned a different Observation: %#v", replayed)
	}

	// 已有来源原生身份后补充规范 URL：更新主体身份，但不得制造内容版本。
	backfilledCandidate := candidate
	backfilledCandidate.RawURL = "https://news.example/native-url-backfill"
	backfilledObservation, err := ingestIntegrationFeed(
		ctx, repository, publisher, newID, sourceID, "news-it-url-backfill",
		backfilledCandidate, urlPolicy,
	)
	if err != nil {
		t.Fatalf("persist canonical URL for existing native identity: %v", err)
	}
	if backfilledObservation.NewsID != newsID || backfilledObservation.IdentityStatus != domain.ObservationMatched {
		t.Fatalf("URL backfill changed native identity: %+v", backfilledObservation)
	}
	var backfilledURL string
	if err := db.QueryRowContext(ctx, "SELECT canonical_url FROM news_items WHERE news_id = ?", newsID).Scan(&backfilledURL); err != nil {
		t.Fatalf("read backfilled canonical URL: %v", err)
	}
	if backfilledURL != backfilledCandidate.RawURL {
		t.Fatalf("canonical URL after identity backfill = %q, want %q", backfilledURL, backfilledCandidate.RawURL)
	}
	var versionsAfterBackfill int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM news_item_versions WHERE news_id = ?", newsID).Scan(&versionsAfterBackfill); err != nil {
		t.Fatalf("count versions after identity backfill: %v", err)
	}
	if versionsAfterBackfill != 1 {
		t.Fatalf("identity-only backfill created %d versions, want 1", versionsAfterBackfill)
	}

	// 让正式 Application 在写完主体、身份和 Observation 后因版本主键冲突失败，
	// 验证这些写入与版本写入确实处于同一 MariaDB 事务。
	rollbackSource := sourceID + "-application-rollback"
	var existingVersionID string
	if err := db.QueryRowContext(ctx, "SELECT version_id FROM news_item_versions WHERE version_id LIKE '%-version' ORDER BY version_id LIMIT 1").Scan(&existingVersionID); err != nil {
		t.Fatalf("select existing version ID for rollback fixture: %v", err)
	}
	collisionBase := strings.TrimSuffix(existingVersionID, "-version")
	if collisionBase == existingVersionID {
		t.Fatalf("unexpected version ID shape for rollback fixture: %q", existingVersionID)
	}
	rollbackIDCalls := 0
	rollbackNewID := func() string {
		rollbackIDCalls++
		switch rollbackIDCalls {
		case 1:
			return rollbackSource + "-observation"
		case 2:
			return rollbackSource + "-item"
		default:
			return collisionBase
		}
	}
	rollbackCandidate := domain.Candidate{
		SourceItemID: "rollback-native-id", RawURL: "https://news.example/rollback",
		Title: "Application transaction rollback",
	}
	_, rollbackErr := ingestIntegrationFeed(
		ctx, repository, publisher, rollbackNewID, rollbackSource, "rollback-application-key",
		rollbackCandidate, urlPolicy,
	)
	if rollbackErr == nil {
		t.Fatal("formal Application ingest unexpectedly succeeded despite duplicate version ID")
	}
	if !errors.Is(rollbackErr, app.ErrIdentityTransaction) || rollbackIDCalls != 3 {
		t.Fatalf("rollback error=%v ID calls=%d, want transaction failure after version ID allocation", rollbackErr, rollbackIDCalls)
	}
	for _, check := range []struct {
		name  string
		query string
		args  []any
	}{
		{name: "news item", query: "SELECT COUNT(*) FROM news_items WHERE canonical_url = ?", args: []any{rollbackCandidate.RawURL}},
		{name: "source identity", query: "SELECT COUNT(*) FROM news_identifiers WHERE source_id = ?", args: []any{rollbackSource}},
		{name: "observation", query: "SELECT COUNT(*) FROM news_observations WHERE source_id = ?", args: []any{rollbackSource}},
	} {
		var count int
		if err := db.QueryRowContext(ctx, check.query, check.args...).Scan(&count); err != nil {
			t.Fatalf("count rolled-back %s: %v", check.name, err)
		}
		if count != 0 {
			t.Fatalf("formal Application rollback left %d %s rows", count, check.name)
		}
	}

	var updateWait sync.WaitGroup
	updateErrors := make(chan error, workers)
	for index := 0; index < workers; index++ {
		index := index
		updateWait.Add(1)
		go func() {
			defer updateWait.Done()
			content := domain.ContentLayers{
				SourceSummary:       fmt.Sprintf("summary revision %d", index),
				SourceSummaryOrigin: domain.ContentOriginFeedSummary,
			}
			observation, err := ingestIntegrationFeed(ctx, repository, publisher, newID, sourceID, fmt.Sprintf("news-it-revision-%d", index),
				candidate, domain.SourceURLPolicy{}, content)
			if err != nil {
				updateErrors <- err
				return
			}
			if observation.NewsID != newsID {
				updateErrors <- fmt.Errorf("revision %d changed news ID to %s", index, observation.NewsID)
			}
		}()
	}
	updateWait.Wait()
	close(updateErrors)
	for err := range updateErrors {
		t.Fatalf("concurrent formal ingest version append failed: %v", err)
	}

	var latest domain.NewsItemVersion
	err = repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		version, exists, err := tx.LatestNewsItemVersion(ctx, newsID)
		if err != nil {
			return err
		}
		if !exists {
			return errors.New("latest version missing")
		}
		latest = version
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var originalObservationID string
	if err := db.QueryRowContext(ctx, `SELECT observation_id FROM news_item_versions
		WHERE news_id = ? AND version_no = 1`, newsID).Scan(&originalObservationID); err != nil {
		t.Fatalf("read original version ObservationID: %v", err)
	}
	var originalVersion domain.NewsItemVersion
	err = repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		version, exists, err := tx.NewsItemVersionByObservationID(ctx, originalObservationID)
		if err != nil {
			return err
		}
		if !exists {
			return errors.New("original Observation version missing")
		}
		originalVersion = version
		return nil
	})
	if err != nil {
		t.Fatalf("read original version by ObservationID: %v", err)
	}
	if originalVersion.VersionNo != 1 || originalVersion.ObservationID != originalObservationID {
		t.Fatalf("original Observation resolved to the wrong version: %+v", originalVersion)
	}

	if latest.VersionNo != workers+1 {
		t.Fatalf("latest VersionNo = %d, want %d (initial plus concurrent content revisions)", latest.VersionNo, workers+1)
	}
	// Feed 描述必须经过真实 RSS 解析、授权层级过滤和正式入库后，
	// 同时落入当前主体与不可变版本，不能只存在于测试构造的内存对象中。
	if latest.Content.SourceSummary == "" || latest.Content.SourceSummaryOrigin != domain.ContentOriginFeedSummary {
		t.Fatalf("latest Feed version content was not persisted: %+v", latest.Content)
	}
	var currentContentJSON []byte
	if err := db.QueryRowContext(ctx, "SELECT content_json FROM news_items WHERE news_id = ?", newsID).Scan(&currentContentJSON); err != nil {
		t.Fatalf("read current News Item content: %v", err)
	}
	var currentContent domain.ContentLayers
	if err := json.Unmarshal(currentContentJSON, &currentContent); err != nil {
		t.Fatalf("decode current News Item content: %v", err)
	}
	if currentContent.SourceSummary != latest.Content.SourceSummary || currentContent.SourceSummaryOrigin != domain.ContentOriginFeedSummary {
		t.Fatalf("current News Item content does not match latest Feed version: current=%+v latest=%+v", currentContent, latest.Content)
	}

	secondSourceID := sourceID + "-second"
	secondCandidate := domain.Candidate{
		SourceItemID: "native-item-002",
		Title:        "Second news item", PublisherName: "Second Publisher",
	}
	secondObservation, err := ingestIntegrationFeed(ctx, repository, publisher, newID, secondSourceID, "news-it-second-key", secondCandidate,
		domain.SourceURLPolicy{}, domain.ContentLayers{
			SourceSummary: "second source summary", SourceSummaryOrigin: domain.ContentOriginFeedSummary,
		})
	if err != nil {
		t.Fatalf("create second news item and version: %v", err)
	}
	var secondVersion struct{ Version domain.NewsItemVersion }
	err = repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		version, exists, err := tx.LatestNewsItemVersion(ctx, secondObservation.NewsID)
		if err != nil {
			return err
		}
		if !exists {
			return errors.New("second news version missing")
		}
		secondVersion.Version = version
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Repository writes DATETIME(6); compare the Version against the persisted Observation
	// timestamp rather than the pre-persistence nanosecond value returned by Application.
	secondObservation.ObservedAt = loadPersistedObservationTime(t, ctx, db, secondObservation.ID)

	// 历史准入只看新闻 PublishedAt；Observation/Version 的采集时间只用于审计。
	observationRetention := secondObservation.ObservedAt.Add(24 * time.Hour)
	if _, err := db.ExecContext(ctx, "UPDATE news_observations SET retention_until = ? WHERE observation_id = ?", observationRetention, secondObservation.ID); err != nil {
		t.Fatalf("set second Observation retention: %v", err)
	}
	if !secondVersion.Version.ObservedAt.Equal(secondObservation.ObservedAt) {
		t.Fatalf("version observed_at %s must equal its source Observation time %s", secondVersion.Version.ObservedAt, secondObservation.ObservedAt)
	}
	publishedAt := secondObservation.ObservedAt.Add(-time.Minute).Truncate(time.Second)
	if _, err := db.ExecContext(ctx, "UPDATE news_item_versions SET published_at = ? WHERE version_id = ?", publishedAt, secondVersion.Version.ID); err != nil {
		t.Fatalf("set version PublishedAt: %v", err)
	}
	secondVersion.Version.PublishedAt = &publishedAt
	beforePublication := app.GetEvidenceRequest{
		NewsID: secondObservation.NewsID, VersionID: secondVersion.Version.ID,
		SystemAsOf: publishedAt.Add(-time.Second),
	}
	if _, err := repository.GetEvidenceVersionAt(ctx, beforePublication); !errors.Is(err, app.ErrEvidencePITNotFound) {
		t.Fatalf("version before PublishedAt error = %v, want PIT not found", err)
	}

	atVersion := app.GetEvidenceRequest{
		NewsID:     secondObservation.NewsID,
		VersionID:  secondVersion.Version.ID,
		SystemAsOf: publishedAt.Add(time.Second),
	}
	pitRecord, err := repository.GetEvidenceVersionAt(ctx, atVersion)
	if err != nil {
		t.Fatalf("get evidence at system_as_of: %v", err)
	}
	if pitRecord.Version.ID != secondVersion.Version.ID ||
		pitRecord.Observation.ID != secondObservation.ID ||
		pitRecord.SourceRef != secondSourceID ||
		pitRecord.ProviderRef != "" {
		t.Fatalf("PIT record mismatch: %+v", pitRecord)
	}
	if !reflect.DeepEqual(pitRecord.Version.Content, domain.ContentLayers{}) {
		t.Fatalf("PIT metadata lookup loaded content before authorization: %+v", pitRecord.Version.Content)
	}

	atomicPolicyVersion := "atomic-source-v1"
	if _, err := db.ExecContext(ctx, "UPDATE news_observations SET source_policy_version_id = ? WHERE observation_id = ?",
		atomicPolicyVersion, secondObservation.ID); err != nil {
		t.Fatalf("set atomic read policy trace: %v", err)
	}
	expectedAtomicContent := secondVersion.Version.Content
	atomicPIT, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: secondObservation.NewsID, VersionID: secondVersion.Version.ID, SystemAsOf: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("reload Evidence PIT metadata for atomic read: %v", err)
	}
	secondObservation = atomicPIT.Observation
	secondVersion.Version = atomicPIT.Version
	atomicPayload, err := json.Marshal(domain.SourcePolicy{
		Status:              domain.AuthorizationApproved,
		AllowedPurposes:     []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds: []domain.ContentKind{domain.ContentAbstract},
		EvidenceRef:         "news-it-atomic-source-evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	atomicPublisher, err := app.NewPublishNewsPolicyVersion(repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicPublisher.Execute(ctx, domain.NewsPolicyTypeSource, secondObservation.SourceID, atomicPolicyVersion, atomicPayload); err != nil {
		t.Fatalf("publish atomic read source policy: %v", err)
	}
	authorizer := app.NewEvaluateNewsEvidenceReadAuthorization()
	authorizeCurrent := func(readCtx context.Context, current domain.CurrentAuthorizationPolicySet, observation domain.Observation) error {
		return authorizer.ExecuteWithCurrentPolicies(readCtx, observation, "research_analysis", domain.AuthorizationContentSummary, current)
	}

	// Source Observation 写入事务也必须锁定同一当前策略指针，避免授权后、持久化前被撤销。
	lockSourceRef := "news-it-source-ingest-lock"
	lockSourceV1 := "news-it-source-ingest-v1"
	lockSourceV2 := "news-it-source-ingest-v2"
	lockPayloadV1, err := json.Marshal(domain.SourcePolicy{
		Status:               domain.AuthorizationApproved,
		AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
		AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:  []domain.ContentKind{domain.ContentAbstract},
		AllowedStorageModes:  []domain.StorageMode{domain.StoragePersistentExcerpt},
		MaxRetention:         time.Hour,
		EvidenceRef:          "news-it-source-ingest-lock-evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicPublisher.Execute(ctx, domain.NewsPolicyTypeSource, lockSourceRef, lockSourceV1, lockPayloadV1); err != nil {
		t.Fatalf("publish source ingest lock policy: %v", err)
	}

	lockEndpointRef := "news-it-source-ingest-endpoint-with-policy"
	lockEndpointVersion := "news-it-source-ingest-endpoint-v1"
	endpointRetention := time.Hour
	endpointPayload, err := json.Marshal(domain.EndpointPolicy{
		Status:               domain.AuthorizationApproved,
		AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
		AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:  []domain.ContentKind{domain.ContentAbstract},
		AllowedStorageModes:  []domain.StorageMode{domain.StoragePersistentExcerpt},
		MaxRetention:         &endpointRetention,
		EvidenceRef:          "news-it-endpoint-ingest-evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicPublisher.Execute(ctx, domain.NewsPolicyTypeEndpoint, lockEndpointRef, lockEndpointVersion, endpointPayload); err != nil {
		t.Fatalf("publish endpoint ingest policy: %v", err)
	}
	lockProviderRef := "news-it-source-ingest-provider-output"
	lockProviderVersion := "news-it-source-ingest-provider-v1"
	providerPayload, err := json.Marshal(domain.ProviderOutputPolicy{
		Status:                  domain.AuthorizationApproved,
		AllowedPurposes:         []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:     []domain.ContentKind{domain.ContentMetadata},
		AllowRequestProcessing:  true,
		MaxRequestRetention:     time.Hour,
		AllowedStorageModes:     []domain.StorageMode{domain.StoragePersistentMetadata},
		MaxPersistenceRetention: time.Hour,
		EvidenceRef:             "news-it-provider-output-ingest-evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicPublisher.Execute(ctx, domain.NewsPolicyTypeProviderOutput, lockProviderRef, lockProviderVersion, providerPayload); err != nil {
		t.Fatalf("publish provider output ingest policy: %v", err)
	}
	var loadedSource domain.SourcePolicy
	var loadedEndpoint *domain.EndpointPolicy
	var loadedProvider *domain.ProviderOutputPolicy
	if err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		policyTx, ok := tx.(app.CurrentIngestPolicyIdentityTransaction)
		if !ok {
			return errors.New("identity transaction lacks current ingest policy lock")
		}
		var loadErr error
		loadedSource, loadedEndpoint, loadedProvider, loadErr = policyTx.LockCurrentIngestPolicies(
			ctx, lockSourceRef, lockSourceV1,
			lockEndpointRef, lockEndpointVersion,
			lockProviderRef, lockProviderVersion,
		)
		return loadErr
	}); err != nil {
		t.Fatalf("load complete current ingest policy set: %v", err)
	}
	if loadedSource.EvidenceRef != "news-it-source-ingest-lock-evidence" ||
		loadedEndpoint == nil || loadedEndpoint.EvidenceRef != "news-it-endpoint-ingest-evidence" ||
		loadedProvider == nil || loadedProvider.EvidenceRef != "news-it-provider-output-ingest-evidence" {
		t.Fatalf("incomplete current ingest policy set: source=%+v endpoint=%+v provider=%+v",
			loadedSource, loadedEndpoint, loadedProvider)
	}
	lockPayloadV2, err := json.Marshal(domain.SourcePolicy{
		Status:               domain.AuthorizationRevoked,
		AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
		AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:  []domain.ContentKind{domain.ContentMetadata},
		AllowedStorageModes:  []domain.StorageMode{domain.StoragePersistentMetadata},
		MaxRetention:         time.Hour,
		EvidenceRef:          "news-it-source-ingest-revoked-evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	// 没有 Endpoint 当前策略行时，Repeatable Read 的 InnoDB gap lock 也必须阻止并发首次发布。
	missingEndpointRef := "news-it-source-ingest-endpoint"
	endpointCreatePayload, err := json.Marshal(domain.EndpointPolicy{
		Status:               domain.AuthorizationApproved,
		AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
		AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:  []domain.ContentKind{domain.ContentMetadata},
		AllowedStorageModes:  []domain.StorageMode{domain.StoragePersistentMetadata},
		MaxRetention:         &endpointRetention,
		EvidenceRef:          "news-it-source-ingest-endpoint-first-publish",
	})
	if err != nil {
		t.Fatal(err)
	}
	sourcePolicyLocked := make(chan struct{})
	releaseSourceWrite := make(chan struct{})
	sourceWriteDone := make(chan error, 1)
	go func() {
		sourceWriteDone <- repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
			policyTx, ok := tx.(app.CurrentIngestPolicyIdentityTransaction)
			if !ok {
				return errors.New("identity transaction lacks source policy lock")
			}
			if _, _, _, err := policyTx.LockCurrentIngestPolicies(
				ctx, lockSourceRef, lockSourceV1, "news-it-source-ingest-endpoint", "", "", "",
			); err != nil {
				return err
			}
			close(sourcePolicyLocked)
			select {
			case <-releaseSourceWrite:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	select {
	case <-sourcePolicyLocked:
	case <-time.After(5 * time.Second):
		close(releaseSourceWrite)
		t.Fatal("source ingest transaction did not lock current policy")
	}
	sourceEndpointPublishDone := make(chan error, 1)
	go func() {
		sourceEndpointPublishDone <- atomicPublisher.Execute(
			ctx, domain.NewsPolicyTypeEndpoint, missingEndpointRef,
			"news-it-source-ingest-endpoint-first", endpointCreatePayload,
		)
	}()
	select {
	case publishErr := <-sourceEndpointPublishDone:
		close(releaseSourceWrite)
		t.Fatalf("first Endpoint policy publication bypassed missing-row lock: %v", publishErr)
	case <-time.After(100 * time.Millisecond):
	}
	sourceRevokeDone := make(chan error, 1)
	go func() {
		sourceRevokeDone <- atomicPublisher.Execute(ctx, domain.NewsPolicyTypeSource, lockSourceRef, lockSourceV2, lockPayloadV2)
	}()
	select {
	case revokeErr := <-sourceRevokeDone:
		close(releaseSourceWrite)
		t.Fatalf("source policy replacement completed while Observation transaction held its lock: %v", revokeErr)
	case <-time.After(100 * time.Millisecond):
	}
	close(releaseSourceWrite)
	if err := <-sourceWriteDone; err != nil {
		t.Fatalf("source Observation transaction: %v", err)
	}
	if err := <-sourceEndpointPublishDone; err != nil {
		t.Fatalf("publish first Endpoint policy after Observation transaction: %v", err)
	}
	if err := <-sourceRevokeDone; err != nil {
		t.Fatalf("publish source policy revocation after Observation transaction: %v", err)
	}
	if err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		policyTx, ok := tx.(app.CurrentIngestPolicyIdentityTransaction)
		if !ok {
			return errors.New("identity transaction lacks source policy lock")
		}
		_, _, _, err := policyTx.LockCurrentIngestPolicies(
			ctx, lockSourceRef, lockSourceV1,
			"news-it-source-ingest-endpoint", "news-it-source-ingest-endpoint-first", "", "",
		)
		return err
	}); !errors.Is(err, app.ErrNewsCurrentPolicyUnavailable) {
		t.Fatalf("stale source policy after committed replacement error = %v, want current policy unavailable", err)
	}

	// Provider Output 策略替换也必须与完整 Observation 写事务共享当前指针锁。
	providerLockSourceRef := "news-it-provider-ingest-lock-source"
	providerLockSourceVersion := "news-it-provider-ingest-source-v1"
	providerLockSourcePayload, err := json.Marshal(domain.SourcePolicy{
		Status:               domain.AuthorizationApproved,
		AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
		AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:  []domain.ContentKind{domain.ContentMetadata},
		AllowedStorageModes:  []domain.StorageMode{domain.StoragePersistentMetadata},
		MaxRetention:         time.Hour,
		EvidenceRef:          "news-it-provider-ingest-source-evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicPublisher.Execute(ctx, domain.NewsPolicyTypeSource, providerLockSourceRef, providerLockSourceVersion, providerLockSourcePayload); err != nil {
		t.Fatalf("publish Provider Ingest source policy: %v", err)
	}
	providerLockRevokedVersion := "news-it-source-ingest-provider-output-v2"
	providerLockRevokedPayload, err := json.Marshal(domain.ProviderOutputPolicy{
		Status:                  domain.AuthorizationRevoked,
		AllowedPurposes:         []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:     []domain.ContentKind{domain.ContentMetadata},
		AllowRequestProcessing:  false,
		MaxRequestRetention:     time.Hour,
		AllowedStorageModes:     []domain.StorageMode{domain.StoragePersistentMetadata},
		MaxPersistenceRetention: time.Hour,
		EvidenceRef:             "news-it-provider-output-ingest-revoked-evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	providerWriteLocked := make(chan struct{})
	releaseProviderWrite := make(chan struct{})
	providerWriteDone := make(chan error, 1)
	go func() {
		providerWriteDone <- repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
			policyTx, ok := tx.(app.CurrentIngestPolicyIdentityTransaction)
			if !ok {
				return errors.New("identity transaction lacks current ingest policy lock")
			}
			if _, _, _, err := policyTx.LockCurrentIngestPolicies(
				ctx,
				providerLockSourceRef, providerLockSourceVersion,
				lockEndpointRef, lockEndpointVersion,
				lockProviderRef, lockProviderVersion,
			); err != nil {
				return err
			}
			close(providerWriteLocked)
			select {
			case <-releaseProviderWrite:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	select {
	case <-providerWriteLocked:
	case <-time.After(5 * time.Second):
		close(releaseProviderWrite)
		t.Fatal("Provider Ingest transaction did not lock current policy set")
	}
	providerRevokeDone := make(chan error, 1)
	go func() {
		providerRevokeDone <- atomicPublisher.Execute(
			ctx, domain.NewsPolicyTypeProviderOutput, lockProviderRef,
			providerLockRevokedVersion, providerLockRevokedPayload,
		)
	}()
	select {
	case revokeErr := <-providerRevokeDone:
		close(releaseProviderWrite)
		t.Fatalf("Provider Output replacement completed while Observation transaction held its lock: %v", revokeErr)
	case <-time.After(100 * time.Millisecond):
	}
	close(releaseProviderWrite)
	if err := <-providerWriteDone; err != nil {
		t.Fatalf("Provider Ingest transaction: %v", err)
	}
	if err := <-providerRevokeDone; err != nil {
		t.Fatalf("publish Provider Output revocation after Observation transaction: %v", err)
	}
	if err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		policyTx, ok := tx.(app.CurrentIngestPolicyIdentityTransaction)
		if !ok {
			return errors.New("identity transaction lacks current ingest policy lock")
		}
		_, _, _, err := policyTx.LockCurrentIngestPolicies(
			ctx,
			providerLockSourceRef, providerLockSourceVersion,
			lockEndpointRef, lockEndpointVersion,
			lockProviderRef, lockProviderVersion,
		)
		return err
	}); !errors.Is(err, app.ErrNewsCurrentPolicyUnavailable) {
		t.Fatalf("stale Provider Output policy after committed replacement error = %v, want current policy unavailable", err)
	}

	atomicContent, atomicReadObservation, err := repository.GetEvidenceContentWithCurrentAuthorization(
		ctx, secondObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
		func(readCtx context.Context, current domain.CurrentAuthorizationPolicySet, currentObservation domain.Observation) error {
			return authorizeCurrent(readCtx, current, currentObservation)
		},
	)
	if err != nil {
		t.Fatalf("atomic authorized evidence read: %v", err)
	}
	if atomicContent.SourceSummary != expectedAtomicContent.SourceSummary {
		t.Fatalf("atomic evidence content mismatch: got %+v want %+v", atomicContent, expectedAtomicContent)
	}
	if atomicReadObservation.ID != secondObservation.ID ||
		atomicReadObservation.SourcePolicyVersionID != atomicPolicyVersion {
		t.Fatalf("atomic read Observation was not refreshed: %+v", atomicReadObservation)
	}

	// 即使内容在本地较晚采集，只要PublishedAt 尚未到达，历史正文读取仍必须拒绝。
	if _, _, err := repository.GetEvidenceContentWithCurrentAuthorization(
		ctx, secondObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, publishedAt.Add(-time.Second),
		func(_ context.Context, _ domain.CurrentAuthorizationPolicySet, _ domain.Observation) error {
			return nil
		},
	); !errors.Is(err, app.ErrEvidencePITNotFound) {
		t.Fatalf("atomic content before PublishedAt error = %v, want PIT not found", err)
	}

	// 读取事务先锁定当前指针时，撤销发布必须等待读取提交；随后旧 Binding 立即失效。
	revokedPolicyVersion := "atomic-source-v2"
	revokedPayload, err := json.Marshal(domain.SourcePolicy{
		Status:              domain.AuthorizationRevoked,
		AllowedPurposes:     []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds: []domain.ContentKind{domain.ContentAbstract},
		EvidenceRef:         "news-it-atomic-revocation-evidence",
	})
	if err != nil {
		t.Fatal(err)
	}
	locked := make(chan struct{})
	releaseRead := make(chan struct{})
	readDone := make(chan error, 1)
	go func() {
		_, _, readErr := repository.GetEvidenceContentWithCurrentAuthorization(
			ctx, secondObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
			func(readCtx context.Context, current domain.CurrentAuthorizationPolicySet, currentObservation domain.Observation) error {
				if err := authorizeCurrent(readCtx, current, currentObservation); err != nil {
					return err
				}
				close(locked)
				select {
				case <-releaseRead:
					return readCtx.Err()
				case <-readCtx.Done():
					return readCtx.Err()
				}
			},
		)
		readDone <- readErr
	}()
	select {
	case <-locked:
	case <-time.After(5 * time.Second):
		close(releaseRead)
		t.Fatal("atomic read did not acquire current policy locks")
	}
	publishStarted := make(chan struct{})
	publishDone := make(chan error, 1)
	go func() {
		close(publishStarted)
		publishDone <- atomicPublisher.Execute(
			ctx, domain.NewsPolicyTypeSource, secondObservation.SourceID, revokedPolicyVersion, revokedPayload,
		)
	}()
	<-publishStarted
	select {
	case publishErr := <-publishDone:
		close(releaseRead)
		t.Fatalf("revocation publication completed while read held the policy lock: %v", publishErr)
	case <-time.After(100 * time.Millisecond):
	}
	close(releaseRead)
	if err := <-readDone; err != nil {
		t.Fatalf("read that acquired policy locks before revocation failed: %v", err)
	}
	if err := <-publishDone; err != nil {
		t.Fatalf("publish revocation after read commit: %v", err)
	}
	stalePolicyCallbackCalled := false
	_, _, stalePolicyErr := repository.GetEvidenceContentWithCurrentAuthorization(
		ctx, secondObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
		func(_ context.Context, _ domain.CurrentAuthorizationPolicySet, _ domain.Observation) error {
			stalePolicyCallbackCalled = true
			return nil
		},
	)
	if !errors.Is(stalePolicyErr, app.ErrNewsCurrentPolicyUnavailable) || stalePolicyCallbackCalled {
		t.Fatalf("stale Observation policy version after policy replacement error=%v authorization_callback_called=%t, want fail closed before authorization",
			stalePolicyErr, stalePolicyCallbackCalled)
	}

	// 撤销已经提交后，匹配新策略版本的读取也必须由领域授权规则拒绝。
	revokedObservation := secondObservation
	revokedObservation.SourcePolicyVersionID = revokedPolicyVersion
	if _, err := db.ExecContext(ctx, "UPDATE news_observations SET source_policy_version_id = ? WHERE observation_id = ?",
		revokedPolicyVersion, revokedObservation.ID); err != nil {
		t.Fatalf("set revoked policy trace: %v", err)
	}
	_, _, revokedReadErr := repository.GetEvidenceContentWithCurrentAuthorization(
		ctx, revokedObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
		func(readCtx context.Context, current domain.CurrentAuthorizationPolicySet, currentObservation domain.Observation) error {
			return authorizeCurrent(readCtx, current, currentObservation)
		},
	)
	if !errors.Is(revokedReadErr, app.ErrNewsCurrentPolicyDenied) {
		t.Fatalf("read after committed revocation error = %v, want authorization denied", revokedReadErr)
	}

	// 策略 Payload Hash 被篡改时，原子读取必须在正文查询前拒绝。
	var originalPolicyHash string
	if err := db.QueryRowContext(ctx, `SELECT payload_hash FROM news_policy_versions
		WHERE policy_type = ? AND policy_ref = ? AND policy_version = ?`,
		domain.NewsPolicyTypeSource, secondObservation.SourceID, revokedPolicyVersion,
	).Scan(&originalPolicyHash); err != nil {
		t.Fatalf("read source policy hash: %v", err)
	}
	tamperedPolicyHash := strings.Repeat("0", 64)
	if tamperedPolicyHash == originalPolicyHash {
		tamperedPolicyHash = strings.Repeat("1", 64)
	}
	if _, err := db.ExecContext(ctx, `UPDATE news_policy_versions SET payload_hash = ?
		WHERE policy_type = ? AND policy_ref = ? AND policy_version = ?`,
		tamperedPolicyHash, domain.NewsPolicyTypeSource, secondObservation.SourceID, revokedPolicyVersion,
	); err != nil {
		t.Fatalf("tamper source policy hash: %v", err)
	}
	_, _, tamperedPolicyErr := repository.GetEvidenceContentWithCurrentAuthorization(
		ctx, revokedObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
		func(_ context.Context, _ domain.CurrentAuthorizationPolicySet, _ domain.Observation) error {
			return nil
		},
	)
	if _, err := db.ExecContext(ctx, `UPDATE news_policy_versions SET payload_hash = ?
		WHERE policy_type = ? AND policy_ref = ? AND policy_version = ?`,
		originalPolicyHash, domain.NewsPolicyTypeSource, secondObservation.SourceID, revokedPolicyVersion,
	); err != nil {
		t.Fatalf("restore source policy hash: %v", err)
	}
	if !errors.Is(tamperedPolicyErr, app.ErrNewsCurrentPolicyUnavailable) {
		t.Fatalf("tampered source policy read error = %v, want current policy unavailable", tamperedPolicyErr)
	}

	// 当前策略指针缺失时 fail closed，不允许回退到历史策略版本。
	if _, err := db.ExecContext(ctx, `DELETE FROM news_current_policy_versions
		WHERE policy_type = ? AND policy_ref = ?`, domain.NewsPolicyTypeSource, secondObservation.SourceID); err != nil {
		t.Fatalf("delete current source policy pointer: %v", err)
	}
	_, _, missingPointerErr := repository.GetEvidenceContentWithCurrentAuthorization(
		ctx, revokedObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
		func(_ context.Context, _ domain.CurrentAuthorizationPolicySet, _ domain.Observation) error {
			return nil
		},
	)
	if _, err := db.ExecContext(ctx, `INSERT INTO news_current_policy_versions
		(policy_type, policy_ref, policy_version, updated_at) VALUES (?, ?, ?, ?)`,
		domain.NewsPolicyTypeSource, secondObservation.SourceID, revokedPolicyVersion, time.Now().UTC(),
	); err != nil {
		t.Fatalf("restore current source policy pointer: %v", err)
	}
	if !errors.Is(missingPointerErr, app.ErrNewsCurrentPolicyUnavailable) {
		t.Fatalf("missing current policy pointer error = %v, want current policy unavailable", missingPointerErr)
	}

	// 缺少用途时，不得进入策略读取或正文读取事务。
	if _, _, err := repository.GetEvidenceContentWithCurrentAuthorization(
		ctx, revokedObservation, "", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
		func(_ context.Context, _ domain.CurrentAuthorizationPolicySet, _ domain.Observation) error {
			return nil
		},
	); !errors.Is(err, app.ErrInvalidEvidenceQuery) {
		t.Fatalf("empty purpose code error = %v, want invalid evidence query", err)
	}

	// 授权回调期间取消上下文时，事务必须回滚且不能返回正文。
	cancelCtx, cancelRead := context.WithCancel(ctx)
	_, _, canceledReadErr := repository.GetEvidenceContentWithCurrentAuthorization(
		cancelCtx, revokedObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
		func(_ context.Context, _ domain.CurrentAuthorizationPolicySet, _ domain.Observation) error {
			cancelRead()
			return nil
		},
	)
	cancelRead()
	if !errors.Is(canceledReadErr, context.Canceled) {
		t.Fatalf("canceled atomic read error = %v, want context canceled", canceledReadErr)
	}

	// RACE-04：元数据定位后，若同一 Version 的 fingerprint 被替换，
	// 原子读取必须拒绝旧引用，且不得调用授权回调或读取正文。
	originalVersionFingerprint := secondVersion.Version.Fingerprint
	changedVersionFingerprint := strings.Repeat("c", 64)
	if changedVersionFingerprint == originalVersionFingerprint {
		changedVersionFingerprint = strings.Repeat("d", 64)
	}
	if _, err := db.ExecContext(ctx, `UPDATE news_item_versions SET fingerprint = ?
		WHERE news_id = ? AND version_id = ?`,
		changedVersionFingerprint, secondVersion.Version.NewsID, secondVersion.Version.ID,
	); err != nil {
		t.Fatalf("change evidence version fingerprint: %v", err)
	}
	authorizationCallbackCalled := false
	_, _, changedVersionErr := repository.GetEvidenceContentWithCurrentAuthorization(
		ctx, revokedObservation, "research_analysis", domain.AuthorizationContentSummary, secondVersion.Version, time.Now().UTC(),
		func(_ context.Context, _ domain.CurrentAuthorizationPolicySet, _ domain.Observation) error {
			authorizationCallbackCalled = true
			return nil
		},
	)
	if _, err := db.ExecContext(ctx, `UPDATE news_item_versions SET fingerprint = ?
		WHERE news_id = ? AND version_id = ?`,
		originalVersionFingerprint, secondVersion.Version.NewsID, secondVersion.Version.ID,
	); err != nil {
		t.Fatalf("restore evidence version fingerprint: %v", err)
	}
	if !errors.Is(changedVersionErr, app.ErrInvalidEvidenceQuery) || authorizationCallbackCalled {
		t.Fatalf("changed evidence version error=%v authorization_callback_called=%t, want invalid query before authorization",
			changedVersionErr, authorizationCallbackCalled)
	}
	// 历史准入以来源公开时间为准，不以本地 Observation/Version 的采集时间为准。
	atVersion.SystemAsOf = publishedAt.Add(-time.Second)
	if _, err := repository.GetEvidenceVersionAt(ctx, atVersion); !errors.Is(err, app.ErrEvidencePITNotFound) {
		t.Fatalf("explicit version before PublishedAt error = %v, want PIT not found", err)
	}

	listRequest := app.ListEvidenceRequest{
		CallerRef:             "service:research",
		PurposeCode:           app.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: app.EvidenceContentSummary,
		SystemAsOf:            time.Now().UTC(),
		Filters: &app.EvidenceQueryFilters{
			NewsIDs:    []string{secondObservation.NewsID},
			SourceRefs: []string{secondSourceID},
		},
		PageSize: 20,
	}
	// 写入可追踪的历史策略引用，验证 PIT 查询完整回读 V6 字段。
	policyEvaluatedAt := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := db.ExecContext(ctx, `UPDATE news_observations
		SET source_policy_version_id = ?, endpoint_id = ?,
		    endpoint_policy_version_id = ?, provider_output_policy_ref = ?,
		    provider_output_policy_version_id = ?, policy_evaluated_at = ?
		WHERE observation_id = ?`,
		"source-policy-pit-v2", "endpoint-pit-v1", "endpoint-policy-pit-v3",
		"provider-policy-pit", "provider-policy-v7", policyEvaluatedAt, secondObservation.ID,
	); err != nil {
		t.Fatalf("set PIT policy trace fixture: %v", err)
	}

	listed, err := repository.ListEvidenceVersionsAt(ctx, listRequest)
	if err != nil {
		t.Fatalf("list evidence at system_as_of: %v", err)
	}
	if len(listed) != 1 || listed[0].Version.ID != secondVersion.Version.ID ||
		listed[0].Observation.ID != secondObservation.ID || listed[0].SourceRef != secondSourceID {
		t.Fatalf("ListEvidence PIT returned unexpected records: %+v", listed)
	}
	if !reflect.DeepEqual(listed[0].Version.Content, domain.ContentLayers{}) {
		t.Fatalf("ListEvidence PIT metadata lookup loaded content before per-item authorization: %+v", listed[0].Version.Content)
	}
	gotObservation := listed[0].Observation
	if gotObservation.SourcePolicyVersionID != "source-policy-pit-v2" ||
		gotObservation.EndpointID != "endpoint-pit-v1" ||
		gotObservation.EndpointPolicyVersionID != "endpoint-policy-pit-v3" ||
		gotObservation.ProviderOutputPolicyRef != "provider-policy-pit" ||
		gotObservation.ProviderOutputPolicyVersionID != "provider-policy-v7" ||
		!gotObservation.PolicyEvaluatedAt.Equal(policyEvaluatedAt) {
		t.Fatalf("ListEvidence PIT lost policy trace: %+v", gotObservation)
	}
	// 列表准入与显式版本读取一致：按来源公开时间判断，不按本地版本观察时间判断。
	listRequest.SystemAsOf = publishedAt.Add(-time.Second)
	listed, err = repository.ListEvidenceVersionsAt(ctx, listRequest)
	if err != nil {
		t.Fatalf("list evidence before system_as_of: %v", err)
	}
	if len(listed) != 0 {
		t.Fatalf("ListEvidence PIT exposed %d future records", len(listed))
	}
	listRequest.SystemAsOf = time.Now().UTC()
	// A later source revision must not rewrite the version visible at an earlier
	// knowledge time; the latest version changes only after its observation.
	// 让修订版本的来源可用时间落在原截止点之后的下一秒，避免把采集时间误当成内容修订时间。
	time.Sleep(1100 * time.Millisecond)
	revisedCandidate := secondCandidate
	revisedCandidate.Title = "Second news item revised"
	revisedObservation, err := ingestIntegrationFeed(
		ctx, repository, publisher, newID, secondSourceID, "news-it-second-revision-key", revisedCandidate, domain.SourceURLPolicy{},
	)
	if err != nil {
		t.Fatalf("ingest second news revision: %v", err)
	}
	if revisedObservation.NewsID != secondObservation.NewsID {
		t.Fatalf("revision NewsID = %q, want %q", revisedObservation.NewsID, secondObservation.NewsID)
	}
	var revisedVersion struct{ Version domain.NewsItemVersion }
	err = repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		version, exists, err := tx.LatestNewsItemVersion(ctx, revisedObservation.NewsID)
		if err != nil {
			return err
		}
		if !exists {
			return errors.New("revised News version missing")
		}
		revisedVersion.Version = version
		return nil
	})
	if err != nil {
		t.Fatalf("load second news revision: %v", err)
	}

	// 内容更新后的新版本记录相同 PublishedAt；内容指纹不同，历史查询必须报告版本时间歧义。
	revisedObservation.ObservedAt = loadPersistedObservationTime(t, ctx, db, revisedObservation.ID)
	revisedObservationRetention := revisedObservation.ObservedAt.Add(24 * time.Hour)
	if _, err := db.ExecContext(ctx, "UPDATE news_observations SET retention_until = ? WHERE observation_id = ?", revisedObservationRetention, revisedObservation.ID); err != nil {
		t.Fatalf("set revised Observation retention: %v", err)
	}
	if !revisedVersion.Version.ObservedAt.Equal(revisedObservation.ObservedAt) {
		t.Fatalf("revised Version observed_at %s must equal Observation time %s", revisedVersion.Version.ObservedAt, revisedObservation.ObservedAt)
	}
	if _, err := db.ExecContext(ctx, "UPDATE news_item_versions SET published_at = ? WHERE version_id = ?", publishedAt, revisedVersion.Version.ID); err != nil {
		t.Fatalf("set revised version PublishedAt: %v", err)
	}
	revisedVersion.Version.PublishedAt = &publishedAt

	// 无论研究截止点是否早于后续采集，只要两个内容版本的来源可用时间相同，
	// 就无法恢复来源版本先后关系；单条隐式选择返回明确歧义，列表不返回该新闻。
	ambiguousRequest := app.GetEvidenceRequest{
		NewsID: secondObservation.NewsID, SystemAsOf: publishedAt.Add(time.Microsecond),
	}
	if _, err := repository.GetEvidenceVersionAt(ctx, ambiguousRequest); !errors.Is(err, app.ErrEvidenceVersionAmbiguous) {
		t.Fatalf("implicit historical version selection error = %v, want version ambiguous", err)
	}
	listRequest.SystemAsOf = publishedAt.Add(time.Microsecond)
	listed, err = repository.ListEvidenceVersionsAt(ctx, listRequest)
	if err != nil {
		t.Fatalf("list evidence with same-time version ambiguity: %v", err)
	}
	if len(listed) != 0 {
		t.Fatalf("ambiguous historical version must be excluded, got %+v", listed)
	}
	ambiguousCount, err := repository.CountAmbiguousEvidenceVersionsAt(ctx, listRequest)
	if err != nil || ambiguousCount != 1 {
		t.Fatalf("ambiguous version diagnostic count=%d err=%v, want one", ambiguousCount, err)
	}
	ambiguousRequest.SystemAsOf = time.Now().UTC()
	if _, err := repository.GetEvidenceVersionAt(ctx, ambiguousRequest); !errors.Is(err, app.ErrEvidenceVersionAmbiguous) {
		t.Fatalf("latest implicit version selection error = %v, want version ambiguous", err)
	}
	listRequest.SystemAsOf = time.Now().UTC()
	listed, err = repository.ListEvidenceVersionsAt(ctx, listRequest)
	if err != nil {
		t.Fatalf("list evidence after ambiguous revision: %v", err)
	}
	if len(listed) != 0 {
		t.Fatalf("ambiguous latest version must not enter evidence snapshot, got %+v", listed)
	}
	// 显式指定版本时不需要推断版本顺序，仍可按该版本自身的来源时间读取。
	for _, versionID := range []string{secondVersion.Version.ID, revisedVersion.Version.ID} {
		explicit := app.GetEvidenceRequest{
			NewsID: secondObservation.NewsID, VersionID: versionID, SystemAsOf: time.Now().UTC(),
		}
		if _, err := repository.GetEvidenceVersionAt(ctx, explicit); err != nil {
			t.Fatalf("explicit version %s should remain readable: %v", versionID, err)
		}
	}

}

func TestObservationRetentionPurgeIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("MariaDB ping failed: %v", err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, "news", Migrations()); err != nil {
		t.Fatalf("apply News migrations: %v", err)
	}
	repository, err := NewMySQLRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	// 使用远早于其他集成数据的到期时间，避免共享 CI 数据库中的历史 tombstone 抢占清理批次。
	// 使用 MariaDB DATETIME 范围内的早期时间，确保本测试的记录排在共享测试库中其他过期记录之前。
	observedAt := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	retentionUntil := observedAt.Add(24 * time.Hour)
	observations := make([]domain.Observation, 3)
	for i := range observations {
		observations[i] = domain.Observation{
			ID:             fmt.Sprintf("news-retention-it-%d-%d", time.Now().UnixNano(), i),
			IdempotencyKey: fmt.Sprintf("news-retention-key-%d-%d", time.Now().UnixNano(), i),
			SourceID:       "news-retention-integration",
			Candidate:      domain.Candidate{SourceItemID: fmt.Sprintf("retention-source-item-%d", i), Title: "must be purged"},
			ObservedAt:     observedAt, RetentionUntil: retentionUntil,
			IdentityStatus: domain.ObservationUnidentified,
		}
	}
	referenceNewsID := fmt.Sprintf("news-retention-reference-%d", time.Now().UnixNano())
	referenceVersionID := fmt.Sprintf("news-retention-version-%d", time.Now().UnixNano())
	defer func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM news_item_versions WHERE version_id = ?", referenceVersionID)
		for _, observation := range observations {
			_, _ = db.ExecContext(context.Background(), "DELETE FROM news_observations WHERE observation_id = ?", observation.ID)
		}
		_, _ = db.ExecContext(context.Background(), "DELETE FROM news_items WHERE news_id = ?", referenceNewsID)
	}()
	for _, observation := range observations {
		if err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
			_, err := tx.AppendObservation(ctx, observation)
			return err
		}); err != nil {
			t.Fatalf("insert expiring observation %s: %v", observation.ID, err)
		}
	}

	// 让一条 Observation 被版本事实外键引用，确认载荷清理不会破坏历史引用。
	if err := insertIntegrationNewsItem(ctx, db, referenceNewsID); err != nil {
		t.Fatalf("insert referenced news item: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE news_observations SET news_id = ?, identity_status = ? WHERE observation_id = ?", referenceNewsID, domain.ObservationMatched, observations[0].ID); err != nil {
		t.Fatalf("bind referenced observation: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_item_versions
		(version_id, news_id, version_no, fingerprint, title, content_json, observed_at, observation_id)
		VALUES (?, ?, 1, ?, ?, JSON_OBJECT(), ?, ?)`,
		referenceVersionID, referenceNewsID, strings.Repeat("a", 64), "retention reference",
		observations[0].ObservedAt, observations[0].ID); err != nil {
		t.Fatalf("insert version referencing observation: %v", err)
	}
	// 历史准入只依赖版本 PublishedAt；Observation 载荷仍保留时，晚采集旧新闻可正常回放。
	referencePublishedAt := observedAt.Add(-time.Hour)
	if _, err := db.ExecContext(ctx, "UPDATE news_item_versions SET published_at = ? WHERE version_id = ?", referencePublishedAt, referenceVersionID); err != nil {
		t.Fatalf("set retention fixture PublishedAt: %v", err)
	}
	expiredRequest := app.GetEvidenceRequest{NewsID: referenceNewsID, VersionID: referenceVersionID, SystemAsOf: now}
	if record, err := repository.GetEvidenceVersionAt(ctx, expiredRequest); err != nil || record.Version.PublishedAt == nil || !record.Version.PublishedAt.Equal(referencePublishedAt) {
		t.Fatalf("late-observed historical version should be read by PublishedAt: record=%+v err=%v", record, err)
	}
	expiredList, err := repository.ListEvidenceVersionsAt(ctx, app.ListEvidenceRequest{
		CallerRef: "service:research", PurposeCode: app.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: app.EvidenceContentSummary, SystemAsOf: now,
		Filters:  &app.EvidenceQueryFilters{NewsIDs: []string{referenceNewsID}, SourceRefs: []string{"news-retention-integration"}},
		PageSize: 20,
	})
	if err != nil || len(expiredList) != 1 {
		t.Fatalf("late-observed historical PublishedAt list=%+v err=%v, want one record", expiredList, err)
	}

	// 清理器面向整个 News 库，其他集成测试可能留下更早到期的 tombstone。
	// 持续执行有界批次，直到本测试创建的三条 Observation 都已清理，不依赖全库批次总数。
	for attempt := 0; attempt < 100; attempt++ {
		remaining := 0
		for _, observation := range observations {
			var purgedAt sql.NullTime
			if err := db.QueryRowContext(ctx, "SELECT payload_purged_at FROM news_observations WHERE observation_id = ?", observation.ID).Scan(&purgedAt); err != nil {
				t.Fatalf("check observation purge state %s: %v", observation.ID, err)
			}
			if !purgedAt.Valid {
				remaining++
			}
		}
		if remaining == 0 {
			break
		}
		batch, purgeErr := repository.PurgeExpiredObservationPayloads(ctx, now, 2)
		if purgeErr != nil {
			t.Fatalf("purge remaining test observations: %+v err=%v", batch, purgeErr)
		}
		if batch.Scanned == 0 || batch.Purged != batch.Scanned {
			t.Fatalf("purge made no progress: %+v", batch)
		}
		if attempt == 99 {
			t.Fatal("test observations were not all purged within 100 batches")
		}
	}

	for _, observation := range observations {
		var candidateJSON []byte
		var purgedAt sql.NullTime
		if err := db.QueryRowContext(ctx, "SELECT candidate_json, payload_purged_at FROM news_observations WHERE observation_id = ?", observation.ID).Scan(&candidateJSON, &purgedAt); err != nil {
			t.Fatalf("read purged observation %s: %v", observation.ID, err)
		}
		var candidate domain.Candidate
		if err := json.Unmarshal(candidateJSON, &candidate); err != nil {
			t.Fatalf("decode purged candidate %s: %v", observation.ID, err)
		}
		if candidate.Title != "" || !purgedAt.Valid {
			t.Fatalf("candidate payload was not cleared: candidate=%+v purged_at=%+v", candidate, purgedAt)
		}
		var retainedRows int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM news_observations WHERE observation_id = ?", observation.ID).Scan(&retainedRows); err != nil {
			t.Fatal(err)
		}
		if retainedRows != 1 {
			t.Fatalf("observation tombstone row count=%d, want 1", retainedRows)
		}
	}
	_, err = repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: referenceNewsID, VersionID: referenceVersionID, SystemAsOf: now.Add(time.Minute),
	})
	if !errors.Is(err, app.ErrEvidencePITNotFound) {
		t.Fatalf("strict PIT query after Observation payload purge error = %v, want PIT not found", err)
	}

	// Observation 载荷已清理后，列表也必须排除该版本，不能把 Tombstone
	// 误当成仍满足严格 PIT 的可用事实。
	listed, err := repository.ListEvidenceVersionsAt(ctx, app.ListEvidenceRequest{
		CallerRef:             "service:research",
		PurposeCode:           app.EvidencePurposeResearchAnalysis,
		RequestedContentLevel: app.EvidenceContentSummary,
		SystemAsOf:            time.Now().UTC(),
		Filters: &app.EvidenceQueryFilters{
			NewsIDs:    []string{referenceNewsID},
			SourceRefs: []string{"news-retention-integration"},
		},
		PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListEvidence PIT query after observation payload purge: %v", err)
	}
	if len(listed) != 0 {
		t.Fatalf("ListEvidence PIT returned %d records after Observation payload purge, want 0", len(listed))
	}
	var retainedVersionRows int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM news_item_versions WHERE version_id = ? AND observation_id = ?", referenceVersionID, observations[0].ID).Scan(&retainedVersionRows); err != nil {
		t.Fatal(err)
	}
	if retainedVersionRows != 1 {
		t.Fatalf("version reference row count=%d, want 1", retainedVersionRows)
	}
	if err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		_, err := tx.AppendObservation(ctx, observations[0])
		return err
	}); !errors.Is(err, app.ErrObservationPayloadPurged) {
		t.Fatalf("idempotent replay after purge error=%v, want ErrObservationPayloadPurged", err)
	}

	// 用数据库触发器在载荷 UPDATE 阶段注入失败，验证清理事务不会留下半成品。
	rollbackObservation := domain.Observation{
		ID:             fmt.Sprintf("news-retention-rollback-%d", time.Now().UnixNano()),
		IdempotencyKey: fmt.Sprintf("news-retention-rollback-key-%d", time.Now().UnixNano()),
		SourceID:       "news-retention-integration",
		Candidate:      domain.Candidate{SourceItemID: "retention-rollback-item", Title: "must survive rollback"},
		ObservedAt:     now.Add(-2 * time.Hour), RetentionUntil: now.Add(-time.Hour),
		IdentityStatus: domain.ObservationUnidentified,
	}
	if err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		_, err := tx.AppendObservation(ctx, rollbackObservation)
		return err
	}); err != nil {
		t.Fatalf("insert rollback observation: %v", err)
	}
	defer func() {
		_, _ = db.ExecContext(context.Background(), "DROP TRIGGER IF EXISTS news_retention_force_rollback")
		_, _ = db.ExecContext(context.Background(), "DELETE FROM news_observations WHERE observation_id = ?", rollbackObservation.ID)
	}()
	triggerSQL := "CREATE TRIGGER news_retention_force_rollback " +
		"BEFORE UPDATE ON news_observations FOR EACH ROW " +
		"SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'forced observation purge rollback'"
	if _, err := db.ExecContext(ctx, triggerSQL); err != nil {
		t.Fatalf("create rollback injection trigger: %v", err)
	}
	if result, purgeErr := repository.PurgeExpiredObservationPayloads(ctx, now, 1); purgeErr == nil {
		t.Fatalf("purge with injected update failure unexpectedly succeeded: result=%+v", result)
	}
	var rollbackCandidateJSON []byte
	var rollbackPurgedAt sql.NullTime
	if err := db.QueryRowContext(ctx, "SELECT candidate_json, payload_purged_at FROM news_observations WHERE observation_id = ?", rollbackObservation.ID).Scan(&rollbackCandidateJSON, &rollbackPurgedAt); err != nil {
		t.Fatalf("read rollback observation after failed purge: %v", err)
	}
	var rollbackCandidate domain.Candidate
	if err := json.Unmarshal(rollbackCandidateJSON, &rollbackCandidate); err != nil {
		t.Fatalf("decode rollback candidate: %v", err)
	}
	if rollbackCandidate.Title != rollbackObservation.Candidate.Title || rollbackPurgedAt.Valid {
		t.Fatalf("failed purge left partial mutation: candidate=%+v purged_at=%+v", rollbackCandidate, rollbackPurgedAt)
	}
	if _, err := db.ExecContext(ctx, "DROP TRIGGER news_retention_force_rollback"); err != nil {
		t.Fatalf("drop rollback injection trigger: %v", err)
	}
	recovered, err := repository.PurgeExpiredObservationPayloads(ctx, now, 1)
	if err != nil || recovered.Scanned != 1 || recovered.Purged != 1 {
		t.Fatalf("purge retry after rollback result=%+v err=%v", recovered, err)
	}

	// 两个并发清理调用处理同一批到期记录时，不得重复清理或遗漏。
	concurrent := make([]domain.Observation, 4)
	for i := range concurrent {
		concurrent[i] = domain.Observation{
			ID:             fmt.Sprintf("news-retention-concurrent-%d-%d", time.Now().UnixNano(), i),
			IdempotencyKey: fmt.Sprintf("news-retention-concurrent-key-%d-%d", time.Now().UnixNano(), i),
			SourceID:       "news-retention-integration",
			Candidate:      domain.Candidate{SourceItemID: fmt.Sprintf("retention-concurrent-item-%d", i), Title: "concurrent purge"},
			ObservedAt:     now.Add(-2 * time.Hour), RetentionUntil: now.Add(-time.Hour),
			IdentityStatus: domain.ObservationUnidentified,
		}
	}
	defer func() {
		for _, observation := range concurrent {
			_, _ = db.ExecContext(context.Background(), "DELETE FROM news_observations WHERE observation_id = ?", observation.ID)
		}
	}()
	for _, observation := range concurrent {
		if err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
			_, err := tx.AppendObservation(ctx, observation)
			return err
		}); err != nil {
			t.Fatalf("insert concurrent observation %s: %v", observation.ID, err)
		}
	}
	type purgeOutcome struct {
		result app.ObservationPayloadPurgeResult
		err    error
	}
	outcomes := make(chan purgeOutcome, 2)
	var workers sync.WaitGroup
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			result, purgeErr := repository.PurgeExpiredObservationPayloads(ctx, now, 2)
			outcomes <- purgeOutcome{result: result, err: purgeErr}
		}()
	}
	workers.Wait()
	close(outcomes)
	totalPurged := 0
	for outcome := range outcomes {
		if outcome.err != nil {
			t.Fatalf("concurrent purge failed: %v", outcome.err)
		}
		if outcome.result.Purged > 2 || outcome.result.Purged != outcome.result.Scanned {
			t.Fatalf("invalid concurrent purge result: %+v", outcome.result)
		}
		totalPurged += outcome.result.Purged
	}
	if totalPurged != len(concurrent) {
		t.Fatalf("concurrent purged total=%d, want %d", totalPurged, len(concurrent))
	}

	// 精确到期边界的 Observation 候选载荷应清理，数据库保留 tombstone。
	boundary := now.Add(time.Minute).Truncate(time.Microsecond)
	boundaryObservation := domain.Observation{
		ID:             fmt.Sprintf("news-retention-boundary-%d", time.Now().UnixNano()),
		IdempotencyKey: fmt.Sprintf("news-retention-boundary-key-%d", time.Now().UnixNano()),
		SourceID:       "news-retention-boundary",
		Candidate:      domain.Candidate{SourceItemID: "retention-boundary-item", Title: "boundary payload"},
		ObservedAt:     boundary.Add(-time.Hour), RetentionUntil: boundary,
		IdentityStatus: domain.ObservationUnidentified,
	}
	defer func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM news_observations WHERE observation_id = ?", boundaryObservation.ID)
	}()
	if err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
		_, err := tx.AppendObservation(ctx, boundaryObservation)
		return err
	}); err != nil {
		t.Fatalf("insert retention boundary observation: %v", err)
	}
	boundaryResult, err := repository.PurgeExpiredObservationPayloads(ctx, boundary, 10)
	if err != nil || boundaryResult.Scanned != 1 || boundaryResult.Purged != 1 {
		t.Fatalf("boundary observation purge result=%+v err=%v", boundaryResult, err)
	}
	var boundaryPayload []byte
	var boundaryPurgedAt sql.NullTime
	if err := db.QueryRowContext(ctx, "SELECT candidate_json, payload_purged_at FROM news_observations WHERE observation_id = ?", boundaryObservation.ID).Scan(&boundaryPayload, &boundaryPurgedAt); err != nil {
		t.Fatalf("read boundary observation after purge: %v", err)
	}
	var boundaryCandidate domain.Candidate
	if err := json.Unmarshal(boundaryPayload, &boundaryCandidate); err != nil {
		t.Fatal(err)
	}
	if boundaryCandidate.Title != "" || !boundaryPurgedAt.Valid {
		t.Fatalf("observation at exact expiry was not purged: candidate=%+v purged_at=%+v", boundaryCandidate, boundaryPurgedAt)
	}

}

func TestResolveCurrentSourceCollectionPoliciesMariaDBIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News source collection policy integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, "news", Migrations()); err != nil {
		t.Fatal(err)
	}
	repository, err := NewMySQLRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	publisher, err := app.NewPublishNewsPolicyVersion(repository)
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	sourceRef := "collect-policy-source-" + suffix
	endpointRef := "collect-policy-endpoint-" + suffix
	sourceV1, sourceV2 := "source-v1-"+suffix, "source-v2-"+suffix
	endpointV1 := "endpoint-v1-" + suffix
	defer func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM news_current_policy_versions WHERE (policy_type = ? AND policy_ref = ?) OR (policy_type = ? AND policy_ref = ?)",
			domain.NewsPolicyTypeSource, sourceRef, domain.NewsPolicyTypeEndpoint, endpointRef)
		_, _ = db.ExecContext(context.Background(), "DELETE FROM news_policy_versions WHERE (policy_type = ? AND policy_ref = ?) OR (policy_type = ? AND policy_ref = ?)",
			domain.NewsPolicyTypeSource, sourceRef, domain.NewsPolicyTypeEndpoint, endpointRef)
	}()
	makeSourcePolicy := func(status domain.AuthorizationStatus) []byte {
		payload, marshalErr := json.Marshal(domain.SourcePolicy{
			Status:               status,
			AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
			AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
			AllowedContentKinds:  []domain.ContentKind{domain.ContentFullText},
			AllowedStorageModes:  []domain.StorageMode{domain.StorageTransient},
			MaxRetention:         time.Hour,
			EvidenceRef:          "integration-source-license",
		})
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		return payload
	}
	if err := publisher.Execute(ctx, domain.NewsPolicyTypeSource, sourceRef, sourceV1, makeSourcePolicy(domain.AuthorizationApproved)); err != nil {
		t.Fatalf("publish source policy v1: %v", err)
	}
	source, endpoint, err := repository.ResolveCurrentSourceCollectionPolicies(ctx, sourceRef, sourceV1, endpointRef, "")
	if err != nil || source.Status != domain.AuthorizationApproved || endpoint != nil {
		t.Fatalf("resolve source policy v1: source=%+v endpoint=%+v err=%v", source, endpoint, err)
	}
	if err := publisher.Execute(ctx, domain.NewsPolicyTypeSource, sourceRef, sourceV2, makeSourcePolicy(domain.AuthorizationRevoked)); err != nil {
		t.Fatalf("publish source policy v2: %v", err)
	}
	if _, _, err := repository.ResolveCurrentSourceCollectionPolicies(ctx, sourceRef, sourceV1, endpointRef, ""); !errors.Is(err, app.ErrSourceCollectionPolicyUnavailable) {
		t.Fatalf("stale source version error=%v, want unavailable", err)
	}
	source, endpoint, err = repository.ResolveCurrentSourceCollectionPolicies(ctx, sourceRef, sourceV2, endpointRef, "")
	if err != nil || source.Status != domain.AuthorizationRevoked || endpoint != nil {
		t.Fatalf("resolve current revoked source policy: source=%+v endpoint=%+v err=%v", source, endpoint, err)
	}
	endpointPayload, err := json.Marshal(domain.EndpointPolicy{Status: domain.AuthorizationRevoked, EvidenceRef: "integration-endpoint-revocation"})
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.Execute(ctx, domain.NewsPolicyTypeEndpoint, endpointRef, endpointV1, endpointPayload); err != nil {
		t.Fatalf("publish endpoint policy: %v", err)
	}
	if _, _, err := repository.ResolveCurrentSourceCollectionPolicies(ctx, sourceRef, sourceV2, endpointRef, ""); !errors.Is(err, app.ErrSourceCollectionPolicyUnavailable) {
		t.Fatalf("unexpected endpoint policy with empty catalog version error=%v, want unavailable", err)
	}
	source, endpoint, err = repository.ResolveCurrentSourceCollectionPolicies(ctx, sourceRef, sourceV2, endpointRef, endpointV1)
	if err != nil || endpoint == nil || endpoint.Status != domain.AuthorizationRevoked || source.Status != domain.AuthorizationRevoked {
		t.Fatalf("resolve current source+endpoint policies: source=%+v endpoint=%+v err=%v", source, endpoint, err)
	}
}

func TestNewsPolicyVersionPointerCASMariaDBIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News policy version CAS integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, "news", Migrations()); err != nil {
		t.Fatal(err)
	}
	repository, err := NewMySQLRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	publisher, err := app.NewPublishNewsPolicyVersion(repository)
	if err != nil {
		t.Fatal(err)
	}

	sourceID := fmt.Sprintf("policy-cas-source-%d", time.Now().UnixNano())
	policy := domain.SourcePolicy{
		Status:               domain.AuthorizationApproved,
		AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
		AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
		AllowedContentKinds:  []domain.ContentKind{domain.ContentAbstract},
		AllowedStorageModes:  []domain.StorageMode{domain.StorageTransient, domain.StoragePersistentExcerpt},
		MaxRetention:         time.Hour, EvidenceRef: "policy-cas-evidence-v1",
	}
	payloadV1, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.ExecuteIfCurrent(ctx, domain.NewsPolicyTypeSource, sourceID, "source-policy-v1", "", payloadV1); err != nil {
		t.Fatalf("initial policy publication: %v", err)
	}
	if err := publisher.ExecuteIfCurrent(ctx, domain.NewsPolicyTypeSource, sourceID, "source-policy-v1", "", payloadV1); err != nil {
		t.Fatalf("idempotent startup policy verification: %v", err)
	}

	policy.EvidenceRef = "policy-cas-evidence-v2"
	payloadV2, err := json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.ExecuteIfCurrent(ctx, domain.NewsPolicyTypeSource, sourceID, "source-policy-v2", "", payloadV2); !errors.Is(err, app.ErrNewsPolicyVersionConflict) {
		t.Fatalf("stale expected pointer error = %v, want policy version conflict", err)
	}
	if err := publisher.ExecuteIfCurrent(ctx, domain.NewsPolicyTypeSource, sourceID, "source-policy-v2", "source-policy-v1", payloadV2); err != nil {
		t.Fatalf("explicit forward policy publication: %v", err)
	}
	if err := publisher.ExecuteIfCurrent(ctx, domain.NewsPolicyTypeSource, sourceID, "source-policy-v1", "", payloadV1); !errors.Is(err, app.ErrNewsPolicyVersionConflict) {
		t.Fatalf("stale startup configuration error = %v, want policy version conflict", err)
	}
	changedPayload := append([]byte(nil), payloadV2...)
	changedPayload = bytes.Replace(changedPayload, []byte("policy-cas-evidence-v2"), []byte("policy-cas-evidence-x"), 1)
	if err := publisher.ExecuteIfCurrent(ctx, domain.NewsPolicyTypeSource, sourceID, "source-policy-v2", "source-policy-v1", changedPayload); !errors.Is(err, app.ErrNewsPolicyVersionConflict) {
		t.Fatalf("same version with changed payload error = %v, want policy version conflict", err)
	}

	var currentVersion string
	if err := db.QueryRowContext(ctx, "SELECT policy_version FROM news_current_policy_versions WHERE policy_type = ? AND policy_ref = ?", domain.NewsPolicyTypeSource, sourceID).Scan(&currentVersion); err != nil {
		t.Fatal(err)
	}
	if currentVersion != "source-policy-v2" {
		t.Fatalf("current policy version = %q, want source-policy-v2", currentVersion)
	}
}

func TestLockCurrentIngestPoliciesSupportsProviderOnlySearchObservationMariaDBIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run Provider-only Search policy integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platformstorage.ApplyMigrations(ctx, db, "news", Migrations()); err != nil {
		t.Fatal(err)
	}
	repository, err := NewMySQLRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	publisher, err := app.NewPublishNewsPolicyVersion(repository)
	if err != nil {
		t.Fatal(err)
	}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	providerRef := "search-provider-policy-" + suffix
	providerV1, providerV2 := "provider-v1-"+suffix, "provider-v2-"+suffix
	defer func() {
		_, _ = db.ExecContext(context.Background(),
			"DELETE FROM news_current_policy_versions WHERE policy_type = ? AND policy_ref = ?",
			domain.NewsPolicyTypeProviderOutput, providerRef,
		)
		_, _ = db.ExecContext(context.Background(),
			"DELETE FROM news_policy_versions WHERE policy_type = ? AND policy_ref = ?",
			domain.NewsPolicyTypeProviderOutput, providerRef,
		)
	}()
	makeProviderPolicy := func() []byte {
		payload, marshalErr := json.Marshal(domain.ProviderOutputPolicy{
			Status:                  domain.AuthorizationApproved,
			AllowedPurposes:         []domain.Purpose{domain.PurposeInternalPersonalResearch},
			AllowedContentKinds:     []domain.ContentKind{domain.ContentAbstract},
			AllowRequestProcessing:  true,
			AllowedStorageModes:     []domain.StorageMode{domain.StoragePersistentExcerpt},
			MaxPersistenceRetention: time.Hour,
			EffectiveAt:             time.Now().UTC().Add(-time.Minute),
			EvidenceRef:             "integration-search-provider-output-evidence",
		})
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		return payload
	}
	if err := publisher.Execute(ctx, domain.NewsPolicyTypeProviderOutput, providerRef, providerV1, makeProviderPolicy()); err != nil {
		t.Fatalf("publish Provider output policy v1: %v", err)
	}
	lock := func(version string) (*domain.EndpointPolicy, *domain.ProviderOutputPolicy, error) {
		var endpoint *domain.EndpointPolicy
		var provider *domain.ProviderOutputPolicy
		err := repository.WithinIdentityTransaction(ctx, func(tx app.IdentityTransaction) error {
			policyTx, ok := tx.(app.CurrentIngestPolicyIdentityTransaction)
			if !ok {
				return errors.New("identity transaction does not expose current policy locking")
			}
			_, endpointValue, providerValue, lockErr := policyTx.LockCurrentIngestPolicies(
				ctx, "", "", "", "", providerRef, version,
			)
			if lockErr != nil {
				return lockErr
			}
			endpoint, provider = endpointValue, providerValue
			return nil
		})
		return endpoint, provider, err
	}
	endpoint, provider, err := lock(providerV1)
	if err != nil || endpoint != nil || provider == nil ||
		provider.Status != domain.AuthorizationApproved || provider.EvidenceRef != "integration-search-provider-output-evidence" {
		t.Fatalf("Provider-only policy lock returned endpoint=%+v provider=%+v err=%v", endpoint, provider, err)
	}
	if err := publisher.Execute(ctx, domain.NewsPolicyTypeProviderOutput, providerRef, providerV2, makeProviderPolicy()); err != nil {
		t.Fatalf("publish Provider output policy v2: %v", err)
	}
	if _, _, err := lock(providerV1); !errors.Is(err, app.ErrNewsCurrentPolicyUnavailable) {
		t.Fatalf("stale Provider-only policy version error=%v, want unavailable", err)
	}
	endpoint, provider, err = lock(providerV2)
	if err != nil || endpoint != nil || provider == nil || provider.Status != domain.AuthorizationApproved {
		t.Fatalf("current Provider-only policy lock returned endpoint=%+v provider=%+v err=%v", endpoint, provider, err)
	}
}
