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
	ErrCrossSectionalResearchBatchSnapshotNotFound = errors.New("cross-sectional research batch snapshot not found")
	ErrCrossSectionalResearchBatchSnapshotConflict = errors.New("cross-sectional research batch snapshot content conflict")
)

// SaveCrossSectionalResearchBatchSnapshot 将整个批次作为一个 Payload 写入现有不可变快照表。
func (s *Store) SaveCrossSectionalResearchBatchSnapshot(ctx context.Context, snapshot app.CrossSectionalResearchBatchSnapshot) error {
	if s == nil || s.db == nil || ctx == nil {
		return errors.New("cross-sectional research batch snapshot storage unavailable")
	}
	manifestJSON, payloadJSON, err := canonicalCrossSectionalResearchBatchSnapshotJSON(snapshot)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO market_data_daily_bars_close_series_snapshots
(snapshot_ref, payload_kind, manifest_fingerprint, payload_fingerprint, manifest_schema_version, payload_schema_version, manifest_json, payload_json, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(6))
ON DUPLICATE KEY UPDATE snapshot_ref=VALUES(snapshot_ref)`,
		snapshot.SnapshotRef, app.CrossSectionalResearchBatchPayloadKind, snapshot.ManifestFingerprint,
		snapshot.PayloadFingerprint, app.CrossSectionalResearchBatchManifestSchemaVersion,
		snapshot.Payload.SchemaVersion, string(manifestJSON), string(payloadJSON))
	if err != nil {
		return fmt.Errorf("persist immutable cross-sectional research batch: %w", err)
	}
	stored, err := s.GetCrossSectionalResearchBatchSnapshot(ctx, snapshot.SnapshotRef)
	if err != nil {
		return fmt.Errorf("verify persisted cross-sectional research batch: %w", err)
	}
	storedManifest, storedPayload, err := canonicalCrossSectionalResearchBatchSnapshotJSON(stored)
	if err != nil {
		return err
	}
	if stored.ManifestFingerprint != snapshot.ManifestFingerprint ||
		stored.PayloadFingerprint != snapshot.PayloadFingerprint ||
		!bytes.Equal(storedManifest, manifestJSON) || !bytes.Equal(storedPayload, payloadJSON) {
		return fmt.Errorf("%w: %s", ErrCrossSectionalResearchBatchSnapshotConflict, snapshot.SnapshotRef)
	}
	return nil
}

// GetCrossSectionalResearchBatchSnapshot 按父级引用和批次 payload_kind 精确读取并复核指纹。
func (s *Store) GetCrossSectionalResearchBatchSnapshot(ctx context.Context, snapshotRef string) (app.CrossSectionalResearchBatchSnapshot, error) {
	if s == nil || s.db == nil || ctx == nil {
		return app.CrossSectionalResearchBatchSnapshot{}, errors.New("cross-sectional research batch snapshot storage unavailable")
	}
	if _, err := parseDataSnapshotRef(snapshotRef); err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, err
	}
	var manifestFingerprint, payloadFingerprint, manifestVersion, payloadVersion string
	var manifestJSON, payloadJSON []byte
	err := s.db.QueryRowContext(ctx, `SELECT manifest_fingerprint, payload_fingerprint,
manifest_schema_version, payload_schema_version, manifest_json, payload_json
FROM market_data_daily_bars_close_series_snapshots WHERE snapshot_ref=? AND payload_kind=?`,
		snapshotRef, app.CrossSectionalResearchBatchPayloadKind).Scan(
		&manifestFingerprint, &payloadFingerprint, &manifestVersion, &payloadVersion, &manifestJSON, &payloadJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return app.CrossSectionalResearchBatchSnapshot{}, fmt.Errorf("%w: %s", ErrCrossSectionalResearchBatchSnapshotNotFound, snapshotRef)
	}
	if err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, fmt.Errorf("read cross-sectional research batch: %w", err)
	}
	var snapshot app.CrossSectionalResearchBatchSnapshot
	if err := json.Unmarshal(payloadJSON, &snapshot.Payload); err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, ErrCrossSectionalResearchBatchSnapshotConflict
	}
	snapshot.SnapshotRef = snapshotRef
	snapshot.ManifestFingerprint = manifestFingerprint
	snapshot.PayloadFingerprint = payloadFingerprint
	if snapshot.Payload.SchemaVersion != payloadVersion || manifestVersion != app.CrossSectionalResearchBatchManifestSchemaVersion {
		return app.CrossSectionalResearchBatchSnapshot{}, ErrCrossSectionalResearchBatchSnapshotConflict
	}
	if err := snapshot.Verify(); err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, fmt.Errorf("%w: %v", ErrCrossSectionalResearchBatchSnapshotConflict, err)
	}
	canonicalManifest, canonicalPayload, err := canonicalCrossSectionalResearchBatchSnapshotJSON(snapshot)
	if err != nil || !bytes.Equal(canonicalManifest, manifestJSON) || !bytes.Equal(canonicalPayload, payloadJSON) {
		return app.CrossSectionalResearchBatchSnapshot{}, ErrCrossSectionalResearchBatchSnapshotConflict
	}
	return snapshot, nil
}


func crossSectionalResearchBatchManifestJSON(payload app.CrossSectionalResearchBatchPayload, payloadFingerprint string) ([]byte, error) {
	return json.Marshal(struct {
		SchemaVersion      string `json:"schema_version"`
		CallerRef          string `json:"caller_ref"`
		PurposeCode        string `json:"purpose_code"`
		ResearchSystemAsOf string `json:"research_system_as_of"`
		TradingCalendarRef string `json:"trading_calendar_ref"`
		FirstDecisionDate  string `json:"first_decision_date"`
		LastDecisionDate   string `json:"last_decision_date"`
		PayloadFingerprint string `json:"payload_fingerprint"`
	}{
		app.CrossSectionalResearchBatchManifestSchemaVersion,
		payload.CallerRef, payload.PurposeCode, payload.ResearchSystemAsOf, payload.TradingCalendarRef,
		payload.Snapshots[0].Payload.DecisionDate,
		payload.Snapshots[len(payload.Snapshots)-1].Payload.DecisionDate,
		payloadFingerprint,
	})
}

func canonicalCrossSectionalResearchBatchSnapshotJSON(snapshot app.CrossSectionalResearchBatchSnapshot) ([]byte, []byte, error) {
	if err := snapshot.Verify(); err != nil {
		return nil, nil, fmt.Errorf("cross-sectional research batch is invalid: %w", err)
	}
	manifest, err := crossSectionalResearchBatchManifestJSON(snapshot.Payload, snapshot.PayloadFingerprint)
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
