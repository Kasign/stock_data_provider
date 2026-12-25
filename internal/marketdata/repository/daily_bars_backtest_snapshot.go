package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"github.com/gowebpki/jcs"
)

var (
	ErrDailyBarsBacktestSnapshotNotFound = errors.New("market-data daily-bars backtest snapshot not found")
	ErrDailyBarsBacktestSnapshotConflict = errors.New("market-data daily-bars backtest snapshot content conflict")
)

// SaveDailyBarsBacktestSnapshot 复用 Data 现有不可变快照表，按 payload_kind 隔离完整日线输入。
func (s *Store) SaveDailyBarsBacktestSnapshot(ctx context.Context, snapshot app.DailyBarsBacktestSnapshot) error {
	if s == nil || s.db == nil || ctx == nil {
		return errors.New("daily-bars backtest snapshot storage unavailable")
	}
	if err := snapshot.Verify(); err != nil {
		return fmt.Errorf("invalid daily-bars backtest snapshot: %w", err)
	}
	manifestJSON, err := json.Marshal(snapshot.Manifest)
	if err != nil {
		return err
	}
	payloadJSON, err := json.Marshal(snapshot.Payload)
	if err != nil {
		return err
	}
	manifestJSON, err = jcs.Transform(manifestJSON)
	if err != nil {
		return err
	}
	payloadJSON, err = jcs.Transform(payloadJSON)
	if err != nil {
		return err
	}
	m := snapshot.Manifest
	_, err = s.db.ExecContext(ctx, `INSERT INTO market_data_daily_bars_close_series_snapshots
(snapshot_ref,payload_kind,manifest_fingerprint,payload_fingerprint,manifest_schema_version,payload_schema_version,manifest_json,payload_json,created_at)
VALUES(?,?,?,?,?,?,?,?,UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE snapshot_ref=VALUES(snapshot_ref)`,
		m.SnapshotRef, app.DailyBarsBacktestPayloadKind, m.ManifestFingerprint, snapshot.PayloadFingerprint,
		m.SchemaVersion, snapshot.Payload.SchemaVersion, string(manifestJSON), string(payloadJSON))
	if err != nil {
		return fmt.Errorf("persist daily-bars backtest snapshot: %w", err)
	}
	stored, err := s.GetDailyBarsBacktestSnapshot(ctx, m.SnapshotRef)
	if err != nil {
		return err
	}
	storedManifest, storedPayload, err := canonicalDailyBarsBacktestJSON(stored)
	if err != nil {
		return err
	}
	if stored.Manifest.ManifestFingerprint != m.ManifestFingerprint || stored.PayloadFingerprint != snapshot.PayloadFingerprint ||
		!bytes.Equal(storedManifest, manifestJSON) || !bytes.Equal(storedPayload, payloadJSON) {
		return fmt.Errorf("%w: %s", ErrDailyBarsBacktestSnapshotConflict, m.SnapshotRef)
	}
	return nil
}

// GetDailyBarsBacktestSnapshot 只按精确引用和 payload_kind 读取，并重新验证全部指纹。
func (s *Store) GetDailyBarsBacktestSnapshot(ctx context.Context, ref string) (app.DailyBarsBacktestSnapshot, error) {
	if s == nil || s.db == nil || ctx == nil {
		return app.DailyBarsBacktestSnapshot{}, errors.New("daily-bars backtest snapshot storage unavailable")
	}
	if _, err := parseDataSnapshotRef(ref); err != nil {
		return app.DailyBarsBacktestSnapshot{}, err
	}
	var mf, pf, mv, pv string
	var mj, pj []byte
	err := s.db.QueryRowContext(ctx, `SELECT manifest_fingerprint,payload_fingerprint,manifest_schema_version,payload_schema_version,manifest_json,payload_json
FROM market_data_daily_bars_close_series_snapshots WHERE snapshot_ref=? AND payload_kind=?`, ref, app.DailyBarsBacktestPayloadKind).
		Scan(&mf, &pf, &mv, &pv, &mj, &pj)
	if errors.Is(err, sql.ErrNoRows) {
		return app.DailyBarsBacktestSnapshot{}, fmt.Errorf("%w: %s", ErrDailyBarsBacktestSnapshotNotFound, ref)
	}
	if err != nil {
		return app.DailyBarsBacktestSnapshot{}, fmt.Errorf("read daily-bars backtest snapshot: %w", err)
	}
	var result app.DailyBarsBacktestSnapshot
	if err = json.Unmarshal(mj, &result.Manifest); err != nil {
		return result, ErrDailyBarsBacktestSnapshotConflict
	}
	if err = json.Unmarshal(pj, &result.Payload); err != nil {
		return result, ErrDailyBarsBacktestSnapshotConflict
	}
	result.PayloadFingerprint = pf
	if result.Manifest.SnapshotRef != ref || result.Manifest.ManifestFingerprint != mf || result.Manifest.SchemaVersion != mv || result.Payload.SchemaVersion != pv {
		return app.DailyBarsBacktestSnapshot{}, ErrDailyBarsBacktestSnapshotConflict
	}
	if err = result.Verify(); err != nil {
		return app.DailyBarsBacktestSnapshot{}, fmt.Errorf("%w: %v", ErrDailyBarsBacktestSnapshotConflict, err)
	}
	cm, cp, err := canonicalDailyBarsBacktestJSON(result)
	if err != nil {
		return app.DailyBarsBacktestSnapshot{}, err
	}
	if !bytes.Equal(cm, mj) || !bytes.Equal(cp, pj) {
		return app.DailyBarsBacktestSnapshot{}, ErrDailyBarsBacktestSnapshotConflict
	}
	return result, nil
}

func canonicalDailyBarsBacktestJSON(s app.DailyBarsBacktestSnapshot) ([]byte, []byte, error) {
	if err := s.Verify(); err != nil {
		return nil, nil, err
	}
	m, err := json.Marshal(s.Manifest)
	if err != nil {
		return nil, nil, err
	}
	p, err := json.Marshal(s.Payload)
	if err != nil {
		return nil, nil, err
	}
	m, err = jcs.Transform(m)
	if err != nil {
		return nil, nil, err
	}
	p, err = jcs.Transform(p)
	if err != nil {
		return nil, nil, err
	}
	return m, p, nil
}
