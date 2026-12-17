package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

var _ app.EvidenceAtomicContentRepository = (*MySQLRepository)(nil)

// GetEvidenceContentWithCurrentAuthorization 在同一 InnoDB 事务中锁定当前策略指针，
// 重新读取并校验 Observation，再执行授权回调和精确正文读取。事务提交成功后才返回正文。
func (r *MySQLRepository) GetEvidenceContentWithCurrentAuthorization(
	ctx context.Context,
	observation domain.Observation,
	purposeCode string,
	contentLevel domain.AuthorizationContentLevel,
	version domain.NewsItemVersion,
	systemAsOf time.Time,
	authorize func(context.Context, domain.CurrentAuthorizationPolicySet, domain.Observation) error,
	expectedAvailableAt ...*time.Time,
) (domain.ContentLayers, domain.Observation, error) {
	if r == nil || r.db == nil || ctx == nil || authorize == nil ||
		observation.ID == "" || purposeCode == "" || contentLevel == "" ||
		systemAsOf.IsZero() || !isEvidenceUTC(systemAsOf) || systemAsOf.After(time.Now().UTC()) {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrInvalidEvidenceQuery
	}
	if err := ctx.Err(); err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	// 按 Observation 中的策略版本锁定当前指针行；发布/撤销事务必须等待本次读取提交。
	loaded, err := loadCurrentNewsPolicyVersions(ctx, tx, observation, true)
	if err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	current, err := buildCurrentNewsAuthorizationPolicySet(observation, purposeCode, contentLevel, loaded, time.Now().UTC())
	if err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}

	// 元数据定位发生在事务外；这里重新读取 Observation 与 Version，防止并发策略轨迹
	// 修改、载荷清理或版本变更在预检之后、正文读取之前形成 TOCTOU。
	if len(expectedAvailableAt) > 1 {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrInvalidEvidenceQuery
	}
	asOf := systemAsOf.UTC()
	// 在事务内重读同一版本及来源业务可用时间；observed_at 仅核对审计值，不与截止点比较。
	record, err := scanEvidencePITRecord(tx.QueryRowContext(ctx, evidencePITSelect+` WHERE
		v.news_id = ? AND v.version_id = ? FOR UPDATE`,
		asOf, version.NewsID, version.ID,
	))
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, app.ErrEvidencePITNotFound) {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrEvidencePITNotFound
	}
	if err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	// 正文读取必须再次确认该版本的来源业务可用时间不晚于研究截止点。
	// 仅完成元数据定位或授权，不代表正文版本已满足历史 PIT。
	if record.AvailableAt == nil || record.AvailableAt.After(asOf) {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrEvidencePITNotFound
	}
	if len(expectedAvailableAt) == 1 && !sameAvailabilityTime(record.AvailableAt, expectedAvailableAt[0]) {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrInvalidEvidenceQuery
	}
	currentObservation := record.Observation
	currentVersion := record.Version
	if currentObservation.ID != observation.ID || currentObservation.NewsID != observation.NewsID ||
		!currentObservation.ObservedAt.Equal(observation.ObservedAt) ||
		currentVersion.ID != version.ID || currentVersion.NewsID != version.NewsID ||
		currentVersion.VersionNo != version.VersionNo ||
		currentVersion.ObservationID != version.ObservationID ||
		currentVersion.Fingerprint != version.Fingerprint ||
		!currentVersion.ObservedAt.Equal(version.ObservedAt) {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrInvalidEvidenceQuery
	}

	if err := authorize(ctx, current, currentObservation); err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}

	var payload []byte
	var storedFingerprint, storedObservationID string
	var versionObservedAt, observationObservedAt time.Time
	err = tx.QueryRowContext(ctx, `SELECT v.content_json, v.fingerprint, v.observation_id,
		v.observed_at, o.observed_at
		FROM news_item_versions v
		INNER JOIN news_observations o
			ON o.observation_id = v.observation_id AND o.news_id = v.news_id
		WHERE v.news_id = ? AND v.version_id = ?`,
		currentVersion.NewsID, currentVersion.ID,
	).Scan(&payload, &storedFingerprint, &storedObservationID, &versionObservedAt, &observationObservedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrEvidencePITNotFound
	}
	if err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	if storedFingerprint != currentVersion.Fingerprint || storedObservationID != currentObservation.ID ||
		!versionObservedAt.UTC().Equal(currentVersion.ObservedAt.UTC()) ||
		!observationObservedAt.UTC().Equal(currentObservation.ObservedAt.UTC()) {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrInvalidEvidenceQuery
	}
	var content domain.ContentLayers
	if len(payload) == 0 || json.Unmarshal(payload, &content) != nil {
		return domain.ContentLayers{}, domain.Observation{}, app.ErrInvalidEvidenceQuery
	}
	if err := ctx.Err(); err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ContentLayers{}, domain.Observation{}, err
	}
	committed = true
	return content, currentObservation, nil
}

func sameAvailabilityTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right) && left.Nanosecond() == 0 && right.Nanosecond() == 0
}
