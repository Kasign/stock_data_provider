package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GetRunEvidenceRef returns the Research Evidence reference already recorded for
// one (Run, News identity) pair. The ledger makes Evidence materialization
// idempotent: a retried finalization reuses the first imported Evidence instead
// of appending a second copy of the same News version.
func (r *MySQLRunRepository) GetRunEvidenceRef(ctx context.Context, runRef, newsID string) (string, bool, error) {
	if r == nil || r.db == nil || ctx == nil ||
		strings.TrimSpace(runRef) == "" || strings.TrimSpace(newsID) == "" {
		return "", false, errors.New("Researchflow Run Evidence ledger requires a Run and News identity")
	}
	var evidenceRef string
	err := r.db.QueryRowContext(ctx,
		`SELECT evidence_ref FROM researchflow_run_evidence WHERE run_ref = ? AND news_id = ?`,
		runRef, newsID,
	).Scan(&evidenceRef)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read Researchflow Run Evidence ledger: %w", err)
	}
	if strings.TrimSpace(evidenceRef) == "" {
		return "", false, errors.New("Researchflow Run Evidence ledger holds an empty reference")
	}
	return evidenceRef, true, nil
}

// RecordRunEvidenceRef records the winning Evidence reference for one
// (Run, News identity) pair and returns it. The first writer wins: a concurrent
// or retried insert keeps the already recorded reference so both callers agree
// on the same Evidence identity.
func (r *MySQLRunRepository) RecordRunEvidenceRef(ctx context.Context, runRef, newsID, evidenceRef string, createdAt time.Time) (string, error) {
	if r == nil || r.db == nil || ctx == nil ||
		strings.TrimSpace(runRef) == "" || strings.TrimSpace(newsID) == "" || strings.TrimSpace(evidenceRef) == "" {
		return "", errors.New("Researchflow Run Evidence ledger requires Run, News identity and Evidence reference")
	}
	formatted, err := formatResearchflowTime(createdAt)
	if err != nil {
		return "", err
	}
	if _, err := r.db.ExecContext(ctx,
		`INSERT INTO researchflow_run_evidence (run_ref, news_id, evidence_ref, created_at)
		 VALUES (?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE evidence_ref = researchflow_run_evidence.evidence_ref`,
		runRef, newsID, evidenceRef, formatted,
	); err != nil {
		return "", fmt.Errorf("record Researchflow Run Evidence ledger: %w", err)
	}
	recorded, exists, err := r.GetRunEvidenceRef(ctx, runRef, newsID)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", errors.New("Researchflow Run Evidence ledger lost a committed row")
	}
	return recorded, nil
}
