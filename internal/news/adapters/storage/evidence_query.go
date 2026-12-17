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

// GetEvidenceVersionAt returns an explicitly requested version or the unique
// latest version visible at system_as_of. Implicit selection rejects tied
// source-availability timestamps instead of inferring source order locally.
// Strict reads require verified source availability.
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
	query := evidencePITSelect + ` WHERE v.news_id = ?`
	args := []any{request.NewsID}
	if request.VersionID != "" {
		query += " AND v.version_id = ?"
		args = append(args, request.VersionID)
	}
	// 显式版本也必须按来源业务可用时间判断；ObservedAt 只作采集审计，不能代替历史准入。
	// 严格模式拒绝未知可用时间；降级模式允许未知值用于诊断，但仍排除截止点之后公开的版本。
	if request.DegradesAvailability() {
		query += " HAVING available_at IS NULL OR available_at <= ?"
	} else {
		query += " HAVING available_at IS NOT NULL AND available_at <= ?"
	}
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

// ListEvidenceVersionsAt returns the unique latest version of each News Item
// visible at system_as_of. News Items with tied source-availability timestamps
// across distinct versions are excluded as historically ambiguous.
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
	// 先按来源业务可用时间筛选，再从每条新闻中选取截止点前可用的最新内容版本。
	// 这样即使旧版本在截止日之后才被采集，也不会因为 observed_at 较晚而被排除；
	// 截止日之后才公开的修订版本则不会覆盖截止点前的版本。
	query := `WITH evidence_versions (
		observation_id, idempotency_key, source_id, provider_code, query_dimension,
		endpoint_id, source_policy_version_id, endpoint_policy_version_id,
		provider_output_policy_ref, provider_output_policy_version_id, policy_evaluated_at,
		candidate_json, observation_observed_at, retention_until, payload_purged_at,
		identity_status, observation_news_id, reason_code, version_id, news_id,
		version_no, fingerprint, title, publisher_name, publisher_domain, author,
		published_at, version_observed_at, version_observation_id, available_at, canonical_url
	) AS (` + evidencePITSelect + `) SELECT * FROM evidence_versions v
		WHERE v.available_at IS NOT NULL AND v.available_at <= ?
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
	// 不可证明来源业务可用时间的版本不进入严格历史快照。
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

// CountAmbiguousEvidenceVersionsAt reports how many News Items are excluded
// because distinct content versions share the same verified source availability time.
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
		WHERE v.available_at IS NOT NULL AND v.available_at <= ?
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
	(
		SELECT availability_evidence.candidate_available_at_utc
		FROM news_version_availability_decisions availability_decision
		INNER JOIN news_version_availability_evidence availability_evidence
			ON availability_evidence.version_id = availability_decision.version_id
			AND availability_evidence.evidence_id = availability_decision.selected_evidence_id
			AND availability_evidence.news_id = o.news_id
			AND availability_evidence.observation_id = o.observation_id
			AND availability_evidence.observed_at = o.observed_at
		WHERE availability_decision.version_id = v.version_id
			AND availability_decision.decision_seq = (
				SELECT MAX(latest_decision.decision_seq)
				FROM news_version_availability_decisions latest_decision
				WHERE latest_decision.version_id = v.version_id
			)
			
			AND availability_decision.status = 'verified'
			AND JSON_CONTAINS(availability_decision.considered_evidence_ids,
				JSON_QUOTE(availability_decision.selected_evidence_id)) = 1
			AND availability_evidence.parse_status = 'parsed'
			AND availability_evidence.parse_reason_code = ''
			AND availability_evidence.source_precision IN ('second', 'minute', 'disclosure_boundary')
			AND NULLIF(TRIM(availability_evidence.source_timezone_or_offset), '') IS NOT NULL
			AND NULLIF(TRIM(availability_evidence.field_path), '') IS NOT NULL
			AND availability_evidence.field_path = TRIM(availability_evidence.field_path)
			AND NULLIF(TRIM(availability_evidence.parser_version), '') IS NOT NULL
			AND availability_evidence.parser_version = TRIM(availability_evidence.parser_version)
			AND availability_evidence.recorded_at >= availability_evidence.observed_at
			AND availability_evidence.recorded_at <= availability_decision.recorded_at
			AND availability_evidence.observed_at <= availability_decision.recorded_at
			AND availability_evidence.retention_until > availability_evidence.recorded_at
			AND availability_evidence.retention_until > availability_decision.recorded_at
			-- retention_until 只决定清理时机；只要载荷未实际清理，历史 PIT 仍可读取。
			AND availability_evidence.retention_until <= o.retention_until
			AND availability_evidence.payload_purged_at IS NULL
			AND availability_evidence.raw_value IS NOT NULL
			AND availability_evidence.raw_value <> ''
			AND availability_evidence.candidate_available_at_utc IS NOT NULL
			AND MICROSECOND(availability_evidence.candidate_available_at_utc) = 0
			AND (
				availability_evidence.evidence_ref IS NULL OR
				(availability_evidence.evidence_ref <> '' AND
				 availability_evidence.evidence_ref = TRIM(availability_evidence.evidence_ref))
			)
			AND (
				availability_evidence.evidence_hash IS NULL OR
				(CHAR_LENGTH(availability_evidence.evidence_hash) = 64 AND
				 availability_evidence.evidence_hash = LOWER(availability_evidence.evidence_hash) AND
				 availability_evidence.evidence_hash REGEXP '^[0-9a-f]+$')
			)
			AND (
				(availability_evidence.evidence_ref IS NOT NULL AND availability_evidence.evidence_ref <> '') OR
				(availability_evidence.evidence_hash IS NOT NULL AND availability_evidence.evidence_hash <> '')
			)
			AND o.payload_purged_at IS NULL
			-- 返回已核验的原始来源时间，由外层按研究截止点筛选。
			-- 不能在这里把未来时间压成 NULL，否则降级模式会误判为“时间未知”。
			AND availability_evidence.candidate_available_at_utc IS NOT NULL
		LIMIT 1
	) AS available_at,
	i.canonical_url
	FROM news_item_versions v
	INNER JOIN news_observations o
		ON o.observation_id = v.observation_id AND o.news_id = v.news_id
	INNER JOIN news_items i ON i.news_id = v.news_id
	-- 观察记录与其载荷必须仍在当前保留期内；该门槛不与历史研究截止时间比较。
	WHERE o.payload_purged_at IS NULL
		AND o.retention_until > UTC_TIMESTAMP(6)`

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
