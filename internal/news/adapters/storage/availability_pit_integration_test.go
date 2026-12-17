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
	"example.com/stock-analysis-flow/internal/news/domain"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
)

func evidenceVersionIDs(records []app.EvidencePITRecord) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.Version.ID)
	}
	return ids
}

func TestNewsAvailabilityPITResolverMariaDBIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News availability PIT integration")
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
	newsID := "availability-pit-news-" + suffix
	sourceID := "availability-pit-source-" + suffix
	observationID := "availability-pit-observation-" + suffix
	versionID := "availability-pit-version-" + suffix
	evidenceID := "availability-pit-evidence-" + suffix
	firstDecisionID := "availability-pit-decision-1-" + suffix
	secondDecisionID := "availability-pit-decision-2-" + suffix

	now := time.Now().UTC().Truncate(time.Microsecond)
	observedAt := now.Add(-time.Hour)
	recordedAt := now.Add(-10 * time.Second)
	firstDecisionAt := now.Add(-5 * time.Second)
	secondDecisionAt := now.Add(-2 * time.Second)
	retentionUntil := now.Add(time.Hour)
	candidateAvailableAt := observedAt.Truncate(time.Second).Add(-time.Second)

	if err := insertIntegrationNewsItem(ctx, db, newsID); err != nil {
		t.Fatalf("insert News item: %v", err)
	}
	canonicalURL := "https://publisher.example/articles/" + suffix
	if _, err := db.ExecContext(ctx, `UPDATE news_items SET canonical_url = ?, canonical_url_hash = ? WHERE news_id = ?`, canonicalURL, canonicalHashForIntegration(canonicalURL), newsID); err != nil {
		t.Fatalf("set News canonical URL: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_observations
		(observation_id, idempotency_key, source_id, provider_code, candidate_json,
		 observed_at, identity_status, news_id, retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		observationID, observationID+"-key", sourceID, "test-provider", []byte(`{"title":"availability PIT fixture"}`),
		observedAt, "matched", newsID, retentionUntil,
	); err != nil {
		t.Fatalf("insert Observation: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_item_versions
		(version_id, news_id, version_no, fingerprint, title, content_json, observed_at, observation_id)
		VALUES (?, ?, 1, ?, ?, ?, ?, ?)`,
		versionID, newsID, strings.Repeat("a", 64), "availability PIT fixture",
		[]byte(`{"title":"availability PIT fixture"}`), observedAt, observationID,
	); err != nil {
		t.Fatalf("insert Version: %v", err)
	}

	assertAvailableAt := func(asOf time.Time, want *time.Time) {
		t.Helper()
		record, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
			NewsID: newsID, VersionID: versionID, SystemAsOf: asOf.UTC(),
		})
		if want == nil {
			if !errors.Is(err, app.ErrEvidencePITNotFound) {
				t.Fatalf("GetEvidenceVersionAt(%s) error = %v, want strict PIT not found", asOf, err)
			}
			return
		}
		if err != nil {
			t.Fatalf("GetEvidenceVersionAt(%s): %v", asOf, err)
		}
		if record.AvailableAt == nil || !record.AvailableAt.Equal(*want) ||
			record.AvailableAt.Nanosecond() != 0 {
			t.Fatalf("available_at = %v, want %s", record.AvailableAt, want)
		}
	}

	degradedRecord, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: newsID, VersionID: versionID, SystemAsOf: now.UTC(),
		AvailabilityMode: app.AvailabilityModeDegraded,
	})
	if err != nil {
		t.Fatalf("degraded GetEvidenceVersionAt must return unknown-availability records: %v", err)
	}
	if degradedRecord.AvailableAt != nil {
		t.Fatalf("degraded GetEvidenceVersionAt AvailableAt = %v, want nil", degradedRecord.AvailableAt)
	}
	if degradedRecord.CanonicalURL != canonicalURL {
		t.Fatalf("GetEvidenceVersionAt CanonicalURL = %q, want %q", degradedRecord.CanonicalURL, canonicalURL)
	}

	assertListCount := func(asOf time.Time, want int) {
		t.Helper()
		records, err := repository.ListEvidenceVersionsAt(ctx, app.ListEvidenceRequest{
			CallerRef: "service:research", PurposeCode: app.EvidencePurposeResearchAnalysis,
			RequestedContentLevel: app.EvidenceContentMetadata, SystemAsOf: asOf.UTC(),
			Filters: &app.EvidenceQueryFilters{NewsIDs: []string{newsID}}, PageSize: 10,
		})
		if err != nil {
			t.Fatalf("ListEvidenceVersionsAt(%s): %v", asOf, err)
		}
		if len(records) != want {
			t.Fatalf("ListEvidenceVersionsAt(%s) returned %d records, want %d", asOf, len(records), want)
		}
	}

	assertAvailableAt(firstDecisionAt.Add(-time.Microsecond), nil)
	assertListCount(firstDecisionAt.Add(-time.Microsecond), 0)
	if _, err := db.ExecContext(ctx, `INSERT INTO news_version_availability_evidence
		(evidence_id, news_id, version_id, observation_id, field_path, raw_value,
		 source_timezone_or_offset, source_precision, parse_status, parse_reason_code,
		 candidate_available_at_utc, parser_version, evidence_ref, observed_at, recorded_at,
		 retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, NULL, ?, ?, ?)`,
		evidenceID, newsID, versionID, observationID, "data.available_time",
		candidateAvailableAt.Format(time.RFC3339), "Z", "second", "parsed",
		candidateAvailableAt, "availability-time-v1", observedAt, recordedAt, retentionUntil,
	); err != nil {
		t.Fatalf("insert availability Evidence: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_version_availability_decisions
		(decision_id, version_id, decision_seq, status, selected_evidence_id,
		 considered_evidence_ids, reason_code, review_rule_version, recorded_at)
		VALUES (?, ?, 1, 'verified', ?, JSON_ARRAY(?), ?, ?, ?)`,
		firstDecisionID, versionID, evidenceID, evidenceID,
		"availability.source_verified", "review-v1", firstDecisionAt,
	); err != nil {
		t.Fatalf("insert verified Decision: %v", err)
	}
	// 历史/异常写入即使存在 verified Decision，缺少可追溯证据引用也不得进入 PIT。
	assertAvailableAt(secondDecisionAt.Add(-time.Microsecond), nil)
	assertListCount(secondDecisionAt.Add(-time.Microsecond), 0)
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET evidence_ref = ? WHERE evidence_id = ?`, "https://source.example/evidence/1", evidenceID); err != nil {
		t.Fatalf("add availability evidence provenance: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET source_precision = 'year' WHERE evidence_id = ?`, evidenceID); err != nil {
		t.Fatalf("set invalid source precision: %v", err)
	}
	assertAvailableAt(secondDecisionAt.Add(-time.Microsecond), nil)
	assertListCount(secondDecisionAt.Add(-time.Microsecond), 0)
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET source_precision = 'second', source_timezone_or_offset = '' WHERE evidence_id = ?`, evidenceID); err != nil {
		t.Fatalf("clear source timezone: %v", err)
	}
	assertAvailableAt(secondDecisionAt.Add(-time.Microsecond), nil)
	assertListCount(secondDecisionAt.Add(-time.Microsecond), 0)
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET source_timezone_or_offset = 'Z' WHERE evidence_id = ?`, evidenceID); err != nil {
		t.Fatalf("restore source timezone: %v", err)
	}
	assertAvailableAt(secondDecisionAt.Add(-time.Microsecond), &candidateAvailableAt)
	assertListCount(secondDecisionAt.Add(-time.Microsecond), 1)

	// DEC-073 disclosure_boundary 是 PIT-safe 精度（见 domain.IsPITSafeAvailabilityPrecision
	// 与 NEWS-CTR-001 3.0.0）。读取路径必须接受该精度的 verified 证据；否则即使上游
	// 正确落库披露日保守边界，可用时间仍被过滤为 null。
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET source_precision = 'disclosure_boundary' WHERE evidence_id = ?`, evidenceID); err != nil {
		t.Fatalf("set disclosure_boundary precision: %v", err)
	}
	assertAvailableAt(secondDecisionAt.Add(-time.Microsecond), &candidateAvailableAt)
	assertListCount(secondDecisionAt.Add(-time.Microsecond), 1)
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET source_precision = 'second' WHERE evidence_id = ?`, evidenceID); err != nil {
		t.Fatalf("restore second precision: %v", err)
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO news_version_availability_decisions
		(decision_id, version_id, decision_seq, status, selected_evidence_id,
		 considered_evidence_ids, reason_code, review_rule_version,
		 supersedes_decision_id, recorded_at)
		VALUES (?, ?, 2, 'unresolved', NULL, JSON_ARRAY(?), ?, ?, ?, ?)`,
		secondDecisionID, versionID, evidenceID,
		"availability.review_pending", "review-v1", firstDecisionID, secondDecisionAt,
	); err != nil {
		t.Fatalf("insert superseding unresolved Decision: %v", err)
	}
	assertAvailableAt(secondDecisionAt.Add(time.Second), nil)
	assertListCount(secondDecisionAt.Add(time.Second), 0)

	thirdDecisionID := "availability-pit-decision-3-" + suffix
	thirdDecisionAt := now.Add(-500 * time.Millisecond)
	if _, err := db.ExecContext(ctx, `INSERT INTO news_version_availability_decisions
		(decision_id, version_id, decision_seq, status, selected_evidence_id,
		 considered_evidence_ids, reason_code, review_rule_version,
		 supersedes_decision_id, recorded_at)
		VALUES (?, ?, 3, 'verified', ?, JSON_ARRAY(?), ?, ?, ?, ?)`,
		thirdDecisionID, versionID, evidenceID, evidenceID,
		"availability.reverified", "review-v1", secondDecisionID, thirdDecisionAt,
	); err != nil {
		t.Fatalf("insert re-verified Decision: %v", err)
	}
	assertAvailableAt(now, &candidateAvailableAt)
	assertListCount(now, 1)

	// 业务发布时间早于研究截止点时，晚采集、晚完成审核的真实历史版本仍可使用。
	lateCollectionCutoff := candidateAvailableAt.Add(500 * time.Millisecond)
	assertAvailableAt(lateCollectionCutoff, &candidateAvailableAt)
	assertListCount(lateCollectionCutoff, 1)

	// 同一新闻的修订版在截止点后才公开：历史查询必须保留旧版本，不能按采集顺序覆盖。
	secondObservationID := "availability-pit-observation-v2-" + suffix
	secondVersionID := "availability-pit-version-v2-" + suffix
	secondEvidenceID := "availability-pit-evidence-v2-" + suffix
	secondRevisionDecisionID := "availability-pit-decision-v2-" + suffix
	secondObservedAt := now.Add(-20 * time.Minute)
	secondAvailableAt := candidateAvailableAt.Add(30 * time.Minute)
	secondRecordedAt := now.Add(-10 * time.Minute)
	if _, err := db.ExecContext(ctx, `INSERT INTO news_observations
		(observation_id, idempotency_key, source_id, provider_code, candidate_json,
		 observed_at, identity_status, news_id, retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		secondObservationID, secondObservationID+"-key", sourceID, "test-provider",
		[]byte(`{"title":"availability PIT revised fixture"}`), secondObservedAt,
		"matched", newsID, retentionUntil,
	); err != nil {
		t.Fatalf("insert revised Observation: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_item_versions
		(version_id, news_id, version_no, fingerprint, title, content_json, observed_at, observation_id)
		VALUES (?, ?, 2, ?, ?, ?, ?, ?)`,
		secondVersionID, newsID, strings.Repeat("b", 64), "availability PIT revised fixture",
		[]byte(`{"title":"availability PIT revised fixture"}`), secondObservedAt, secondObservationID,
	); err != nil {
		t.Fatalf("insert revised Version: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_version_availability_evidence
		(evidence_id, news_id, version_id, observation_id, field_path, raw_value,
		 source_timezone_or_offset, source_precision, parse_status, parse_reason_code,
		 candidate_available_at_utc, parser_version, evidence_ref, observed_at, recorded_at,
		 retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?)`,
		secondEvidenceID, newsID, secondVersionID, secondObservationID, "data.available_time",
		secondAvailableAt.Format(time.RFC3339), "Z", "second", "parsed",
		secondAvailableAt, "availability-time-v1", "https://source.example/evidence/revision-2",
		secondObservedAt, secondRecordedAt, retentionUntil,
	); err != nil {
		t.Fatalf("insert revised availability Evidence: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_version_availability_decisions
		(decision_id, version_id, decision_seq, status, selected_evidence_id,
		 considered_evidence_ids, reason_code, review_rule_version, recorded_at)
		VALUES (?, ?, 1, 'verified', ?, JSON_ARRAY(?), ?, ?, ?)`,
		secondRevisionDecisionID, secondVersionID, secondEvidenceID, secondEvidenceID,
		"availability.source_verified", "review-v1", secondRecordedAt.Add(time.Second),
	); err != nil {
		t.Fatalf("insert revised verified Decision: %v", err)
	}
	assertListVersion := func(asOf time.Time, wantVersionID string) {
		t.Helper()
		records, err := repository.ListEvidenceVersionsAt(ctx, app.ListEvidenceRequest{
			CallerRef: "service:research", PurposeCode: app.EvidencePurposeResearchAnalysis,
			RequestedContentLevel: app.EvidenceContentMetadata, SystemAsOf: asOf.UTC(),
			Filters: &app.EvidenceQueryFilters{NewsIDs: []string{newsID}}, PageSize: 10,
		})
		if err != nil {
			t.Fatalf("ListEvidenceVersionsAt(%s): %v", asOf, err)
		}
		if len(records) != 1 || records[0].Version.ID != wantVersionID {
			t.Fatalf("ListEvidenceVersionsAt(%s) versions=%v, want %s", asOf, evidenceVersionIDs(records), wantVersionID)
		}
	}
	assertListVersion(lateCollectionCutoff, versionID)
	assertListVersion(now, secondVersionID)

	// Observation 与 Availability Evidence 均已过保留期，但载荷尚未实际清理；历史准入仍按来源业务时间判断。
	expiredRetention := now.Add(-8 * time.Second)
	if _, err := db.ExecContext(ctx, `UPDATE news_observations SET retention_until = ? WHERE observation_id = ?`, expiredRetention, observationID); err != nil {
		t.Fatalf("expire Observation retention: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence SET retention_until = ? WHERE evidence_id = ?`, expiredRetention, evidenceID); err != nil {
		t.Fatalf("expire availability Evidence retention: %v", err)
	}
	assertAvailableAt(lateCollectionCutoff, &candidateAvailableAt)
	assertListCount(lateCollectionCutoff, 1)
	degradedAfterRetentionExpiry, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: newsID, VersionID: versionID, SystemAsOf: now,
		AvailabilityMode: app.AvailabilityModeDegraded,
	})
	if err != nil || degradedAfterRetentionExpiry.AvailableAt == nil ||
		!degradedAfterRetentionExpiry.AvailableAt.Equal(candidateAvailableAt) {
		t.Fatalf("degraded read after retention expiry = %+v err=%v, want the existing verified time", degradedAfterRetentionExpiry, err)
	}
	// 只恢复 Observation 的保留时间、让 Availability Evidence 继续保持过期，也不得改变历史可用性。
	if _, err := db.ExecContext(ctx, `UPDATE news_observations SET retention_until = ? WHERE observation_id = ?`, retentionUntil, observationID); err != nil {
		t.Fatalf("restore Observation retention: %v", err)
	}
	assertAvailableAt(lateCollectionCutoff, &candidateAvailableAt)
	assertListCount(lateCollectionCutoff, 1)
	degradedExpiredEvidence, err := repository.GetEvidenceVersionAt(ctx, app.GetEvidenceRequest{
		NewsID: newsID, VersionID: versionID, SystemAsOf: now,
		AvailabilityMode: app.AvailabilityModeDegraded,
	})
	if err != nil || degradedExpiredEvidence.AvailableAt == nil ||
		!degradedExpiredEvidence.AvailableAt.Equal(candidateAvailableAt) {
		t.Fatalf("degraded read after availability evidence expiry = %+v err=%v, want the existing verified time", degradedExpiredEvidence, err)
	}

	// 保留期过后、载荷未清理时，仍允许追加来源核验决策；审核时间晚于 retention_until 不影响证据真实性。
	// 决策 RecordedAt 必须晚于上一条决策，保留序列的时间单调性。
	lateDecisionID := "availability-pit-decision-after-retention-" + suffix
	lateDecisionAt := now.Add(time.Second)
	selectedEvidenceID := evidenceID
	lateDecision := domain.AvailabilityDecision{
		ID: lateDecisionID, VersionID: versionID, Sequence: 4,
		Status: domain.AvailabilityDecisionVerified, SelectedEvidenceID: &selectedEvidenceID,
		ConsideredEvidenceIDs: []string{evidenceID},
		ReasonCode:            "availability.source_verified_after_retention",
		ReviewRuleVersion:     "review-v1", SupersedesDecisionID: &thirdDecisionID,
		RecordedAt: lateDecisionAt,
	}
	if err := repository.AppendAvailabilityDecision(ctx, lateDecision); err != nil {
		t.Fatalf("append verified Decision after retention expiry: %v", err)
	}
	assertAvailableAt(lateDecisionAt.Add(time.Second), &candidateAvailableAt)
	assertListCount(lateDecisionAt.Add(time.Second), 1)

	// PIT 读取必须独立验证 selected_evidence_id 属于 considered_evidence_ids；
	// 即使数据库中存在绕过 Domain Validator 的异常历史决策，也不能采信。
	invalidDecisionID := "availability-pit-decision-5-" + suffix
	invalidDecisionAt := lateDecisionAt.Add(500 * time.Millisecond)
	if _, err := db.ExecContext(ctx, `INSERT INTO news_version_availability_decisions
		(decision_id, version_id, decision_seq, status, selected_evidence_id,
		 considered_evidence_ids, reason_code, review_rule_version,
		 supersedes_decision_id, recorded_at)
		VALUES (?, ?, 5, 'verified', ?, JSON_ARRAY(), ?, ?, ?, ?)`,
		invalidDecisionID, versionID, evidenceID,
		"availability.invalid_selected_evidence", "review-v1", lateDecisionID, invalidDecisionAt,
	); err != nil {
		t.Fatalf("insert malformed verified Decision: %v", err)
	}
	assertAvailableAt(invalidDecisionAt.Add(time.Second), nil)
	assertListCount(invalidDecisionAt.Add(time.Second), 1)
	assertListVersion(now, secondVersionID)

	purgedAt := now
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET raw_value = NULL, candidate_available_at_utc = NULL, payload_purged_at = ?
		WHERE evidence_id = ?`, purgedAt, evidenceID); err != nil {
		t.Fatalf("purge availability Evidence payload: %v", err)
	}
	assertAvailableAt(now, nil)
	assertListCount(now, 1)
	assertListVersion(now, secondVersionID)
}

func TestAppendAvailabilityDecisionSerializesConcurrentWritersMariaDBIntegration(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News availability decision integration")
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
	newsID := "availability-decision-news-" + suffix
	sourceID := "availability-decision-source-" + suffix
	endpointID := "availability-decision-endpoint-" + suffix
	observationID := "availability-decision-observation-" + suffix
	versionID := "availability-decision-version-" + suffix
	if err := insertIntegrationNewsItem(ctx, db, newsID); err != nil {
		t.Fatalf("insert News item: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	retentionUntil := now.Add(time.Hour)
	if _, err := db.ExecContext(ctx, `INSERT INTO news_observations
		(observation_id, idempotency_key, source_id, provider_code, endpoint_id,
		 source_policy_version_id, endpoint_policy_version_id,
		 provider_output_policy_ref, provider_output_policy_version_id,
		 candidate_json, observed_at, identity_status, news_id, retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		observationID, observationID+"-key", sourceID, "test-provider", endpointID,
		"source-policy-v1", "endpoint-policy-v1", "provider-policy-ref", "provider-policy-v1",
		[]byte(`{"title":"decision append fixture"}`), now.Add(-time.Minute),
		"matched", newsID, retentionUntil,
	); err != nil {
		t.Fatalf("insert Observation: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO news_item_versions
		(version_id, news_id, version_no, fingerprint, title, content_json, observed_at, observation_id)
		VALUES (?, ?, 1, ?, ?, ?, ?, ?)`,
		versionID, newsID, strings.Repeat("b", 64), "decision append fixture",
		[]byte(`{"title":"decision append fixture"}`), now.Add(-time.Minute), observationID,
	); err != nil {
		t.Fatalf("insert Version: %v", err)
	}
	evidenceID := "availability-decision-evidence-" + suffix
	candidateAvailableAt := now.Add(-2 * time.Minute).Truncate(time.Second)
	if _, err := db.ExecContext(ctx, `INSERT INTO news_version_availability_evidence
		(evidence_id, news_id, version_id, observation_id, field_path, raw_value,
		 source_timezone_or_offset, source_precision, parse_status, parse_reason_code,
		 candidate_available_at_utc, parser_version, evidence_ref, observed_at, recorded_at,
		 retention_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, NULL, ?, ?, ?)`,
		evidenceID, newsID, versionID, observationID, "data.available_time",
		candidateAvailableAt.Format(time.RFC3339), "Z", "second", "parsed",
		candidateAvailableAt, "availability-time-v1", now.Add(-time.Minute),
		now.Add(-30*time.Second), retentionUntil,
	); err != nil {
		t.Fatalf("insert availability Evidence: %v", err)
	}

	binding, err := repository.ResolveAvailabilityEvidenceSourceBinding(ctx, domain.AvailabilityEvidence{
		ID: evidenceID, NewsID: newsID, VersionID: versionID, ObservationID: observationID,
	})
	if err != nil {
		t.Fatalf("resolve availability evidence source binding: %v", err)
	}
	if binding.EvidenceID != evidenceID || binding.SourceID != sourceID || binding.EndpointID != endpointID ||
		binding.ProviderCode != "test-provider" || binding.SourcePolicyVersionID != "source-policy-v1" ||
		binding.EndpointPolicyVersionID != "endpoint-policy-v1" ||
		binding.ProviderOutputPolicyRef != "provider-policy-ref" ||
		binding.ProviderOutputPolicyVersionID != "provider-policy-v1" {
		t.Fatalf("source binding=%+v", binding)
	}
	if _, err := repository.ResolveAvailabilityEvidenceSourceBinding(ctx, domain.AvailabilityEvidence{
		ID:     "availability-decision-unknown-evidence-" + suffix,
		NewsID: newsID, VersionID: versionID, ObservationID: observationID,
	}); !errors.Is(err, ErrAvailabilityEvidenceBindingNotFound) {
		t.Fatalf("unknown evidence binding error=%v, want not found", err)
	}

	recordedAt := now
	makeFirst := func(id string) domain.AvailabilityDecision {
		return domain.AvailabilityDecision{
			ID:                    id,
			VersionID:             versionID,
			Sequence:              1,
			Status:                domain.AvailabilityDecisionUnresolved,
			ConsideredEvidenceIDs: []string{},
			ReasonCode:            "availability.review_pending",
			ReviewRuleVersion:     "review-v1",
			RecordedAt:            recordedAt,
		}
	}
	unknownEvidence := makeFirst("availability-decision-unknown-evidence-" + suffix)
	unknownEvidence.ConsideredEvidenceIDs = []string{"evidence-from-another-version"}
	if err := repository.AppendAvailabilityDecision(ctx, unknownEvidence); err == nil {
		t.Fatal("append with an Evidence ID not belonging to this Version succeeded")
	}

	start := make(chan struct{})
	results := make(chan struct {
		id  string
		err error
	}, 2)
	ids := []string{"availability-decision-a-" + suffix, "availability-decision-b-" + suffix}
	for _, id := range ids {
		go func(id string) {
			<-start
			results <- struct {
				id  string
				err error
			}{id: id, err: repository.AppendAvailabilityDecision(ctx, makeFirst(id))}
		}(id)
	}
	close(start)

	var winner string
	successes := 0
	conflicts := 0
	for range ids {
		result := <-results
		switch {
		case result.err == nil:
			successes++
			winner = result.id
		case errors.Is(result.err, ErrAvailabilityDecisionSequenceConflict):
			conflicts++
		default:
			t.Fatalf("concurrent append returned unexpected error: %v", result.err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent append successes=%d conflicts=%d, want 1 and 1", successes, conflicts)
	}

	wrongParent := makeFirst("availability-decision-wrong-parent-" + suffix)
	wrongParent.Sequence = 2
	wrongParentID := "not-the-latest-decision"
	wrongParent.SupersedesDecisionID = &wrongParentID
	if err := repository.AppendAvailabilityDecision(ctx, wrongParent); !errors.Is(err, ErrAvailabilityDecisionSequenceConflict) {
		t.Fatalf("wrong predecessor error = %v, want sequence conflict", err)
	}

	next := domain.AvailabilityDecision{
		ID:                    "availability-decision-next-" + suffix,
		VersionID:             versionID,
		Sequence:              2,
		Status:                domain.AvailabilityDecisionUnresolved,
		ConsideredEvidenceIDs: []string{},
		ReasonCode:            "availability.review_pending",
		ReviewRuleVersion:     "review-v1",
		SupersedesDecisionID:  &winner,
		RecordedAt:            recordedAt,
	}
	if err := repository.AppendAvailabilityDecision(ctx, next); err != nil {
		t.Fatalf("append valid successor: %v", err)
	}
	selectedEvidenceID := evidenceID
	verified := domain.AvailabilityDecision{
		ID:                    "availability-decision-verified-" + suffix,
		VersionID:             versionID,
		Sequence:              3,
		Status:                domain.AvailabilityDecisionVerified,
		SelectedEvidenceID:    &selectedEvidenceID,
		ConsideredEvidenceIDs: []string{evidenceID},
		ReasonCode:            "availability.source_verified",
		ReviewRuleVersion:     "review-v1",
		SupersedesDecisionID:  &next.ID,
		RecordedAt:            recordedAt,
	}
	if err := repository.AppendAvailabilityDecision(ctx, verified); err == nil {
		t.Fatal("verified Decision without evidence_ref/evidence_hash must be rejected")
	}
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET evidence_ref = ? WHERE evidence_id = ?`, "https://source.example/evidence/1", evidenceID); err != nil {
		t.Fatalf("add selected Evidence provenance: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET source_precision = 'year' WHERE evidence_id = ?`, evidenceID); err != nil {
		t.Fatalf("set invalid source precision: %v", err)
	}
	if err := repository.AppendAvailabilityDecision(ctx, verified); err == nil {
		t.Fatal("verified Decision with unsupported source precision must be rejected")
	}
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET source_precision = 'second', source_timezone_or_offset = '' WHERE evidence_id = ?`, evidenceID); err != nil {
		t.Fatalf("clear source timezone: %v", err)
	}
	if err := repository.AppendAvailabilityDecision(ctx, verified); err == nil {
		t.Fatal("verified Decision without source timezone must be rejected")
	}
	if _, err := db.ExecContext(ctx, `UPDATE news_version_availability_evidence
		SET source_timezone_or_offset = 'Z' WHERE evidence_id = ?`, evidenceID); err != nil {
		t.Fatalf("restore source timezone: %v", err)
	}
	if err := repository.AppendAvailabilityDecision(ctx, verified); err != nil {
		t.Fatalf("append verified Decision with eligible and traceable Evidence: %v", err)
	}

	var count int
	var maxSequence uint64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), MAX(decision_seq)
		FROM news_version_availability_decisions WHERE version_id = ?`, versionID).Scan(&count, &maxSequence); err != nil {
		t.Fatal(err)
	}
	if count != 3 || maxSequence != 3 {
		t.Fatalf("decision chain count=%d max_sequence=%d, want 3 and 3", count, maxSequence)
	}

	latest, err := repository.LatestAvailabilityDecisionForVersion(ctx, versionID)
	if err != nil {
		t.Fatalf("read latest availability decision: %v", err)
	}
	if latest.VersionID != versionID || latest.DecisionID != verified.ID ||
		latest.Sequence != 3 || latest.Status != domain.AvailabilityDecisionVerified {
		t.Fatalf("latest decision state=%+v, want verified decision %s", latest, verified.ID)
	}
	if _, err := repository.LatestAvailabilityDecisionForVersion(ctx, "availability-decision-unknown-"+suffix); !errors.Is(err, ErrAvailabilityDecisionNotFound) {
		t.Fatalf("unknown version latest decision error=%v, want not found", err)
	}
}
