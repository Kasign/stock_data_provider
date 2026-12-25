package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

const (
	newsTransactionLockWaitSeconds = 10
	newsTransactionReleaseTimeout  = 5 * time.Second
)

// MySQLRepository implements News persistence ports on a borrowed shared DB.
// It never opens, configures, or closes the database connection pool.
type MySQLRepository struct {
	db *sql.DB
}

var _ app.IdentityRepository = (*MySQLRepository)(nil)
var _ app.EvidencePITRepository = (*MySQLRepository)(nil)

var _ app.IdentityTransaction = (*mysqlNewsTransaction)(nil)

// NewMySQLRepository wraps the Server-owned MariaDB connection pool.
func NewMySQLRepository(db *sql.DB) (*MySQLRepository, error) {
	if db == nil {
		return nil, errors.New("news storage: database is required")
	}
	return &MySQLRepository{db: db}, nil
}

func nullableStringPointer(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func (r *MySQLRepository) WithinIdentityTransaction(ctx context.Context, fn func(app.IdentityTransaction) error) error {
	if r == nil || r.db == nil || ctx == nil || fn == nil {
		return app.ErrInvalidRequest
	}
	return r.withTransaction(ctx, "", &sql.TxOptions{Isolation: sql.LevelRepeatableRead}, func(tx *sql.Tx, acquire func(string) error) error {
		return fn(&mysqlNewsTransaction{tx: tx, acquire: acquire})
	})
}

type mysqlNewsTransaction struct {
	tx      *sql.Tx
	acquire func(string) error
}

func (r *MySQLRepository) withTransaction(
	ctx context.Context,
	initialLock string,
	options *sql.TxOptions,
	fn func(*sql.Tx, func(string) error) error,
) (resultErr error) {
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	heldLocks := make([]string, 0, 2)
	held := make(map[string]struct{})
	releaseLocks := func() error {
		var releaseErr error
		releaseCtx, cancel := context.WithTimeout(context.Background(), newsTransactionReleaseTimeout)
		defer cancel()
		for index := len(heldLocks) - 1; index >= 0; index-- {
			name := heldLocks[index]
			var released sql.NullInt64
			err := conn.QueryRowContext(releaseCtx, "SELECT RELEASE_LOCK(?)", name).Scan(&released)
			if err == nil && (!released.Valid || released.Int64 != 1) {
				err = fmt.Errorf("news storage: advisory lock release not confirmed")
			}
			if err != nil {
				releaseErr = errors.Join(releaseErr, err)
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}
		return releaseErr
	}
	acquireOnConn := func(lockName string) error {
		if _, exists := held[lockName]; exists {
			return nil
		}
		var acquired sql.NullInt64
		if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, ?)", lockName, newsTransactionLockWaitSeconds).Scan(&acquired); err != nil {
			return err
		}
		if !acquired.Valid || acquired.Int64 != 1 {
			return errors.New("news storage: advisory lock unavailable")
		}
		held[lockName] = struct{}{}
		heldLocks = append(heldLocks, lockName)
		return nil
	}

	if initialLock != "" {
		if err := acquireOnConn(initialLock); err != nil {
			return err
		}
	}

	tx, err := conn.BeginTx(ctx, options)
	if err != nil {
		if releaseErr := releaseLocks(); releaseErr != nil {
			return errors.Join(err, releaseErr)
		}
		return err
	}
	acquireInTx := func(lockName string) error {
		if _, exists := held[lockName]; exists {
			return nil
		}
		var acquired sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT GET_LOCK(?, ?)", lockName, newsTransactionLockWaitSeconds).Scan(&acquired); err != nil {
			return err
		}
		if !acquired.Valid || acquired.Int64 != 1 {
			return errors.New("news storage: advisory lock unavailable")
		}
		held[lockName] = struct{}{}
		heldLocks = append(heldLocks, lockName)
		return nil
	}

	if err := fn(tx, acquireInTx); err != nil {
		_ = tx.Rollback()
		resultErr = err
	} else if err := tx.Commit(); err != nil {
		resultErr = err
	}
	if releaseErr := releaseLocks(); releaseErr != nil {
		resultErr = errors.Join(resultErr, releaseErr)
	}
	return resultErr
}

func identityAdvisoryLockName(sourceID string) string {
	sum := sha256.Sum256([]byte(sourceID))
	// MariaDB advisory lock names are limited to 64 characters.
	return "news_identity_" + hex.EncodeToString(sum[:])[:48]
}

func canonicalURLAdvisoryLockName(hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return "news_url_" + hex.EncodeToString(sum[:])[:48]
}

// FindNewsItemByCanonicalURL 先取得跨实例 URL 锁，再按全局唯一 Hash 查询并比较 URL 原文。
func (t *mysqlNewsTransaction) FindNewsItemByCanonicalURL(ctx context.Context, canonicalURL, canonicalURLHash string) (domain.NewsItem, bool, error) {
	if t == nil || t.tx == nil || t.acquire == nil || strings.TrimSpace(canonicalURL) == "" || strings.TrimSpace(canonicalURLHash) == "" {
		return domain.NewsItem{}, false, app.ErrInvalidRequest
	}
	if err := t.acquire(canonicalURLAdvisoryLockName(canonicalURLHash)); err != nil {
		return domain.NewsItem{}, false, err
	}
	item, err := scanNewsItem(t.tx.QueryRowContext(ctx, newsItemSelect+" WHERE canonical_url_hash = ? FOR UPDATE", canonicalURLHash))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NewsItem{}, false, nil
	}
	if err != nil {
		return domain.NewsItem{}, false, err
	}
	if item.CanonicalURL != canonicalURL || item.CanonicalURLHash != canonicalURLHash {
		return domain.NewsItem{}, false, app.ErrCanonicalURLHashCollision
	}
	return item, true, nil
}

func (t *mysqlNewsTransaction) FindNewsItemByID(ctx context.Context, newsID string) (domain.NewsItem, bool, error) {
	if t == nil || t.tx == nil || strings.TrimSpace(newsID) == "" {
		return domain.NewsItem{}, false, app.ErrInvalidRequest
	}
	item, err := scanNewsItem(t.tx.QueryRowContext(ctx, newsItemSelect+" WHERE news_id = ? FOR UPDATE", newsID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NewsItem{}, false, nil
	}
	return item, err == nil, err
}

const newsItemSelect = `SELECT news_id, canonical_url, canonical_url_hash, title, publisher_name,
	publisher_domain, author, published_date, published_at, content_json, content_fingerprint, created_at, updated_at
	FROM news_items`

func scanNewsItem(row rowScanner) (domain.NewsItem, error) {
	var item domain.NewsItem
	var canonicalURL, canonicalURLHash sql.NullString
	var publishedDate, publishedAt sql.NullTime
	var contentJSON []byte
	err := row.Scan(
		&item.ID, &canonicalURL, &canonicalURLHash, &item.Title, &item.PublisherName,
		&item.PublisherDomain, &item.Author, &publishedDate, &publishedAt, &contentJSON,
		&item.ContentFingerprint, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return domain.NewsItem{}, err
	}
	if canonicalURL.Valid {
		item.CanonicalURL = canonicalURL.String
	}
	if canonicalURLHash.Valid {
		item.CanonicalURLHash = canonicalURLHash.String
	}
	if publishedDate.Valid {
		item.PublishedDate = publishedDate.Time.Format("2006-01-02")
	}
	if publishedAt.Valid {
		value := publishedAt.Time.UTC()
		item.PublishedAt = &value
	}
	if err := json.Unmarshal(contentJSON, &item.Content); err != nil {
		return domain.NewsItem{}, err
	}
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return item, nil
}

// FindIdentityCredentials serializes only source-native identity within its source.
func (t *mysqlNewsTransaction) FindIdentityCredentials(ctx context.Context, sourceID string, candidates []domain.IdentityCredential) ([]domain.IdentityCredential, error) {
	if t == nil || t.tx == nil || strings.TrimSpace(sourceID) == "" {
		return nil, app.ErrInvalidRequest
	}
	if len(candidates) == 0 {
		return []domain.IdentityCredential{}, nil
	}
	if t.acquire == nil {
		return nil, app.ErrInvalidRequest
	}
	if err := t.acquire(identityAdvisoryLockName(sourceID)); err != nil {
		return nil, err
	}
	result := make([]domain.IdentityCredential, 0, len(candidates))
	for _, candidate := range candidates {
		var stored domain.IdentityCredential
		err := t.tx.QueryRowContext(ctx, `SELECT source_id, identifier_value, identifier_hash, news_id
			FROM news_identifiers
			WHERE source_id = ? AND identifier_hash = ?
			FOR UPDATE`, sourceID, candidate.Hash,
		).Scan(&stored.SourceID, &stored.Value, &stored.Hash, &stored.NewsID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		result = append(result, stored)
	}
	return result, nil
}

func (t *mysqlNewsTransaction) CreateNewsItem(ctx context.Context, item domain.NewsItem) error {
	if t == nil || t.tx == nil || strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.ContentFingerprint) == "" {
		return app.ErrInvalidRequest
	}
	contentJSON, err := json.Marshal(item.Content)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx, `INSERT INTO news_items
		(news_id, canonical_url, canonical_url_hash, title, publisher_name, publisher_domain,
		 author, published_date, published_at, content_json, content_fingerprint, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, nullableString(item.CanonicalURL), nullableString(item.CanonicalURLHash),
		item.Title, item.PublisherName, item.PublisherDomain, item.Author, nullableString(item.PublishedDate), item.PublishedAt,
		contentJSON, item.ContentFingerprint, item.CreatedAt.UTC(), item.UpdatedAt.UTC(),
	)
	return err
}

func (t *mysqlNewsTransaction) UpdateNewsItem(ctx context.Context, item domain.NewsItem) error {
	if t == nil || t.tx == nil || strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.ContentFingerprint) == "" {
		return app.ErrInvalidRequest
	}
	contentJSON, err := json.Marshal(item.Content)
	if err != nil {
		return err
	}
	result, err := t.tx.ExecContext(ctx, `UPDATE news_items SET
		canonical_url = ?, canonical_url_hash = ?, title = ?, publisher_name = ?,
		publisher_domain = ?, author = ?, published_date = ?, published_at = ?, content_json = ?,
		content_fingerprint = ?, updated_at = ?
		WHERE news_id = ?`,
		nullableString(item.CanonicalURL), nullableString(item.CanonicalURLHash),
		item.Title, item.PublisherName, item.PublisherDomain, item.Author, nullableString(item.PublishedDate), item.PublishedAt,
		contentJSON, item.ContentFingerprint, item.UpdatedAt.UTC(), item.ID,
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf("news storage: update current item %q affected %d rows", item.ID, affected)
	}
	return nil
}

func (t *mysqlNewsTransaction) SaveIdentityCredentials(ctx context.Context, credentials []domain.IdentityCredential) error {
	if t == nil || t.tx == nil {
		return app.ErrInvalidRequest
	}
	for _, credential := range credentials {
		_, observedOffset := credential.ObservedAt.Zone()
		sum := sha256.Sum256([]byte(credential.Value))
		if credential.ObservedAt.IsZero() || observedOffset != 0 ||
			credential.SourceID == "" || credential.Value == "" ||
			credential.Hash != hex.EncodeToString(sum[:]) || credential.NewsID == "" {
			return app.ErrInvalidRequest
		}
		if _, err := t.tx.ExecContext(ctx, `INSERT INTO news_identifiers
			(source_id, identifier_hash, identifier_value, news_id, created_at)
			VALUES (?, ?, ?, ?, ?)`,
			credential.SourceID, credential.Hash, credential.Value, credential.NewsID, credential.ObservedAt.UTC(),
		); err != nil {
			return err
		}
	}
	return nil
}

func (t *mysqlNewsTransaction) AppendObservation(ctx context.Context, observation domain.Observation) (domain.Observation, error) {
	if t == nil || t.tx == nil {
		return domain.Observation{}, app.ErrInvalidRequest
	}
	candidateJSON, err := json.Marshal(observation.Candidate)
	if err != nil {
		return domain.Observation{}, err
	}
	var policyEvaluatedAt any
	if !observation.PolicyEvaluatedAt.IsZero() {
		policyEvaluatedAt = observation.PolicyEvaluatedAt.UTC()
	}
	var newsID any
	if observation.NewsID != "" {
		newsID = observation.NewsID
	}
	_, insertErr := t.tx.ExecContext(ctx, `INSERT INTO news_observations
		(observation_id, idempotency_key, source_id, provider_code, query_dimension, endpoint_id,
		 source_policy_version_id, endpoint_policy_version_id, provider_output_policy_ref, provider_output_policy_version_id,
		 policy_evaluated_at, candidate_json, observed_at, retention_until, payload_purged_at,
		 identity_status, news_id, reason_code)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		observation.ID, observation.IdempotencyKey, observation.SourceID, observation.ProviderCode,
		observation.QueryDimension, observation.EndpointID, observation.SourcePolicyVersionID,
		observation.EndpointPolicyVersionID, observation.ProviderOutputPolicyRef, observation.ProviderOutputPolicyVersionID,
		policyEvaluatedAt, candidateJSON, observation.ObservedAt.UTC(),
		nullableTime(observation.RetentionUntil), nullableTimePointer(observation.PayloadPurgedAt),
		string(observation.IdentityStatus), newsID, observation.ReasonCode,
	)
	if insertErr == nil {
		return observation, nil
	}

	existing, lookupErr := scanObservation(t.tx.QueryRowContext(ctx, observationSelect+" WHERE idempotency_key = ? FOR UPDATE", observation.IdempotencyKey))
	if lookupErr != nil {
		return domain.Observation{}, errors.Join(insertErr, lookupErr)
	}
	if existing.PayloadPurgedAt != nil {
		return domain.Observation{}, app.ErrObservationPayloadPurged
	}
	if !app.SameObservationPayload(existing, observation) {
		return domain.Observation{}, app.ErrObservationIdempotencyConflict
	}
	return existing, nil
}

const observationSelect = `SELECT observation_id, idempotency_key, source_id, provider_code,
	query_dimension, endpoint_id, source_policy_version_id, endpoint_policy_version_id,
	provider_output_policy_ref, provider_output_policy_version_id, policy_evaluated_at, candidate_json, observed_at, retention_until, payload_purged_at,
	identity_status, news_id, reason_code
	FROM news_observations`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanObservation(row rowScanner) (domain.Observation, error) {
	var result domain.Observation
	var policyAt, retentionUntil, payloadPurgedAt sql.NullTime
	var newsID sql.NullString
	var candidateJSON []byte
	var status string
	err := row.Scan(
		&result.ID, &result.IdempotencyKey, &result.SourceID, &result.ProviderCode,
		&result.QueryDimension, &result.EndpointID, &result.SourcePolicyVersionID,
		&result.EndpointPolicyVersionID, &result.ProviderOutputPolicyRef, &result.ProviderOutputPolicyVersionID, &policyAt, &candidateJSON, &result.ObservedAt, &retentionUntil, &payloadPurgedAt,
		&status, &newsID, &result.ReasonCode,
	)
	if err != nil {
		return domain.Observation{}, err
	}
	if err := json.Unmarshal(candidateJSON, &result.Candidate); err != nil {
		return domain.Observation{}, err
	}
	if policyAt.Valid {
		result.PolicyEvaluatedAt = policyAt.Time.UTC()
	}
	if newsID.Valid {
		result.NewsID = newsID.String
	}
	result.IdentityStatus = domain.ObservationStatus(status)
	result.ObservedAt = result.ObservedAt.UTC()
	if retentionUntil.Valid {
		result.RetentionUntil = retentionUntil.Time.UTC()
	}
	if payloadPurgedAt.Valid {
		value := payloadPurgedAt.Time.UTC()
		result.PayloadPurgedAt = &value
		result.Candidate = domain.Candidate{}
	}
	return result, nil
}

func (t *mysqlNewsTransaction) ObservationByID(ctx context.Context, observationID string) (domain.Observation, bool, error) {
	if t == nil || t.tx == nil || strings.TrimSpace(observationID) == "" {
		return domain.Observation{}, false, app.ErrInvalidRequest
	}
	observation, err := scanObservation(t.tx.QueryRowContext(ctx, observationSelect+" WHERE observation_id = ?", observationID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Observation{}, false, nil
	}
	return observation, err == nil, err
}

func (t *mysqlNewsTransaction) LatestNewsItemVersion(ctx context.Context, newsID string) (domain.NewsItemVersion, bool, error) {
	if t == nil || t.tx == nil || strings.TrimSpace(newsID) == "" {
		return domain.NewsItemVersion{}, false, app.ErrInvalidRequest
	}
	var lockedID string
	if err := t.tx.QueryRowContext(ctx, "SELECT news_id FROM news_items WHERE news_id = ? FOR UPDATE", newsID).Scan(&lockedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NewsItemVersion{}, false, nil
		}
		return domain.NewsItemVersion{}, false, err
	}
	version, err := scanVersion(t.tx.QueryRowContext(ctx, versionSelect+" WHERE news_id = ? ORDER BY version_no DESC LIMIT 1 FOR UPDATE", newsID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NewsItemVersion{}, false, nil
	}
	return version, err == nil, err
}

func (t *mysqlNewsTransaction) NewsItemVersionByID(ctx context.Context, versionID string) (domain.NewsItemVersion, bool, error) {
	if t == nil || t.tx == nil || strings.TrimSpace(versionID) == "" {
		return domain.NewsItemVersion{}, false, app.ErrInvalidRequest
	}
	version, err := scanVersion(t.tx.QueryRowContext(ctx, versionSelect+" WHERE version_id = ?", versionID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NewsItemVersion{}, false, nil
	}
	return version, err == nil, err
}

// NewsItemVersionByObservationID 按版本记录中的 ObservationID 精确回查历史版本。
// 同一条新闻可能已经有更新版本，因此幂等重放不能只查询当前最新版本。
func (t *mysqlNewsTransaction) NewsItemVersionByObservationID(ctx context.Context, observationID string) (domain.NewsItemVersion, bool, error) {
	if t == nil || t.tx == nil || strings.TrimSpace(observationID) == "" {
		return domain.NewsItemVersion{}, false, app.ErrInvalidRequest
	}
	version, err := scanVersion(t.tx.QueryRowContext(ctx, versionSelect+" WHERE observation_id = ? LIMIT 1", observationID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NewsItemVersion{}, false, nil
	}
	return version, err == nil, err
}

const versionSelect = `SELECT version_id, news_id, version_no, fingerprint, title,
	publisher_name, publisher_domain, author, published_date, published_at, content_json, observed_at, observation_id
	FROM news_item_versions`

func scanVersion(row rowScanner) (domain.NewsItemVersion, error) {
	var result domain.NewsItemVersion
	var publishedDate, publishedAt sql.NullTime
	var contentJSON []byte
	err := row.Scan(
		&result.ID, &result.NewsID, &result.VersionNo, &result.Fingerprint, &result.Title,
		&result.PublisherName, &result.PublisherDomain, &result.Author,
		&publishedDate, &publishedAt, &contentJSON, &result.ObservedAt, &result.ObservationID,
	)
	if err != nil {
		return domain.NewsItemVersion{}, err
	}
	if publishedDate.Valid {
		result.PublishedDate = publishedDate.Time.Format("2006-01-02")
	}
	if publishedAt.Valid {
		value := publishedAt.Time.UTC()
		result.PublishedAt = &value
	}
	if err := json.Unmarshal(contentJSON, &result.Content); err != nil {
		return domain.NewsItemVersion{}, err
	}
	result.ObservedAt = result.ObservedAt.UTC()
	return result, nil
}

func (t *mysqlNewsTransaction) AppendNewsItemVersion(ctx context.Context, version domain.NewsItemVersion) error {
	if t == nil || t.tx == nil {
		return app.ErrInvalidRequest
	}
	contentJSON, err := json.Marshal(version.Content)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx, `INSERT INTO news_item_versions
		(version_id, news_id, version_no, fingerprint, title, publisher_name, publisher_domain,
		 author, published_date, published_at, content_json, observed_at, observation_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		version.ID, version.NewsID, version.VersionNo, version.Fingerprint, version.Title,
		version.PublisherName, version.PublisherDomain, version.Author, nullableString(version.PublishedDate), version.PublishedAt,
		contentJSON, version.ObservedAt.UTC(), version.ObservationID,
	)
	return err
}

func equalNewsDBTimestamp(left, right time.Time) bool {
	return left.UTC().Truncate(time.Microsecond).Equal(right.UTC().Truncate(time.Microsecond))
}

func nullableStringMatches(stored sql.NullString, request *string) bool {
	if request == nil {
		return !stored.Valid
	}
	return stored.Valid && stored.String == *request
}

func (r *MySQLRepository) ObservationRetentionBacklog(ctx context.Context, now time.Time) (int, *time.Time, error) {
	if r == nil || r.db == nil || ctx == nil || now.IsZero() {
		return 0, nil, app.ErrInvalidRequest
	}
	var count int
	var oldest sql.NullTime
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(retention_until)
		FROM news_observations
		WHERE retention_until IS NOT NULL AND retention_until <= ? AND payload_purged_at IS NULL`, now.UTC()).Scan(&count, &oldest); err != nil {
		return 0, nil, err
	}
	if !oldest.Valid {
		return count, nil, nil
	}
	value := oldest.Time.UTC()
	return count, &value, nil
}

// PurgeExpiredObservationPayloads 清除到期候选载荷并保留 Observation tombstone。
// Scanned 仅统计本事务成功锁定的记录；SKIP LOCKED 跳过的行不计入。
// 被锁定记录必须全部更新成功，否则回滚整批，避免报告部分清理。
func (r *MySQLRepository) PurgeExpiredObservationPayloads(ctx context.Context, now time.Time, limit int) (app.ObservationPayloadPurgeResult, error) {
	if r == nil || r.db == nil || ctx == nil || now.IsZero() || limit < 1 || limit > 1000 {
		return app.ObservationPayloadPurgeResult{}, app.ErrInvalidRequest
	}
	result := app.ObservationPayloadPurgeResult{}
	err := r.withTransaction(ctx, "news_observation_retention", nil, func(tx *sql.Tx, _ func(string) error) error {
		rows, err := tx.QueryContext(ctx, `SELECT observation_id FROM news_observations
			WHERE retention_until IS NOT NULL AND retention_until <= ? AND payload_purged_at IS NULL
			ORDER BY retention_until, observation_id LIMIT ? FOR UPDATE SKIP LOCKED`, now.UTC(), limit)
		if err != nil {
			return err
		}
		ids := make([]string, 0, limit)
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rowsErr := rows.Err()
		closeErr := rows.Close()
		if err := errors.Join(rowsErr, closeErr); err != nil {
			return err
		}
		result.Scanned = len(ids)
		if len(ids) == 0 {
			return nil
		}
		placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
		args := make([]any, 0, len(ids)+1)
		args = append(args, now.UTC())
		for _, id := range ids {
			args = append(args, id)
		}
		updated, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE news_observations
			SET candidate_json = JSON_OBJECT(), payload_purged_at = ?
			WHERE payload_purged_at IS NULL AND observation_id IN (%s)`, placeholders), args...)
		if err != nil {
			return err
		}
		affected, err := updated.RowsAffected()
		if err != nil {
			return err
		}
		if affected != int64(len(ids)) {
			return app.ErrObservationRetentionResultInvalid
		}
		result.Purged = int(affected)
		return nil
	})
	if err != nil {
		return app.ObservationPayloadPurgeResult{}, err
	}
	return result, nil
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UTC()
}

func nullableTimePointer(value *time.Time) any {
	if value == nil || value.IsZero() {
		return nil
	}
	return value.UTC()
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

var requiredNewsSchemaTables = []string{
	"news_items",
	"news_identifiers",
	"news_observations",
	"news_item_versions",
	"news_evidence_snapshots",
	"news_policy_versions",
	"news_current_policy_versions",
}

// Ping verifies the borrowed SQL pool without taking ownership of it.
func (r *MySQLRepository) Ping(ctx context.Context) error {
	if r == nil || r.db == nil || ctx == nil {
		return app.ErrInvalidRequest
	}
	return r.db.PingContext(ctx)
}

// RequiredSchemaTableCount reports the number of News-owned tables checked by MissingSchemaTables.
func (r *MySQLRepository) RequiredSchemaTableCount() int {
	return len(requiredNewsSchemaTables)
}

// MissingSchemaTables returns only the names of News-owned tables that are absent.
// It is read-only and does not attempt to apply migrations.
func (r *MySQLRepository) MissingSchemaTables(ctx context.Context) ([]string, error) {
	if r == nil || r.db == nil || ctx == nil {
		return nil, app.ErrInvalidRequest
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(requiredNewsSchemaTables)), ",")
	args := make([]any, 0, len(requiredNewsSchemaTables))
	for _, table := range requiredNewsSchemaTables {
		args = append(args, table)
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(
		"SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name IN (%s)",
		placeholders,
	), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	present := make(map[string]struct{}, len(requiredNewsSchemaTables))
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, err
		}
		present[table] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	missing := make([]string, 0)
	for _, table := range requiredNewsSchemaTables {
		if _, ok := present[table]; !ok {
			missing = append(missing, table)
		}
	}
	return missing, nil
}
