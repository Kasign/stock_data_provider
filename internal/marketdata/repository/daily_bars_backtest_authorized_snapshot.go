package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
)

// ReadDataAuthorizedDailyBarsBacktestSnapshot 在同一 MariaDB 一致性事务中校验授权和完整日线快照。
func (s *Store) ReadDataAuthorizedDailyBarsBacktestSnapshot(ctx context.Context, authorizationRef, snapshotRef string) (
	app.DataAuthorizationDecision, app.DailyBarsBacktestSnapshot, authorization.CurrentPolicy, error,
) {
	if s == nil || s.db == nil || ctx == nil || !validDataAuthorizationOpaque(authorizationRef) {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, ErrDataAuthorizationDecisionInvalid
	}
	if _, err := parseDataSnapshotRef(snapshotRef); err != nil {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, fmt.Errorf("%w: begin backtest snapshot read: %v", ErrDataAuthorizationDecisionUnavailable, err)
	}
	defer tx.Rollback()
	decision, current, err := readAuthorizedSnapshotDecision(ctx, tx, authorizationRef, authorization.DailyBarsV2PolicyRef)
	if err != nil {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, err
	}
	row, err := readAuthorizedSnapshotRow(ctx, tx, snapshotRef, app.DailyBarsBacktestPayloadKind)
	if err != nil {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, err
	}
	var snapshot app.DailyBarsBacktestSnapshot
	if json.Unmarshal(row.manifestJSON, &snapshot.Manifest) != nil || json.Unmarshal(row.payloadJSON, &snapshot.Payload) != nil {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, ErrDailyBarsBacktestSnapshotConflict
	}
	snapshot.PayloadFingerprint = row.payloadFingerprint
	if snapshot.Manifest.SnapshotRef != snapshotRef || snapshot.Manifest.ManifestFingerprint != row.manifestFingerprint ||
		snapshot.Manifest.SchemaVersion != row.manifestVersion || snapshot.Payload.SchemaVersion != row.payloadVersion {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, ErrDailyBarsBacktestSnapshotConflict
	}
	if err := snapshot.Verify(); err != nil {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, fmt.Errorf("%w: %v", ErrDailyBarsBacktestSnapshotConflict, err)
	}
	manifest, payload, err := canonicalDailyBarsBacktestJSON(snapshot)
	if err != nil || !bytes.Equal(manifest, row.manifestJSON) || !bytes.Equal(payload, row.payloadJSON) {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, ErrDailyBarsBacktestSnapshotConflict
	}
	if err := tx.Commit(); err != nil {
		return app.DataAuthorizationDecision{}, app.DailyBarsBacktestSnapshot{}, authorization.CurrentPolicy{}, fmt.Errorf("%w: commit backtest snapshot read: %v", ErrDataAuthorizationDecisionUnavailable, err)
	}
	return decision, snapshot, current, nil
}
