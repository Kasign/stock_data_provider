package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

var (
	ErrClaimRunUnavailable        = errors.New("Researchflow run is not claimable")
	ErrClaimStageUnavailable      = errors.New("Researchflow stage is not claimable")
	ErrAttemptLeaseHeld           = errors.New("Researchflow attempt lease is held by another worker")
	ErrAttemptLimitReached        = errors.New("Researchflow stage attempt limit reached")
	ErrRunConcurrencyLimit        = errors.New("Researchflow run parallel stage limit reached")
	ErrAttemptHistoryInconsistent = errors.New("Researchflow attempt history is inconsistent")
)

// ClaimAttempt atomically claims a ready stage and creates its next attempt.
// Lock order is fixed as CapacityGuard -> Run -> Stage -> latest Attempt. attemptRef is used only
// when a new attempt is created; a repeated claim by the current lease owner
// returns the existing attempt without consuming another attempt number.
func (r *MySQLRunRepository) ClaimAttempt(
	ctx context.Context,
	runRef, stageRef, attemptRef, workerID string,
	leaseDuration time.Duration,
	maxAttempts int,
	maxParallel int,
) (domain.Attempt, bool, error) {
	if r == nil || r.db == nil {
		return domain.Attempt{}, false, errors.New("researchflow SQL database is not configured")
	}
	if strings.TrimSpace(runRef) == "" || strings.TrimSpace(stageRef) == "" ||
		strings.TrimSpace(attemptRef) == "" || strings.TrimSpace(workerID) == "" ||
		len(workerID) > 128 || leaseDuration <= 0 || maxAttempts <= 0 || maxParallel <= 0 {
		return domain.Attempt{}, false, errors.New("Researchflow attempt claim arguments are invalid")
	}

	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return domain.Attempt{}, false, fmt.Errorf("begin Researchflow attempt claim: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// 所有新 Attempt 都先获取同一容量守卫锁，避免跨 Run 的 Worker 槽位超卖。
	if err := lockCapacityGuard(ctx, tx); err != nil {
		return domain.Attempt{}, false, err
	}

	var runStatus string
	var runVersion uint64
	var deadlineAt string
	err = tx.QueryRowContext(ctx, `SELECT status, version, deadline_at
		FROM researchflow_runs WHERE run_ref = ? FOR UPDATE`, runRef,
	).Scan(&runStatus, &runVersion, &deadlineAt)
	if err != nil {
		return domain.Attempt{}, false, fmt.Errorf("lock Researchflow run %q: %w", runRef, err)
	}
	if domain.RunStatus(runStatus).Terminal() || (domain.RunStatus(runStatus) != domain.RunCreated &&
		domain.RunStatus(runStatus) != domain.RunQueued && domain.RunStatus(runStatus) != domain.RunRunning) {
		return domain.Attempt{}, false, ErrClaimRunUnavailable
	}

	var stage domain.Stage
	var expiredAttemptReclaimed bool
	var stageStatus string
	var retryAt, startedAt, stageFinishedAt sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT stage_ref, run_ref, status, version, attempt_no, retry_at, started_at, finished_at
		FROM researchflow_stages WHERE stage_ref = ? AND run_ref = ? FOR UPDATE`,
		stageRef, runRef,
	).Scan(&stage.Ref, &stage.RunRef, &stageStatus, &stage.Version, &stage.AttemptNo, &retryAt, &startedAt, &stageFinishedAt)
	if err != nil {
		return domain.Attempt{}, false, fmt.Errorf("lock Researchflow stage %q: %w", stageRef, err)
	}

	now, err := readDatabaseUTC(tx, ctx)
	if err != nil {
		return domain.Attempt{}, false, err
	}
	deadline, err := parseResearchflowTime(deadlineAt)
	if err != nil {
		return domain.Attempt{}, false, err
	}
	if !deadline.After(now) {
		return domain.Attempt{}, false, ErrClaimRunUnavailable
	}

	// Lock and inspect the most recent attempt only after Run and Stage locks.
	var current domain.Attempt
	var currentStatus, currentRunRef string
	var currentOwner, currentLease, currentStarted sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT attempt_ref, run_ref, attempt_no, status, lease_owner,
		lease_expires_at, fencing_token, started_at
		FROM researchflow_attempts WHERE stage_ref = ?
		ORDER BY attempt_no DESC LIMIT 1 FOR UPDATE`, stageRef,
	).Scan(&current.Ref, &currentRunRef, &current.Number, &currentStatus, &currentOwner,
		&currentLease, &current.FencingToken, &currentStarted)
	hasAttempt := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.Attempt{}, false, fmt.Errorf("lock latest Researchflow attempt for stage %q: %w", stageRef, err)
	}

	// Validate the complete attempt sequence before replaying an existing lease
	// or creating a retry. The unique index prevents duplicate attempt_no values,
	// but it cannot detect deleted/missing history rows. A gap would make the
	// Stage counter and persisted history disagree, so fail closed.
	if stage.AttemptNo < 0 {
		return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
	}
	var historyCount, zeroFencingTokens, invalidTokenOrder, invalidLeaseState, invalidAttemptTimes, invalidRunRefs int64
	var minAttemptNo, maxAttemptNo sql.NullInt64
	var firstAttemptStarted sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), MIN(attempt_no), MAX(attempt_no), MIN(started_at),
		COALESCE(SUM(CASE WHEN fencing_token = 0 THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE
			WHEN status = 'running' AND
				(lease_owner IS NULL OR lease_owner = '' OR lease_expires_at IS NULL OR finished_at IS NOT NULL)
			THEN 1
			WHEN status IN ('succeeded', 'degraded', 'failed', 'timed_out', 'cancelled') AND
				(lease_owner IS NOT NULL OR lease_expires_at IS NOT NULL OR finished_at IS NULL)
			THEN 1
			WHEN status NOT IN ('running', 'succeeded', 'degraded', 'failed', 'timed_out', 'cancelled')
			THEN 1
			ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN started_at = '' OR
			(finished_at IS NOT NULL AND finished_at < started_at) THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN run_ref <> ? THEN 1 ELSE 0 END), 0),
		(SELECT COUNT(*) FROM researchflow_attempts newer
			INNER JOIN researchflow_attempts older
				ON older.stage_ref = newer.stage_ref
				AND newer.attempt_no = older.attempt_no + 1
			WHERE newer.stage_ref = ? AND newer.fencing_token <= older.fencing_token)
		FROM researchflow_attempts WHERE stage_ref = ?`, runRef, stageRef, stageRef,
	).Scan(&historyCount, &minAttemptNo, &maxAttemptNo, &firstAttemptStarted,
		&zeroFencingTokens, &invalidLeaseState, &invalidAttemptTimes, &invalidRunRefs, &invalidTokenOrder); err != nil {
		return domain.Attempt{}, false, fmt.Errorf("validate Researchflow attempt history for stage %q: %w", stageRef, err)
	}
	if historyCount != int64(stage.AttemptNo) || zeroFencingTokens != 0 ||
		invalidLeaseState != 0 || invalidAttemptTimes != 0 || invalidRunRefs != 0 || invalidTokenOrder != 0 ||
		(historyCount == 0 && (minAttemptNo.Valid || maxAttemptNo.Valid || firstAttemptStarted.Valid)) ||
		(historyCount > 0 && (!minAttemptNo.Valid || !maxAttemptNo.Valid || !firstAttemptStarted.Valid ||
			minAttemptNo.Int64 != 1 || maxAttemptNo.Int64 != int64(stage.AttemptNo))) {
		return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
	}

	stageState := domain.StageStatus(stageStatus)
	if hasAttempt && currentRunRef != runRef {
		return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
	}
	if stageFinishedAt.Valid {
		return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
	}
	switch stageState {
	case domain.StageReady:
		if retryAt.Valid || startedAt.Valid || stage.AttemptNo != 0 || hasAttempt {
			return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
		}
	case domain.StageRunning:
		if retryAt.Valid || !startedAt.Valid || !hasAttempt {
			return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
		}
	case domain.StageRetryWait:
		if !retryAt.Valid || !startedAt.Valid || !hasAttempt {
			return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
		}
	}
	if historyCount == 0 {
		if startedAt.Valid {
			return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
		}
	} else if !startedAt.Valid || startedAt.String != firstAttemptStarted.String {
		// Stage.started_at is the first execution start, not the latest retry.
		// Preserve that origin across retries and reject malformed replay state.
		return domain.Attempt{}, false, ErrAttemptHistoryInconsistent
	}
	if hasAttempt {
		attemptState := domain.AttemptStatus(currentStatus)
		if current.Number != stage.AttemptNo {
			return domain.Attempt{}, false, errors.New("Researchflow stage attempt number does not match latest attempt")
		}
		if attemptState == domain.AttemptRunning {
			if stageState != domain.StageRunning {
				return domain.Attempt{}, false, ErrClaimStageUnavailable
			}
			expiresAt, parseErr := parseNullableResearchflowTime(currentLease)
			if parseErr != nil {
				return domain.Attempt{}, false, parseErr
			}
			if expiresAt != nil && expiresAt.After(now) {
				if currentOwner.Valid && currentOwner.String == workerID {
					attempt, loadErr := r.getAttemptTx(ctx, tx, current.Ref)
					if loadErr != nil {
						return domain.Attempt{}, false, loadErr
					}
					if err := tx.Commit(); err != nil {
						return domain.Attempt{}, false, fmt.Errorf("commit idempotent Researchflow claim: %w", err)
					}
					return attempt, true, nil
				}
				return domain.Attempt{}, false, ErrAttemptLeaseHeld
			}
			if current.FencingToken == ^uint64(0) {
				return domain.Attempt{}, false, errors.New("Researchflow fencing token exhausted while reclaiming expired attempt")
			}
			result, updateErr := tx.ExecContext(ctx, `UPDATE researchflow_attempts SET
				status = ?, finished_at = ?, fencing_token = fencing_token + 1,
				reason_codes = '["attempt_lease_expired"]', diagnostic_refs = '[]',
				lease_owner = NULL, lease_expires_at = NULL
				WHERE attempt_ref = ? AND status = ? AND fencing_token = ?`,
				string(domain.AttemptTimedOut), formatResearchflowTimeValue(now),
				current.Ref, string(domain.AttemptRunning), current.FencingToken)
			if updateErr != nil {
				return domain.Attempt{}, false, fmt.Errorf("expire previous Researchflow attempt %q: %w", current.Ref, updateErr)
			}
			if affected, affectedErr := result.RowsAffected(); affectedErr != nil || affected != 1 {
				if affectedErr != nil {
					return domain.Attempt{}, false, fmt.Errorf("verify expired Researchflow attempt update: %w", affectedErr)
				}
				return domain.Attempt{}, false, errors.New("Researchflow attempt changed while locked")
			}
			expiredAttemptReclaimed = true
		} else if stageState == domain.StageRunning {
			return domain.Attempt{}, false, ErrClaimStageUnavailable
		}
	} else if stageState == domain.StageRunning {
		return domain.Attempt{}, false, ErrClaimStageUnavailable
	}

	if stageState != domain.StageReady && stageState != domain.StageRetryWait &&
		stageState != domain.StageRunning {
		return domain.Attempt{}, false, ErrClaimStageUnavailable
	}
	if stageState == domain.StageReady {
		// ready is only the initial, never-attempted state. Retry promotion is
		// persisted atomically as retry_wait -> running with a new Attempt.
		if hasAttempt || stage.AttemptNo != 0 {
			return domain.Attempt{}, false, ErrClaimStageUnavailable
		}
	}
	if stageState == domain.StageRetryWait {
		// A retry is only legal on an active Run and must follow a failed or
		// timed-out Attempt. Missing retry_at/history is corrupt state, not due work.
		if domain.RunStatus(runStatus) != domain.RunRunning || !retryAt.Valid ||
			!hasAttempt || (domain.AttemptStatus(currentStatus) != domain.AttemptFailed &&
			domain.AttemptStatus(currentStatus) != domain.AttemptTimedOut) {
			return domain.Attempt{}, false, ErrClaimStageUnavailable
		}
		retryTime, parseErr := parseNullableResearchflowTime(retryAt)
		if parseErr != nil {
			return domain.Attempt{}, false, parseErr
		}
		if retryTime == nil || retryTime.After(now) {
			return domain.Attempt{}, false, ErrClaimStageUnavailable
		}
	}
	// If the final allowed Attempt died with an expired lease, do not roll
	// back its timeout transition and leave Stage.running without a live worker.
	// Close the Stage atomically so Run finalization can observe a terminal result.
	attemptBudgetExhausted := stage.AttemptNo >= maxAttempts ||
		uint64(stage.AttemptNo) >= uint64(^uint32(0))
	if expiredAttemptReclaimed && attemptBudgetExhausted {
		if stage.Version == ^uint64(0) {
			return domain.Attempt{}, false, errors.New("Researchflow Stage version exhausted while closing expired final Attempt")
		}
		finishedAt := formatResearchflowTimeValue(now)
		result, updateErr := tx.ExecContext(ctx, `UPDATE researchflow_stages SET
			status = ?, version = version + 1, retry_at = NULL, finished_at = ?
			WHERE stage_ref = ? AND run_ref = ? AND version = ? AND status = ? AND attempt_no = ?`,
			string(domain.StageTimedOut), finishedAt, stageRef, runRef, stage.Version,
			string(domain.StageRunning), stage.AttemptNo)
		if updateErr != nil {
			return domain.Attempt{}, false, fmt.Errorf("close Researchflow Stage after final expired Attempt: %w", updateErr)
		}
		if affected, affectedErr := result.RowsAffected(); affectedErr != nil || affected != 1 {
			if affectedErr != nil {
				return domain.Attempt{}, false, fmt.Errorf("verify final expired Researchflow Stage update: %w", affectedErr)
			}
			return domain.Attempt{}, false, errors.New("Researchflow Stage changed while closing final expired Attempt")
		}
		if err := tx.Commit(); err != nil {
			return domain.Attempt{}, false, fmt.Errorf("commit exhausted Researchflow attempt budget: %w", err)
		}
		return domain.Attempt{}, false, ErrAttemptLimitReached
	}
	// attempt_no is persisted as MariaDB INT UNSIGNED. Even if a caller
	// configures a larger maxAttempts value, never calculate an unpersistable
	// next number.
	if attemptBudgetExhausted {
		return domain.Attempt{}, false, ErrAttemptLimitReached
	}

	// Run is locked above, so every ClaimAttempt for this Run serializes before
	// reading the active Stage count. This is the cross-worker concurrency gate.
	var invalidRunningStages, activeLeases int
	// An expired lease is a recoverable running Stage, not corruption and not
	// an active concurrency slot. A running Stage without a matching running
	// Attempt is inconsistent and must fail closed.
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_stages s
		WHERE s.run_ref = ? AND s.status = ? AND s.stage_ref <> ?
			AND NOT EXISTS (
				SELECT 1 FROM researchflow_attempts a
				WHERE a.stage_ref = s.stage_ref AND a.run_ref = s.run_ref
					AND a.status = ? AND a.attempt_no = s.attempt_no
					AND a.lease_expires_at IS NOT NULL
			)`,
		runRef, string(domain.StageRunning), stageRef, string(domain.AttemptRunning),
	).Scan(&invalidRunningStages); err != nil {
		return domain.Attempt{}, false, fmt.Errorf("validate running Researchflow stages: %w", err)
	}
	if invalidRunningStages != 0 {
		return domain.Attempt{}, false, errors.New("Researchflow running Stage has no matching running Attempt")
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_stages s
		WHERE s.run_ref = ? AND s.status = ? AND s.stage_ref <> ?
			AND EXISTS (
				SELECT 1 FROM researchflow_attempts a
				WHERE a.stage_ref = s.stage_ref AND a.run_ref = s.run_ref
					AND a.status = ? AND a.lease_expires_at > ?
					AND a.attempt_no = s.attempt_no
			)`,
		runRef, string(domain.StageRunning), stageRef, string(domain.AttemptRunning),
		formatResearchflowTimeValue(now)).Scan(&activeLeases); err != nil {
		return domain.Attempt{}, false, fmt.Errorf("count active Researchflow Attempt leases: %w", err)
	}
	if activeLeases >= maxParallel {
		return domain.Attempt{}, false, ErrRunConcurrencyLimit
	}

	var invalidGlobalWorkers int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_attempts
		WHERE status = ? AND (lease_owner IS NULL OR lease_owner = '' OR lease_expires_at IS NULL)`,
		string(domain.AttemptRunning),
	).Scan(&invalidGlobalWorkers); err != nil {
		return domain.Attempt{}, false, fmt.Errorf("validate global running Researchflow Worker leases: %w", err)
	}
	if invalidGlobalWorkers != 0 {
		return domain.Attempt{}, false, errors.New("Researchflow contains a running Attempt without a valid Worker lease")
	}

	var globalActiveWorkers int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM researchflow_attempts
		WHERE status = ? AND lease_expires_at > ?`,
		string(domain.AttemptRunning), formatResearchflowTimeValue(now),
	).Scan(&globalActiveWorkers); err != nil {
		return domain.Attempt{}, false, fmt.Errorf("count global active Researchflow Worker leases: %w", err)
	}
	if globalActiveWorkers >= r.capacity.MaxWorkers {
		return domain.Attempt{}, false, ErrGlobalWorkerCapacityExceeded
	}

	var maxToken uint64
	err = tx.QueryRowContext(ctx, `SELECT fencing_token FROM researchflow_attempts
		WHERE stage_ref = ? ORDER BY fencing_token DESC LIMIT 1`, stageRef).Scan(&maxToken)
	if errors.Is(err, sql.ErrNoRows) {
		maxToken = 0
	} else if err != nil {
		return domain.Attempt{}, false, fmt.Errorf("read Researchflow fencing token: %w", err)
	}
	if maxToken == ^uint64(0) || stage.Version == ^uint64(0) || runVersion == ^uint64(0) {
		return domain.Attempt{}, false, errors.New("Researchflow version or fencing token exhausted")
	}
	token := maxToken + 1
	attemptNo := stage.AttemptNo + 1
	expiresAt, err := calculateResearchflowLeaseExpiry(now, leaseDuration, deadline)
	if err != nil {
		return domain.Attempt{}, false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO researchflow_attempts (
		attempt_ref, run_ref, stage_ref, attempt_no, status, lease_owner,
		lease_expires_at, fencing_token, started_at, finished_at, fault_ref, output_ref,
		reason_codes, diagnostic_refs
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, NULL, '[]', '[]')`,
		attemptRef, runRef, stageRef, attemptNo, string(domain.AttemptRunning),
		workerID, formatResearchflowTimeValue(expiresAt), token, formatResearchflowTimeValue(now))
	if err != nil {
		return domain.Attempt{}, false, fmt.Errorf("insert Researchflow attempt: %w", err)
	}

	var stageStarted any
	if startedAt.Valid {
		stageStarted = startedAt.String
	} else {
		stageStarted = formatResearchflowTimeValue(now)
	}
	result, err := tx.ExecContext(ctx, `UPDATE researchflow_stages SET
		status = ?, version = version + 1, attempt_no = ?, retry_at = NULL,
		started_at = ?, finished_at = NULL
		WHERE stage_ref = ? AND run_ref = ? AND version = ?`,
		string(domain.StageRunning), attemptNo, stageStarted, stageRef, runRef, stage.Version)
	if err != nil {
		return domain.Attempt{}, false, fmt.Errorf("update claimed Researchflow stage: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		if err != nil {
			return domain.Attempt{}, false, fmt.Errorf("verify claimed Researchflow stage update: %w", err)
		}
		return domain.Attempt{}, false, errors.New("Researchflow stage changed while locked")
	}

	if domain.RunStatus(runStatus) != domain.RunRunning {
		result, updateErr := tx.ExecContext(ctx, `UPDATE researchflow_runs SET
			status = ?, version = version + 1, started_at = COALESCE(started_at, ?)
			WHERE run_ref = ? AND version = ?`,
			string(domain.RunRunning), formatResearchflowTimeValue(now), runRef, runVersion)
		if updateErr != nil {
			return domain.Attempt{}, false, fmt.Errorf("mark Researchflow run running: %w", updateErr)
		}
		if affected, affectedErr := result.RowsAffected(); affectedErr != nil || affected != 1 {
			if affectedErr != nil {
				return domain.Attempt{}, false, fmt.Errorf("verify Researchflow run transition: %w", affectedErr)
			}
			return domain.Attempt{}, false, errors.New("Researchflow run changed while locked")
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.Attempt{}, false, fmt.Errorf("commit Researchflow attempt claim: %w", err)
	}
	return domain.Attempt{
		Ref: attemptRef, StageRef: stageRef, Number: attemptNo,
		Status: domain.AttemptRunning, LeaseOwner: workerID,
		LeaseExpiresAt: &expiresAt, FencingToken: token, StartedAt: now,
	}, false, nil
}

func (r *MySQLRunRepository) getAttemptTx(ctx context.Context, tx *sql.Tx, attemptRef string) (domain.Attempt, error) {
	var attempt domain.Attempt
	var status string
	var owner, expires, finished, fault, output sql.NullString
	var started string
	var reasonJSON, diagnosticJSON []byte
	err := tx.QueryRowContext(ctx, `SELECT attempt_ref, stage_ref, attempt_no, status,
		lease_owner, lease_expires_at, fencing_token, started_at, finished_at, fault_ref, output_ref,
		reason_codes, diagnostic_refs
		FROM researchflow_attempts WHERE attempt_ref = ?`, attemptRef,
	).Scan(&attempt.Ref, &attempt.StageRef, &attempt.Number, &status, &owner,
		&expires, &attempt.FencingToken, &started, &finished, &fault, &output, &reasonJSON, &diagnosticJSON)
	if err != nil {
		return domain.Attempt{}, fmt.Errorf("load claimed Researchflow attempt %q: %w", attemptRef, err)
	}
	attempt.Status = domain.AttemptStatus(status)
	if owner.Valid {
		attempt.LeaseOwner = owner.String
	}
	var parseErr error
	if attempt.LeaseExpiresAt, parseErr = parseNullableResearchflowTime(expires); parseErr != nil {
		return domain.Attempt{}, parseErr
	}
	if attempt.StartedAt, parseErr = parseResearchflowTime(started); parseErr != nil {
		return domain.Attempt{}, parseErr
	}
	if attempt.FinishedAt, parseErr = parseNullableResearchflowTime(finished); parseErr != nil {
		return domain.Attempt{}, parseErr
	}
	attempt.FaultRef = stringPointer(fault)
	attempt.OutputRef = stringPointer(output)
	if attempt.ReasonCodes, attempt.DiagnosticRefs, err = decodeAttemptDiagnostics(reasonJSON, diagnosticJSON); err != nil {
		return domain.Attempt{}, err
	}
	return attempt, nil
}
