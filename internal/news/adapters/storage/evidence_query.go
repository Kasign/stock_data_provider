package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

// GetEvidenceVersionAt 按新闻发布时间读取截止点前的内容版本。
// 同一发布时间存在不同内容版本时返回歧义，不猜测版本先后。
func (r *MySQLRepository) GetEvidenceVersionAt(
	ctx context.Context,
	request app.GetEvidenceRequest,
) (app.EvidencePITRecord, error) {
	if r == nil || r.db == nil || ctx == nil ||
		request.NewsID == "" || request.NewsID != strings.TrimSpace(request.NewsID) ||
		(request.VersionID != "" && request.VersionID != strings.TrimSpace(request.VersionID)) ||
		request.SystemAsOf.IsZero() || !isEvidenceUTC(request.SystemAsOf) {
		return app.EvidencePITRecord{}, app.ErrInvalidEvidenceQuery
	}

	asOf := request.SystemAsOf.UTC()
	query := evidencePITSelect + ` WHERE o.payload_purged_at IS NULL AND v.news_id = ?`
	args := []any{request.NewsID}
	if request.VersionID != "" {
		query += " AND v.version_id = ?"
		args = append(args, request.VersionID)
	}
	// 发布时间是唯一业务时间。缺失发布时间的新闻不进入历史研究，不能用采集时间补齐。
	query += " HAVING available_at IS NOT NULL AND available_at <= ?"
	args = append(args, asOf)
	if request.VersionID != "" {
		record, err := scanEvidencePITRecord(r.db.QueryRowContext(ctx, query, args...))
		if errors.Is(err, sql.ErrNoRows) {
			return app.EvidencePITRecord{}, app.ErrEvidencePITNotFound
		}
		if err != nil {
			return app.EvidencePITRecord{}, err
		}
		return record, nil
	}

	// 同一来源可用时刻若对应多个不同内容指纹，无法证明哪个内容版本先后生效。
	// 相同指纹只是重复记录，可按稳定 ID 去重；不同指纹必须返回歧义。
	query += " ORDER BY available_at DESC, v.version_id ASC"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return app.EvidencePITRecord{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return app.EvidencePITRecord{}, err
		}
		return app.EvidencePITRecord{}, app.ErrEvidencePITNotFound
	}
	record, err := scanEvidencePITRecord(rows)
	if err != nil {
		return app.EvidencePITRecord{}, err
	}
	for rows.Next() {
		second, scanErr := scanEvidencePITRecord(rows)
		if scanErr != nil {
			return app.EvidencePITRecord{}, scanErr
		}
		if !sameEvidenceAvailableAt(record.AvailableAt, second.AvailableAt) {
			break
		}
		if record.Version.Fingerprint != second.Version.Fingerprint {
			return app.EvidencePITRecord{}, app.ErrEvidenceVersionAmbiguous
		}
	}
	if err := rows.Err(); err != nil {
		return app.EvidencePITRecord{}, err
	}
	return record, nil
}

func sameEvidenceAvailableAt(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}

// ListEvidenceVersionsAt 按 PublishedAt 返回截止点前每条新闻的最新版本。
// 不同内容版本具有相同发布时间时无法确定先后，因此排除该新闻。
// One extra row is read so the caller can detect a result set larger than the snapshot limit.
func (r *MySQLRepository) ListEvidenceVersionsAt(
	ctx context.Context,
	request app.ListEvidenceRequest,
) ([]app.EvidencePITRecord, error) {
	now := time.Now().UTC()
	if r == nil || r.db == nil || ctx == nil ||
		request.Validate(now) != nil || request.Cursor != nil {
		return nil, app.ErrInvalidEvidenceQuery
	}
	filters := request.Filters
	// 先按发布时间筛选，再从每条新闻中选取截止点前发布时间最新的内容版本。
	// 采集时间只作诊断；晚采集的旧新闻仍可进入历史研究，截止点之后发布的内容不能进入。
	query := `WITH evidence_versions (
		observation_id, idempotency_key, source_id, provider_code, query_dimension,
		endpoint_id, source_policy_version_id, endpoint_policy_version_id,
		provider_output_policy_ref, provider_output_policy_version_id, policy_evaluated_at,
		candidate_json, observation_observed_at, retention_until, payload_purged_at,
		identity_status, observation_news_id, reason_code, version_id, news_id,
		version_no, fingerprint, title, publisher_name, publisher_domain, author,
		published_at, version_observed_at, version_observation_id, available_at, canonical_url
	) AS (` + evidencePITSelect + `) SELECT * FROM evidence_versions v
		WHERE v.payload_purged_at IS NULL AND v.available_at IS NOT NULL AND v.available_at <= ?
		AND NOT EXISTS (
			SELECT 1 FROM evidence_versions newer
			WHERE newer.news_id = v.news_id
				AND newer.available_at IS NOT NULL AND newer.available_at <= ?
				AND (
					newer.available_at > v.available_at OR
					(newer.available_at = v.available_at AND newer.fingerprint <> v.fingerprint) OR
					(newer.available_at = v.available_at AND newer.fingerprint = v.fingerprint AND newer.version_id < v.version_id)
				)
		)`
	asOf := request.SystemAsOf.UTC()
	args := []any{asOf, asOf}
	if len(filters.NewsIDs) > 0 {
		query += " AND v.news_id IN (" + evidencePlaceholders(len(filters.NewsIDs)) + ")"
		for _, value := range filters.NewsIDs {
			args = append(args, value)
		}
	}
	if len(filters.SourceRefs) > 0 {
		query += " AND v.source_id IN (" + evidencePlaceholders(len(filters.SourceRefs)) + ")"
		for _, value := range filters.SourceRefs {
			args = append(args, value)
		}
	}
	if filters.PublishedAtFrom != nil {
		query += " AND v.published_at >= ?"
		args = append(args, filters.PublishedAtFrom.UTC())
	}
	if filters.PublishedAtTo != nil {
		query += " AND v.published_at <= ?"
		args = append(args, filters.PublishedAtTo.UTC())
	}
	// 兼容性过滤字段也按发布时间解释，业务调用统一使用 PublishedAtFrom/To。
	if filters.AvailableAtFrom != nil {
		query += " AND v.available_at >= ?"
		args = append(args, filters.AvailableAtFrom.UTC())
	}
	if filters.AvailableAtTo != nil {
		query += " AND v.available_at <= ?"
		args = append(args, filters.AvailableAtTo.UTC())
	}
	query += " ORDER BY v.version_observed_at DESC, v.news_id ASC, v.version_id ASC LIMIT ?"
	args = append(args, app.MaximumEvidenceSnapshotSize+1)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	records := make([]app.EvidencePITRecord, 0)
	for rows.Next() {
		record, err := scanEvidencePITRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

// CountAmbiguousEvidenceVersionsAt 统计同一发布时间存在多个不同内容版本的新闻数。
func (r *MySQLRepository) CountAmbiguousEvidenceVersionsAt(
	ctx context.Context,
	request app.ListEvidenceRequest,
) (int, error) {
	now := time.Now().UTC()
	if r == nil || r.db == nil || ctx == nil ||
		request.Validate(now) != nil || request.Cursor != nil {
		return 0, app.ErrInvalidEvidenceQuery
	}
	filters := request.Filters
	query := `WITH evidence_versions (
		observation_id, idempotency_key, source_id, provider_code, query_dimension,
		endpoint_id, source_policy_version_id, endpoint_policy_version_id,
		provider_output_policy_ref, provider_output_policy_version_id, policy_evaluated_at,
		candidate_json, observation_observed_at, retention_until, payload_purged_at,
		identity_status, observation_news_id, reason_code, version_id, news_id,
		version_no, fingerprint, title, publisher_name, publisher_domain, author,
		published_at, version_observed_at, version_observation_id, available_at, canonical_url
	) AS (` + evidencePITSelect + `)
		SELECT COUNT(DISTINCT v.news_id)
		FROM evidence_versions v
		WHERE v.payload_purged_at IS NULL AND v.available_at IS NOT NULL AND v.available_at <= ?
		AND EXISTS (
			SELECT 1 FROM evidence_versions other
			WHERE other.news_id = v.news_id
				AND other.fingerprint <> v.fingerprint
				AND other.available_at = v.available_at
		)`
	args := []any{request.SystemAsOf.UTC()}
	if len(filters.NewsIDs) > 0 {
		query += " AND v.news_id IN (" + evidencePlaceholders(len(filters.NewsIDs)) + ")"
		for _, value := range filters.NewsIDs {
			args = append(args, value)
		}
	}
	if len(filters.SourceRefs) > 0 {
		query += " AND v.source_id IN (" + evidencePlaceholders(len(filters.SourceRefs)) + ")"
		for _, value := range filters.SourceRefs {
			args = append(args, value)
		}
	}
	if filters.PublishedAtFrom != nil {
		query += " AND v.published_at >= ?"
		args = append(args, filters.PublishedAtFrom.UTC())
	}
	if filters.PublishedAtTo != nil {
		query += " AND v.published_at <= ?"
		args = append(args, filters.PublishedAtTo.UTC())
	}
	if filters.AvailableAtFrom != nil {
		query += " AND v.available_at >= ?"
		args = append(args, filters.AvailableAtFrom.UTC())
	}
	if filters.AvailableAtTo != nil {
		query += " AND v.available_at <= ?"
		args = append(args, filters.AvailableAtTo.UTC())
	}
	var count int
	if err := r.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func evidencePlaceholders(count int) string {
	return strings.TrimRight(strings.Repeat("?,", count), ",")
}

// evidencePITSelect 将 PublishedAt 作为统一业务时间返回给现有 PIT 查询结构。
// 观察时间和载荷保留字段仍用于诊断、审计及实际清理，不参与历史准入。
const evidencePITSelect = `SELECT
	o.observation_id, o.idempotency_key, o.source_id, o.provider_code,
	o.query_dimension, o.endpoint_id, o.source_policy_version_id, o.endpoint_policy_version_id,
	o.provider_output_policy_ref, o.provider_output_policy_version_id,
	o.policy_evaluated_at,
	CASE WHEN o.payload_purged_at IS NULL THEN o.candidate_json ELSE JSON_OBJECT() END,
	o.observed_at, o.retention_until, o.payload_purged_at, o.identity_status,
	o.news_id, o.reason_code,
	v.version_id, v.news_id, v.version_no, v.fingerprint, v.title,
	v.publisher_name, v.publisher_domain, v.author, v.published_at,
	v.observed_at, v.observation_id,
	v.published_at AS available_at,
	i.canonical_url
	FROM news_item_versions v
	INNER JOIN news_observations o
		ON o.observation_id = v.observation_id AND o.news_id = v.news_id
	INNER JOIN news_items i ON i.news_id = v.news_id`

func scanEvidencePITRecord(row rowScanner) (app.EvidencePITRecord, error) {
	var result app.EvidencePITRecord
	var observation domain.Observation
	var version domain.NewsItemVersion
	var policyAt, retentionUntil, payloadPurgedAt, publishedAt, availableAt sql.NullTime
	var newsID, canonicalURL sql.NullString
	var candidateJSON []byte
	var identityStatus string

	err := row.Scan(
		&observation.ID, &observation.IdempotencyKey, &observation.SourceID,
		&observation.ProviderCode, &observation.QueryDimension, &observation.EndpointID,
		&observation.SourcePolicyVersionID, &observation.EndpointPolicyVersionID,
		&observation.ProviderOutputPolicyRef, &observation.ProviderOutputPolicyVersionID,
		&policyAt, &candidateJSON, &observation.ObservedAt, &retentionUntil, &payloadPurgedAt, &identityStatus,
		&newsID, &observation.ReasonCode,
		&version.ID, &version.NewsID, &version.VersionNo, &version.Fingerprint,
		&version.Title, &version.PublisherName, &version.PublisherDomain, &version.Author,
		&publishedAt, &version.ObservedAt, &version.ObservationID, &availableAt, &canonicalURL,
	)
	if err != nil {
		return app.EvidencePITRecord{}, err
	}
	if err := json.Unmarshal(candidateJSON, &observation.Candidate); err != nil {
		return app.EvidencePITRecord{}, err
	}
	if policyAt.Valid {
		observation.PolicyEvaluatedAt = policyAt.Time.UTC()
	}
	if newsID.Valid {
		observation.NewsID = newsID.String
	}
	if publishedAt.Valid {
		value := publishedAt.Time.UTC()
		version.PublishedAt = &value
	}
	if availableAt.Valid {
		value := availableAt.Time.UTC()
		result.AvailableAt = &value
	}
	if canonicalURL.Valid {
		result.CanonicalURL = canonicalURL.String
	}
	observation.IdentityStatus = domain.ObservationStatus(identityStatus)
	observation.ObservedAt = observation.ObservedAt.UTC()
	if retentionUntil.Valid {
		observation.RetentionUntil = retentionUntil.Time.UTC()
	}
	if payloadPurgedAt.Valid {
		value := payloadPurgedAt.Time.UTC()
		observation.PayloadPurgedAt = &value
		observation.Candidate = domain.Candidate{}
	}
	version.ObservedAt = version.ObservedAt.UTC()
	result.SourceRef = observation.SourceID
	result.ProviderRef = observation.ProviderCode
	result.Observation = observation
	result.Version = version
	return result, nil
}

func isEvidenceUTC(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}
