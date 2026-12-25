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
	if request.PublishedAtTo != nil && request.PublishedAtTo.Before(asOf) {
		// SystemAsOf 记录真实系统时点；PublishedAtTo 限制研究日期，两者不能混为一个时间。
		asOf = request.PublishedAtTo.UTC()
	}
	query := evidencePITSelect + ` WHERE o.payload_purged_at IS NULL AND v.news_id = ?`
	args := []any{request.NewsID}
	// 精确时间按 UTC 比较；日期级发布时间必须早于 cutoff 所在上海自然日。
	query += " AND ((v.published_at IS NOT NULL AND v.published_at <= ?) OR (v.published_at IS NULL AND v.published_date IS NOT NULL AND v.published_date < DATE(DATE_ADD(?, INTERVAL 8 HOUR))))"
	args = append(args, asOf, asOf)
	orderBy := " ORDER BY COALESCE(DATE(DATE_ADD(v.published_at, INTERVAL 8 HOUR)), v.published_date) DESC, v.published_at DESC, v.version_id ASC"

	if request.VersionID != "" {
		targetArgs := append(append([]any(nil), args...), request.VersionID)
		target, err := scanEvidencePITRecord(r.db.QueryRowContext(ctx, query+" AND v.version_id = ?", targetArgs...))
		if errors.Is(err, sql.ErrNoRows) {
			return app.EvidencePITRecord{}, app.ErrEvidencePITNotFound
		}
		if err != nil {
			return app.EvidencePITRecord{}, err
		}

		// 显式指定 VersionID 也不能绕过同一上海自然日的内容版本歧义。
		rows, err := r.db.QueryContext(ctx, query+orderBy, args...)
		if err != nil {
			return app.EvidencePITRecord{}, err
		}
		defer rows.Close()
		for rows.Next() {
			other, scanErr := scanEvidencePITRecord(rows)
			if scanErr != nil {
				return app.EvidencePITRecord{}, scanErr
			}
			if sameEvidencePublication(target.Version, other.Version) &&
				target.Version.Fingerprint != other.Version.Fingerprint {
				return app.EvidencePITRecord{}, app.ErrEvidenceVersionAmbiguous
			}
		}
		if err := rows.Err(); err != nil {
			return app.EvidencePITRecord{}, err
		}
		return target, nil
	}

	// 同一来源可用时刻若对应多个不同内容指纹，无法证明哪个内容版本先后生效。
	// 相同指纹只是重复记录，可按稳定 ID 去重；不同指纹必须返回歧义。
	rows, err := r.db.QueryContext(ctx, query+orderBy, args...)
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
		if !sameEvidencePublication(record.Version, second.Version) {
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
		published_date, published_at, version_observed_at, version_observation_id, canonical_url
	) AS (` + evidencePITSelect + `) SELECT * FROM evidence_versions v
		WHERE v.payload_purged_at IS NULL AND ((v.published_at IS NOT NULL AND v.published_at <= ?) OR (v.published_at IS NULL AND v.published_date IS NOT NULL AND v.published_date < DATE(DATE_ADD(?, INTERVAL 8 HOUR))))
		AND NOT EXISTS (
			SELECT 1 FROM evidence_versions newer
			WHERE newer.news_id = v.news_id
				AND newer.payload_purged_at IS NULL
				AND ((newer.published_at IS NOT NULL AND newer.published_at <= ?) OR (newer.published_at IS NULL AND newer.published_date IS NOT NULL AND newer.published_date < DATE(DATE_ADD(?, INTERVAL 8 HOUR))))
				AND (
					COALESCE(DATE(DATE_ADD(newer.published_at, INTERVAL 8 HOUR)), newer.published_date) > COALESCE(DATE(DATE_ADD(v.published_at, INTERVAL 8 HOUR)), v.published_date) OR
					(COALESCE(DATE(DATE_ADD(newer.published_at, INTERVAL 8 HOUR)), newer.published_date) = COALESCE(DATE(DATE_ADD(v.published_at, INTERVAL 8 HOUR)), v.published_date) AND (newer.published_at IS NULL OR v.published_at IS NULL) AND newer.fingerprint <> v.fingerprint) OR
					(newer.published_at IS NOT NULL AND v.published_at IS NOT NULL AND newer.published_at > v.published_at) OR
					(newer.published_at IS NOT NULL AND v.published_at IS NOT NULL AND newer.published_at = v.published_at AND newer.fingerprint <> v.fingerprint) OR
					(COALESCE(DATE(DATE_ADD(newer.published_at, INTERVAL 8 HOUR)), newer.published_date) = COALESCE(DATE(DATE_ADD(v.published_at, INTERVAL 8 HOUR)), v.published_date) AND newer.fingerprint = v.fingerprint AND newer.published_at IS NOT NULL AND v.published_at IS NULL) OR
					(newer.fingerprint = v.fingerprint AND newer.version_id < v.version_id AND ((newer.published_at IS NULL AND v.published_at IS NULL) OR (newer.published_at IS NOT NULL AND v.published_at IS NOT NULL)))
				)
		)`
	asOf := request.SystemAsOf.UTC()
	args := []any{asOf, asOf, asOf, asOf}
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
		query += " AND ((v.published_at IS NOT NULL AND v.published_at >= ?) OR (v.published_at IS NULL AND v.published_date >= DATE(DATE_ADD(?, INTERVAL 8 HOUR))))"
		args = append(args, filters.PublishedAtFrom.UTC(), filters.PublishedAtFrom.UTC())
	}
	if filters.PublishedAtTo != nil {
		query += " AND ((v.published_at IS NOT NULL AND v.published_at <= ?) OR (v.published_at IS NULL AND v.published_date < DATE(DATE_ADD(?, INTERVAL 8 HOUR))))"
		args = append(args, filters.PublishedAtTo.UTC(), filters.PublishedAtTo.UTC())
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
		published_date, published_at, version_observed_at, version_observation_id, canonical_url
	) AS (` + evidencePITSelect + `)
		SELECT COUNT(DISTINCT v.news_id)
		FROM evidence_versions v
		WHERE v.payload_purged_at IS NULL AND ((v.published_at IS NOT NULL AND v.published_at <= ?) OR (v.published_at IS NULL AND v.published_date IS NOT NULL AND v.published_date < DATE(DATE_ADD(?, INTERVAL 8 HOUR))))
		AND EXISTS (
			SELECT 1 FROM evidence_versions other
			WHERE other.news_id = v.news_id
				AND other.fingerprint <> v.fingerprint
				AND other.payload_purged_at IS NULL
				AND ((other.published_at IS NOT NULL AND other.published_at <= ?) OR (other.published_at IS NULL AND other.published_date IS NOT NULL AND other.published_date < DATE(DATE_ADD(?, INTERVAL 8 HOUR))))
				AND COALESCE(DATE(DATE_ADD(other.published_at, INTERVAL 8 HOUR)), other.published_date) = COALESCE(DATE(DATE_ADD(v.published_at, INTERVAL 8 HOUR)), v.published_date)
				AND (other.published_at IS NULL OR v.published_at IS NULL OR other.published_at = v.published_at)
		)`
	args := []any{request.SystemAsOf.UTC(), request.SystemAsOf.UTC(), request.SystemAsOf.UTC(), request.SystemAsOf.UTC()}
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
		query += " AND ((v.published_at IS NOT NULL AND v.published_at >= ?) OR (v.published_at IS NULL AND v.published_date >= DATE(DATE_ADD(?, INTERVAL 8 HOUR))))"
		args = append(args, filters.PublishedAtFrom.UTC(), filters.PublishedAtFrom.UTC())
	}
	if filters.PublishedAtTo != nil {
		query += " AND ((v.published_at IS NOT NULL AND v.published_at <= ?) OR (v.published_at IS NULL AND v.published_date < DATE(DATE_ADD(?, INTERVAL 8 HOUR))))"
		args = append(args, filters.PublishedAtTo.UTC(), filters.PublishedAtTo.UTC())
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

// evidencePITSelect 同时返回精确发布时间和日期级发布时间；二者不能互相伪造。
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
	v.publisher_name, v.publisher_domain, v.author, v.published_date, v.published_at,
	v.observed_at, v.observation_id,
	i.canonical_url
	FROM news_item_versions v
	INNER JOIN news_observations o
		ON o.observation_id = v.observation_id AND o.news_id = v.news_id
	INNER JOIN news_items i ON i.news_id = v.news_id`

func scanEvidencePITRecord(row rowScanner) (app.EvidencePITRecord, error) {
	var result app.EvidencePITRecord
	var observation domain.Observation
	var version domain.NewsItemVersion
	var policyAt, retentionUntil, payloadPurgedAt, publishedDate, publishedAt sql.NullTime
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
		&publishedDate, &publishedAt, &version.ObservedAt, &version.ObservationID, &canonicalURL,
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
	if publishedDate.Valid {
		version.PublishedDate = publishedDate.Time.Format("2006-01-02")
	}
	if publishedAt.Valid {
		value := publishedAt.Time.UTC()
		version.PublishedAt = &value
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

func sameEvidencePublication(left, right domain.NewsItemVersion) bool {
	leftDate := left.PublishedDate
	if leftDate == "" && left.PublishedAt != nil {
		leftDate = left.PublishedAt.In(evidenceShanghaiLocation()).Format("2006-01-02")
	}
	rightDate := right.PublishedDate
	if rightDate == "" && right.PublishedAt != nil {
		rightDate = right.PublishedAt.In(evidenceShanghaiLocation()).Format("2006-01-02")
	}
	if leftDate != rightDate {
		return false
	}
	if left.PublishedDate != "" || right.PublishedDate != "" {
		return true
	}
	return sameEvidencePublishedAt(left.PublishedAt, right.PublishedAt)
}

func evidenceShanghaiLocation() *time.Location {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return location
}

func isEvidenceUTC(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}
