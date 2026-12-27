package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
	"github.com/gowebpki/jcs"
)

var (
	ErrCrossSectionalResearchSnapshotNotFound = errors.New("cross-sectional research snapshot not found")
	ErrCrossSectionalResearchSnapshotConflict = errors.New("cross-sectional research snapshot content conflict")
)

var _ snapshotport.CrossSectionalResearchSnapshotRepository = (*Store)(nil)

// SaveCrossSectionalResearchSnapshot 将横截面 Payload 存入现有不可变快照表，按 payload_kind 分流。
func (s *Store) SaveCrossSectionalResearchSnapshot(ctx context.Context, snapshot app.CrossSectionalResearchSnapshot) error {
	if s == nil || s.db == nil || ctx == nil {
		return errors.New("cross-sectional research snapshot storage unavailable")
	}
	manifestJSON, payloadJSON, err := canonicalCrossSectionalResearchSnapshotJSON(snapshot)
	if err != nil {
		return err
	}
	manifest := snapshot.Manifest
	_, err = s.db.ExecContext(ctx, `INSERT INTO market_data_daily_bars_close_series_snapshots
(snapshot_ref, payload_kind, manifest_fingerprint, payload_fingerprint, manifest_schema_version, payload_schema_version, manifest_json, payload_json, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE snapshot_ref=VALUES(snapshot_ref)`,
		manifest.SnapshotRef, app.CrossSectionalResearchPayloadKind, manifest.ManifestFingerprint,
		snapshot.PayloadFingerprint, manifest.SchemaVersion, snapshot.Payload.SchemaVersion,
		string(manifestJSON), string(payloadJSON))
	if err != nil {
		return fmt.Errorf("persist immutable cross-sectional research snapshot: %w", err)
	}
	stored, err := s.GetCrossSectionalResearchSnapshot(ctx, manifest.SnapshotRef)
	if err != nil {
		return fmt.Errorf("verify persisted cross-sectional research snapshot: %w", err)
	}
	storedManifest, storedPayload, err := canonicalCrossSectionalResearchSnapshotJSON(stored)
	if err != nil {
		return err
	}
	if stored.Manifest.ManifestFingerprint != manifest.ManifestFingerprint ||
		stored.PayloadFingerprint != snapshot.PayloadFingerprint ||
		!bytes.Equal(storedManifest, manifestJSON) || !bytes.Equal(storedPayload, payloadJSON) {
		return fmt.Errorf("%w: %s", ErrCrossSectionalResearchSnapshotConflict, manifest.SnapshotRef)
	}
	return nil
}

// GetCrossSectionalResearchSnapshot 只按 SnapshotRef 和 payload_kind 精确读取并复核内容指纹。
func (s *Store) GetCrossSectionalResearchSnapshot(ctx context.Context, snapshotRef string) (app.CrossSectionalResearchSnapshot, error) {
	if s == nil || s.db == nil || ctx == nil {
		return app.CrossSectionalResearchSnapshot{}, errors.New("cross-sectional research snapshot storage unavailable")
	}
	if _, err := parseDataSnapshotRef(snapshotRef); err != nil {
		return app.CrossSectionalResearchSnapshot{}, err
	}
	var manifestFingerprint, payloadFingerprint, manifestVersion, payloadVersion string
	var manifestJSON, payloadJSON []byte
	err := s.db.QueryRowContext(ctx, `SELECT manifest_fingerprint, payload_fingerprint,
manifest_schema_version, payload_schema_version, manifest_json, payload_json
FROM market_data_daily_bars_close_series_snapshots WHERE snapshot_ref=? AND payload_kind=?`,
		snapshotRef, app.CrossSectionalResearchPayloadKind).Scan(
		&manifestFingerprint, &payloadFingerprint, &manifestVersion, &payloadVersion, &manifestJSON, &payloadJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return app.CrossSectionalResearchSnapshot{}, fmt.Errorf("%w: %s", ErrCrossSectionalResearchSnapshotNotFound, snapshotRef)
	}
	if err != nil {
		return app.CrossSectionalResearchSnapshot{}, fmt.Errorf("read cross-sectional research snapshot: %w", err)
	}
	var snapshot app.CrossSectionalResearchSnapshot
	if err := json.Unmarshal(manifestJSON, &snapshot.Manifest); err != nil {
		return app.CrossSectionalResearchSnapshot{}, ErrCrossSectionalResearchSnapshotConflict
	}
	if err := json.Unmarshal(payloadJSON, &snapshot.Payload); err != nil {
		return app.CrossSectionalResearchSnapshot{}, ErrCrossSectionalResearchSnapshotConflict
	}
	snapshot.PayloadFingerprint = payloadFingerprint
	if snapshot.Manifest.SnapshotRef != snapshotRef ||
		snapshot.Manifest.ManifestFingerprint != manifestFingerprint ||
		snapshot.Manifest.SchemaVersion != manifestVersion ||
		snapshot.Payload.SchemaVersion != payloadVersion {
		return app.CrossSectionalResearchSnapshot{}, ErrCrossSectionalResearchSnapshotConflict
	}
	if err := snapshot.Verify(); err != nil {
		return app.CrossSectionalResearchSnapshot{}, fmt.Errorf("%w: %v", ErrCrossSectionalResearchSnapshotConflict, err)
	}
	canonicalManifest, canonicalPayload, err := canonicalCrossSectionalResearchSnapshotJSON(snapshot)
	if err != nil || !bytes.Equal(canonicalManifest, manifestJSON) || !bytes.Equal(canonicalPayload, payloadJSON) {
		return app.CrossSectionalResearchSnapshot{}, ErrCrossSectionalResearchSnapshotConflict
	}
	return snapshot, nil
}

func canonicalCrossSectionalResearchSnapshotJSON(snapshot app.CrossSectionalResearchSnapshot) ([]byte, []byte, error) {
	if err := snapshot.Verify(); err != nil {
		return nil, nil, fmt.Errorf("cross-sectional research snapshot is invalid: %w", err)
	}
	manifest, err := json.Marshal(snapshot.Manifest)
	if err != nil {
		return nil, nil, err
	}
	canonicalManifest, err := jcs.Transform(manifest)
	if err != nil {
		return nil, nil, err
	}
	payload, err := json.Marshal(snapshot.Payload)
	if err != nil {
		return nil, nil, err
	}
	canonicalPayload, err := jcs.Transform(payload)
	if err != nil {
		return nil, nil, err
	}
	return canonicalManifest, canonicalPayload, nil
}
