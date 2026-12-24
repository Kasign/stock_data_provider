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

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
	"github.com/gowebpki/jcs"
)

var (
	ErrOrderBookFactsSnapshotNotFound = snapshotport.ErrOrderBookFactsSnapshotNotFound
	ErrOrderBookFactsSnapshotConflict = errors.New("market-data order-book facts snapshot content conflict")
)

var _ snapshotport.OrderBookFactsSnapshotRepository = (*Store)(nil)

// SaveOrderBookFactsSnapshot 与前两类快照共用不可变存储表，通过 payload_kind 分流。
// 重复写入必须幂等；已存在记录内容不一致时必须冲突，不能覆盖。
func (s *Store) SaveOrderBookFactsSnapshot(ctx context.Context, snapshot app.OrderBookFactsSnapshot) error {
	if s == nil || s.db == nil {
		return errors.New("MariaDB order-book facts snapshot storage disabled")
	}
	if ctx == nil {
		return errors.New("order-book facts snapshot context is required")
	}
	manifestJSON, payloadJSON, err := canonicalOrderBookFactsSnapshotJSON(snapshot)
	if err != nil {
		return err
	}
	manifest := snapshot.Manifest
	_, err = s.db.ExecContext(ctx, `INSERT INTO market_data_daily_bars_close_series_snapshots
(snapshot_ref, payload_kind, manifest_fingerprint, payload_fingerprint, manifest_schema_version, payload_schema_version, manifest_json, payload_json, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE snapshot_ref=VALUES(snapshot_ref)`,
		manifest.SnapshotRef, app.OrderBookFactsPayloadKind,
		manifest.ManifestFingerprint, snapshot.PayloadFingerprint,
		manifest.SchemaVersion, snapshot.Payload.SchemaVersion, string(manifestJSON), string(payloadJSON))
	if err != nil {
		return fmt.Errorf("persist immutable order-book facts snapshot: %w", err)
	}
	stored, err := s.GetOrderBookFactsSnapshot(ctx, manifest.SnapshotRef)
	if err != nil {
		return fmt.Errorf("verify persisted order-book facts snapshot: %w", err)
	}
	storedManifestJSON, storedPayloadJSON, err := canonicalOrderBookFactsSnapshotJSON(stored)
	if err != nil {
		return fmt.Errorf("verify stored order-book facts snapshot: %w", err)
	}
	if stored.Manifest.ManifestFingerprint != manifest.ManifestFingerprint ||
		stored.PayloadFingerprint != snapshot.PayloadFingerprint ||
		!bytes.Equal(storedManifestJSON, manifestJSON) ||
		!bytes.Equal(storedPayloadJSON, payloadJSON) {
		return fmt.Errorf("%w: %s", ErrOrderBookFactsSnapshotConflict, manifest.SnapshotRef)
	}
	return nil
}

// GetOrderBookFactsSnapshot 只按精确 SnapshotRef 与 order_book kind 读取，
// 读回后重新校验 Manifest、Payload 与组合指纹。
func (s *Store) GetOrderBookFactsSnapshot(ctx context.Context, snapshotRef string) (app.OrderBookFactsSnapshot, error) {
	if s == nil || s.db == nil {
		return app.OrderBookFactsSnapshot{}, errors.New("MariaDB order-book facts snapshot storage disabled")
	}
	if ctx == nil {
		return app.OrderBookFactsSnapshot{}, errors.New("order-book facts snapshot context is required")
	}
	if _, err := parseDataSnapshotRef(snapshotRef); err != nil {
		return app.OrderBookFactsSnapshot{}, err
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
		snapshotRef, app.OrderBookFactsPayloadKind).Scan(
		&manifestFingerprint, &payloadFingerprint, &manifestVersion, &payloadVersion, &manifestJSON, &payloadJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("%w: %s", ErrOrderBookFactsSnapshotNotFound, snapshotRef)
	}
	if err != nil {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("read immutable order-book facts snapshot: %w", err)
	}
	var snapshot app.OrderBookFactsSnapshot
	if err := json.Unmarshal(manifestJSON, &snapshot.Manifest); err != nil {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("decode stored order-book facts manifest: %w", err)
	}
	if err := json.Unmarshal(payloadJSON, &snapshot.Payload); err != nil {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("decode stored order-book facts payload: %w", err)
	}
	snapshot.PayloadFingerprint = payloadFingerprint
	if snapshot.Manifest.SnapshotRef != snapshotRef ||
		snapshot.Manifest.ManifestFingerprint != manifestFingerprint ||
		snapshot.Manifest.SchemaVersion != manifestVersion ||
		snapshot.Payload.SchemaVersion != payloadVersion {
		return app.OrderBookFactsSnapshot{}, errors.New("stored order-book facts snapshot metadata does not match its JSON content")
	}
	if err := snapshot.Verify(); err != nil {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("stored order-book facts snapshot verification failed: %w", err)
	}
	canonicalManifest, canonicalPayload, err := canonicalOrderBookFactsSnapshotJSON(snapshot)
	if err != nil {
		return app.OrderBookFactsSnapshot{}, err
	}
	if !bytes.Equal(canonicalManifest, manifestJSON) || !bytes.Equal(canonicalPayload, payloadJSON) {
		return app.OrderBookFactsSnapshot{}, errors.New("stored order-book facts snapshot JSON is not canonical")
	}
	return snapshot, nil
}

// GetOrderBookFactsSnapshotForSystemAsOf 只按精确的证券、用途与评估截止时刻复用
// 已持久化的盘口事实。它不使用时间范围或“最新一条”近似匹配，避免把旧盘口伪装成
// 当前 system_as_of 的可用事实；读回后仍走 GetOrderBookFactsSnapshot 的完整校验。
func (s *Store) GetOrderBookFactsSnapshotForSystemAsOf(
	ctx context.Context, symbol, purpose string, systemAsOf time.Time,
) (app.OrderBookFactsSnapshot, error) {
	if s == nil || s.db == nil {
		return app.OrderBookFactsSnapshot{}, errors.New("MariaDB order-book facts snapshot storage disabled")
	}
	if ctx == nil {
		return app.OrderBookFactsSnapshot{}, errors.New("order-book facts snapshot context is required")
	}
	if strings.TrimSpace(symbol) == "" || strings.TrimSpace(purpose) == "" || systemAsOf.IsZero() {
		return app.OrderBookFactsSnapshot{}, errors.New("order-book facts reuse requires canonical symbol, purpose and UTC system_as_of")
	}
	if _, offset := systemAsOf.Zone(); offset != 0 {
		return app.OrderBookFactsSnapshot{}, errors.New("order-book facts reuse requires a zero-offset system_as_of")
	}
	systemAsOf = systemAsOf.UTC()
	var snapshotRef string
	err := s.db.QueryRowContext(ctx, `SELECT snapshot_ref
FROM market_data_daily_bars_close_series_snapshots
WHERE payload_kind=?
  AND JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.symbol'))=?
  AND JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.purpose_code'))=?
  AND JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.system_as_of'))=?
ORDER BY created_at DESC LIMIT 1`,
		app.OrderBookFactsPayloadKind, symbol, purpose, systemAsOf.Format(time.RFC3339Nano),
	).Scan(&snapshotRef)
	if errors.Is(err, sql.ErrNoRows) {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("%w: %s/%s/%s",
			ErrOrderBookFactsSnapshotNotFound, symbol, purpose, systemAsOf.Format(time.RFC3339Nano))
	}
	if err != nil {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("query reusable order-book facts snapshot: %w", err)
	}
	return s.GetOrderBookFactsSnapshot(ctx, snapshotRef)
}

// GetLatestOrderBookFactsSnapshotAtOrBefore 取同一证券、用途下，
// 来源 observed_at 不晚于研究 cutoff 的最新盘口事实快照。
//
// observed_at 是来源业务时刻；manifest.system_as_of 是快照生成时使用的评估时刻，
// 不能用后者过滤事后补采的历史事实。时间字符串在 Go 侧解析比较，避免 SQL 字符串排序错误。
func (s *Store) GetLatestOrderBookFactsSnapshotAtOrBefore(
	ctx context.Context, symbol, purpose string, asOf time.Time,
) (app.OrderBookFactsSnapshot, error) {
	if s == nil || s.db == nil {
		return app.OrderBookFactsSnapshot{}, errors.New("MariaDB order-book facts snapshot storage disabled")
	}
	if ctx == nil {
		return app.OrderBookFactsSnapshot{}, errors.New("order-book facts snapshot context is required")
	}
	if strings.TrimSpace(symbol) == "" || strings.TrimSpace(purpose) == "" || asOf.IsZero() {
		return app.OrderBookFactsSnapshot{}, errors.New("order-book facts reuse requires canonical symbol, purpose and UTC as-of instant")
	}
	if _, offset := asOf.Zone(); offset != 0 {
		return app.OrderBookFactsSnapshot{}, errors.New("order-book facts reuse requires a zero-offset as-of instant")
	}
	asOf = asOf.UTC()
	rows, err := s.db.QueryContext(ctx, `SELECT snapshot_ref, JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.observed_at'))
FROM market_data_daily_bars_close_series_snapshots
WHERE payload_kind=?
  AND JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.symbol'))=?
  AND JSON_UNQUOTE(JSON_EXTRACT(manifest_json, '$.purpose_code'))=?
ORDER BY snapshot_ref ASC`,
		app.OrderBookFactsPayloadKind, symbol, purpose,
	)
	if err != nil {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("query reusable order-book facts snapshot: %w", err)
	}
	defer rows.Close()

	var bestAsOf time.Time
	var bestRefs []string
	for rows.Next() {
		var snapshotRef, rawAsOf string
		if err := rows.Scan(&snapshotRef, &rawAsOf); err != nil {
			return app.OrderBookFactsSnapshot{}, fmt.Errorf("scan reusable order-book facts snapshot: %w", err)
		}
		candidate, parseErr := time.Parse(time.RFC3339Nano, rawAsOf)
		if parseErr != nil {
			return app.OrderBookFactsSnapshot{}, fmt.Errorf("reusable order-book facts snapshot %s has a non-canonical observed_at %q", snapshotRef, rawAsOf)
		}
		if candidate.After(asOf) {
			continue
		}
		if len(bestRefs) == 0 || candidate.After(bestAsOf) {
			bestAsOf = candidate
			bestRefs = []string{snapshotRef}
		} else if candidate.Equal(bestAsOf) {
			bestRefs = append(bestRefs, snapshotRef)
		}
	}
	if err := rows.Err(); err != nil {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("iterate reusable order-book facts snapshots: %w", err)
	}
	if err := rows.Close(); err != nil {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("close reusable order-book facts snapshot rows: %w", err)
	}
	if len(bestRefs) == 0 {
		return app.OrderBookFactsSnapshot{}, fmt.Errorf("%w: %s/%s/%s",
			snapshotport.ErrOrderBookFactsSnapshotNotFound, symbol, purpose, asOf.Format(time.RFC3339Nano))
	}

	var selected app.OrderBookFactsSnapshot
	var selectedPayload, selectedSources []byte
	for index, snapshotRef := range bestRefs {
		candidate, err := s.GetOrderBookFactsSnapshot(ctx, snapshotRef)
		if err != nil {
			return app.OrderBookFactsSnapshot{}, err
		}
		payload := candidate.Payload
		// SystemObservedAt 是采集审计时间；相同来源观察时刻的业务内容比较不应受其影响。
		payload.SystemObservedAt = time.Time{}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			return app.OrderBookFactsSnapshot{}, fmt.Errorf("encode order-book facts business payload: %w", err)
		}
		sourcesJSON, err := json.Marshal(candidate.Manifest.Sources)
		if err != nil {
			return app.OrderBookFactsSnapshot{}, fmt.Errorf("encode order-book facts source identity: %w", err)
		}
		if index == 0 {
			selected, selectedPayload, selectedSources = candidate, payloadJSON, sourcesJSON
			continue
		}
		if !bytes.Equal(payloadJSON, selectedPayload) || !bytes.Equal(sourcesJSON, selectedSources) {
			return app.OrderBookFactsSnapshot{}, fmt.Errorf("%w: %s/%s/%s has conflicting facts at %s",
				ErrOrderBookFactsSnapshotConflict, symbol, purpose, asOf.Format(time.RFC3339Nano), bestAsOf.Format(time.RFC3339Nano))
		}
	}
	return selected, nil
}

func canonicalOrderBookFactsSnapshotJSON(snapshot app.OrderBookFactsSnapshot) ([]byte, []byte, error) {
	if err := snapshot.Verify(); err != nil {
		return nil, nil, fmt.Errorf("order-book facts snapshot is invalid: %w", err)
	}
	manifest, err := json.Marshal(snapshot.Manifest)
	if err != nil {
		return nil, nil, fmt.Errorf("encode order-book facts manifest: %w", err)
	}
	canonicalManifest, err := jcs.Transform(manifest)
	if err != nil {
		return nil, nil, fmt.Errorf("canonicalize order-book facts manifest: %w", err)
	}
	payload, err := json.Marshal(snapshot.Payload)
	if err != nil {
		return nil, nil, fmt.Errorf("encode order-book facts payload: %w", err)
	}
	canonicalPayload, err := jcs.Transform(payload)
	if err != nil {
		return nil, nil, fmt.Errorf("canonicalize order-book facts payload: %w", err)
	}
	return canonicalManifest, canonicalPayload, nil
}
