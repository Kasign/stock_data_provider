package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gowebpki/jcs"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

// ErrLimitPoolFactsSnapshotConflict 表示同一定位引用的内容不一致或不可规范化。
var ErrLimitPoolFactsSnapshotConflict = errors.New("limit-pool facts snapshot conflict")

// SaveLimitPoolFactsSnapshot 写入不可变涨跌停事实快照，并读回校验指纹与规范字节。
// 它与其它数据类共用同一张快照表，由 payload_kind 分流。
func (s *Store) SaveLimitPoolFactsSnapshot(ctx context.Context, snapshot app.LimitPoolFactsSnapshot) error {
	if s == nil || s.db == nil {
		return errors.New("MariaDB limit-pool facts snapshot storage disabled")
	}
	if ctx == nil {
		return errors.New("limit-pool facts snapshot context is required")
	}
	manifestJSON, payloadJSON, err := canonicalLimitPoolFactsSnapshotJSON(snapshot)
	if err != nil {
		return err
	}
	manifest := snapshot.Manifest
	_, err = s.db.ExecContext(ctx, `INSERT INTO market_data_daily_bars_close_series_snapshots
(snapshot_ref, payload_kind, manifest_fingerprint, payload_fingerprint, manifest_schema_version, payload_schema_version, manifest_json, payload_json, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE snapshot_ref=VALUES(snapshot_ref)`,
		manifest.SnapshotRef, app.LimitPoolFactsPayloadKind,
		manifest.ManifestFingerprint, snapshot.PayloadFingerprint,
		manifest.SchemaVersion, snapshot.Payload.SchemaVersion, string(manifestJSON), string(payloadJSON))
	if err != nil {
		return fmt.Errorf("persist immutable limit-pool facts snapshot: %w", err)
	}
	stored, err := s.GetLimitPoolFactsSnapshot(ctx, manifest.SnapshotRef)
	if err != nil {
		return fmt.Errorf("verify persisted limit-pool facts snapshot: %w", err)
	}
	storedManifestJSON, storedPayloadJSON, err := canonicalLimitPoolFactsSnapshotJSON(stored)
	if err != nil {
		return fmt.Errorf("verify stored limit-pool facts snapshot: %w", err)
	}
	if stored.Manifest.ManifestFingerprint != manifest.ManifestFingerprint ||
		stored.PayloadFingerprint != snapshot.PayloadFingerprint ||
		!bytes.Equal(storedManifestJSON, manifestJSON) ||
		!bytes.Equal(storedPayloadJSON, payloadJSON) {
		return fmt.Errorf("%w: %s", ErrLimitPoolFactsSnapshotConflict, manifest.SnapshotRef)
	}
	return nil
}

// GetLimitPoolFactsSnapshot 只按精确 SnapshotRef 与 limit_pool kind 读取，
// 读回后重新校验 Manifest、Payload 与组合指纹。
func (s *Store) GetLimitPoolFactsSnapshot(ctx context.Context, snapshotRef string) (app.LimitPoolFactsSnapshot, error) {
	if s == nil || s.db == nil {
		return app.LimitPoolFactsSnapshot{}, errors.New("MariaDB limit-pool facts snapshot storage disabled")
	}
	if ctx == nil {
		return app.LimitPoolFactsSnapshot{}, errors.New("limit-pool facts snapshot context is required")
	}
	if _, err := parseDataSnapshotRef(snapshotRef); err != nil {
		return app.LimitPoolFactsSnapshot{}, err
	}
	var (
		manifestFingerprint string
		payloadFingerprint  string
		manifestVersion     string
		payloadVersion      string
		manifestJSON        []byte
		payloadJSON         []byte
	)
	err := s.db.QueryRowContext(ctx, `SELECT manifest_fingerprint, payload_fingerprint,
manifest_schema_version, payload_schema_version, manifest_json, payload_json
FROM market_data_daily_bars_close_series_snapshots WHERE snapshot_ref=? AND payload_kind=?`,
		snapshotRef, app.LimitPoolFactsPayloadKind).Scan(
		&manifestFingerprint, &payloadFingerprint, &manifestVersion, &payloadVersion, &manifestJSON, &payloadJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("%w: %s", snapshotport.ErrLimitPoolFactsSnapshotNotFound, snapshotRef)
	}
	if err != nil {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("read immutable limit-pool facts snapshot: %w", err)
	}
	var snapshot app.LimitPoolFactsSnapshot
	if err := json.Unmarshal(manifestJSON, &snapshot.Manifest); err != nil {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("decode stored limit-pool facts manifest: %w", err)
	}
	if err := json.Unmarshal(payloadJSON, &snapshot.Payload); err != nil {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("decode stored limit-pool facts payload: %w", err)
	}
	snapshot.PayloadFingerprint = payloadFingerprint
	if snapshot.Manifest.SnapshotRef != snapshotRef ||
		snapshot.Manifest.ManifestFingerprint != manifestFingerprint ||
		snapshot.Manifest.SchemaVersion != manifestVersion ||
		snapshot.Payload.SchemaVersion != payloadVersion {
		return app.LimitPoolFactsSnapshot{}, errors.New("stored limit-pool facts snapshot metadata does not match its JSON content")
	}
	if err := snapshot.Verify(); err != nil {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("stored limit-pool facts snapshot verification failed: %w", err)
	}
	canonicalManifest, canonicalPayload, err := canonicalLimitPoolFactsSnapshotJSON(snapshot)
	if err != nil {
		return app.LimitPoolFactsSnapshot{}, err
	}
	if !bytes.Equal(canonicalManifest, manifestJSON) || !bytes.Equal(canonicalPayload, payloadJSON) {
		return app.LimitPoolFactsSnapshot{}, errors.New("stored limit-pool facts snapshot JSON is not canonical")
	}
	return snapshot, nil
}

// GetReusableLimitPoolFactsSnapshot 按精确证券、交易日和用途复用历史事实。
// 同一业务定位存在不同事实内容时，因来源没有修订可用时间，必须返回冲突而不是按 created_at 猜版本。
func (s *Store) GetReusableLimitPoolFactsSnapshotAtOrBefore(
	ctx context.Context, symbol, tradeDate, purpose string, asOf time.Time,
) (app.LimitPoolFactsSnapshot, error) {
	if s == nil || s.db == nil {
		return app.LimitPoolFactsSnapshot{}, errors.New("MariaDB limit-pool facts snapshot storage disabled")
	}
	if ctx == nil {
		return app.LimitPoolFactsSnapshot{}, errors.New("limit-pool facts snapshot context is required")
	}
	if strings.TrimSpace(symbol) == "" || strings.TrimSpace(tradeDate) == "" || strings.TrimSpace(purpose) == "" {
		return app.LimitPoolFactsSnapshot{}, errors.New("limit-pool facts reuse requires canonical symbol, trade_date and purpose")
	}
	if !asOf.IsZero() {
		_, offset := asOf.Zone()
		if offset != 0 {
			return app.LimitPoolFactsSnapshot{}, errors.New("limit-pool facts reuse requires a UTC research cutoff")
		}
		asOf = asOf.UTC()
	}

	rows, err := s.db.QueryContext(ctx, `SELECT snapshot_ref
FROM market_data_daily_bars_close_series_snapshots
WHERE payload_kind=?
  AND JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.symbol'))=?
  AND JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.trade_date'))=?
  AND JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.purpose_code'))=?
ORDER BY snapshot_ref ASC`,
		app.LimitPoolFactsPayloadKind, symbol, tradeDate, purpose,
	)
	if err != nil {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("query limit-pool facts snapshots: %w", err)
	}
	var snapshotRefs []string
	for rows.Next() {
		var snapshotRef string
		if err := rows.Scan(&snapshotRef); err != nil {
			_ = rows.Close()
			return app.LimitPoolFactsSnapshot{}, fmt.Errorf("scan limit-pool facts snapshot ref: %w", err)
		}
		snapshotRefs = append(snapshotRefs, snapshotRef)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("iterate limit-pool facts snapshots: %w", err)
	}
	if err := rows.Close(); err != nil {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("close limit-pool facts snapshot rows: %w", err)
	}
	if len(snapshotRefs) == 0 {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("%w: %s/%s/%s",
			snapshotport.ErrLimitPoolFactsSnapshotNotFound, symbol, tradeDate, purpose)
	}

	var selected app.LimitPoolFactsSnapshot
	var selectedFingerprint string
	var selectedSources []byte
	var selectedAvailableAt time.Time
	selectedQuality := -1
	found := false
	for _, snapshotRef := range snapshotRefs {
		candidate, err := s.GetLimitPoolFactsSnapshot(ctx, snapshotRef)
		if err != nil {
			return app.LimitPoolFactsSnapshot{}, err
		}
		if candidate.Manifest.Symbol != symbol || candidate.Manifest.TradeDate != tradeDate ||
			candidate.Manifest.PurposeCode != purpose {
			return app.LimitPoolFactsSnapshot{}, errors.New("stored limit-pool facts binding does not match its lookup key")
		}
		// ObservedAt 由来源数据就绪时间构成，是业务可用时间；本地 FetchedAt、
		// SystemObservedAt 和 Manifest.SystemAsOf 只作审计，不能替代它。
		availableAt := candidate.Payload.ObservedAt.UTC()
		if !asOf.IsZero() && availableAt.After(asOf) {
			continue
		}
		fingerprint, err := limitPoolFactsBusinessFingerprint(candidate)
		if err != nil {
			return app.LimitPoolFactsSnapshot{}, err
		}
		sources, err := json.Marshal(candidate.Manifest.Sources)
		if err != nil {
			return app.LimitPoolFactsSnapshot{}, fmt.Errorf("encode limit-pool facts source identity: %w", err)
		}
		quality := limitPoolFactsQualityRank(candidate.Payload.QualityStatus)
		if !found {
			selected = candidate
			selectedFingerprint = fingerprint
			selectedSources = sources
			selectedAvailableAt = availableAt
			selectedQuality = quality
			found = true
			continue
		}
		if !bytes.Equal(sources, selectedSources) {
			return app.LimitPoolFactsSnapshot{}, fmt.Errorf("%w: %s/%s/%s has multiple source identities",
				ErrLimitPoolFactsSnapshotConflict, symbol, tradeDate, purpose)
		}
		if availableAt.After(selectedAvailableAt) {
			selected = candidate
			selectedFingerprint = fingerprint
			selectedAvailableAt = availableAt
			selectedQuality = quality
			continue
		}
		if availableAt.Before(selectedAvailableAt) {
			continue
		}
		if fingerprint != selectedFingerprint {
			return app.LimitPoolFactsSnapshot{}, fmt.Errorf("%w: %s/%s/%s has conflicting contents at the same source data-ready time",
				ErrLimitPoolFactsSnapshotConflict, symbol, tradeDate, purpose)
		}
		if quality > selectedQuality ||
			(quality == selectedQuality && candidate.Manifest.SnapshotRef < selected.Manifest.SnapshotRef) {
			selected = candidate
			selectedQuality = quality
		}
	}
	if !found {
		return app.LimitPoolFactsSnapshot{}, fmt.Errorf("%w: no source data-ready revision for %s/%s/%s at or before %s",
			snapshotport.ErrLimitPoolFactsSnapshotNotFound, symbol, tradeDate, purpose, asOf.Format(time.RFC3339Nano))
	}
	return selected, nil
}

// limitPoolFactsBusinessFingerprint 忽略来源身份、质量和观察/采集时刻，只比较同一来源时刻的业务事实内容。
func limitPoolFactsBusinessFingerprint(snapshot app.LimitPoolFactsSnapshot) (string, error) {
	payload := snapshot.Payload
	payload.Source = ""
	payload.QualityStatus = ""
	payload.ObservedAt = time.Unix(0, 0).UTC()
	payload.SystemObservedAt = payload.ObservedAt
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode limit-pool facts business content: %w", err)
	}
	return string(encoded), nil
}

func limitPoolFactsQualityRank(status app.QualityStatus) int {
	switch status {
	case app.QualityValid:
		return 2
	case app.QualityDegraded:
		return 1
	default:
		return 0
	}
}

func canonicalLimitPoolFactsSnapshotJSON(snapshot app.LimitPoolFactsSnapshot) ([]byte, []byte, error) {
	if err := snapshot.Verify(); err != nil {
		return nil, nil, fmt.Errorf("limit-pool facts snapshot is invalid: %w", err)
	}
	manifest, err := json.Marshal(snapshot.Manifest)
	if err != nil {
		return nil, nil, fmt.Errorf("encode limit-pool facts manifest: %w", err)
	}
	canonicalManifest, err := jcs.Transform(manifest)
	if err != nil {
		return nil, nil, fmt.Errorf("canonicalize limit-pool facts manifest: %w", err)
	}
	payload, err := json.Marshal(snapshot.Payload)
	if err != nil {
		return nil, nil, fmt.Errorf("encode limit-pool facts payload: %w", err)
	}
	canonicalPayload, err := jcs.Transform(payload)
	if err != nil {
		return nil, nil, fmt.Errorf("canonicalize limit-pool facts payload: %w", err)
	}
	return canonicalManifest, canonicalPayload, nil
}
