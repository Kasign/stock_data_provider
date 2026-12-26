package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/researchflow/application"
)

var _ application.RunHistoryReader = (*MySQLRunRepository)(nil)

// ListRuns 按可信 CallerRef 查询历史摘要，不读取参数快照、Stage 或 Output 内容。
// 使用 (created_at, run_ref) 作为稳定倒序游标，保证同一创建时间的记录也能连续翻页。
func (r *MySQLRunRepository) ListRuns(
	ctx context.Context,
	callerRef string,
	before *application.RunHistoryCursor,
	limit int,
) ([]application.RunHistoryItem, error) {
	if r == nil || r.db == nil || ctx == nil {
		return nil, errors.New("Researchflow Run history repository is not configured")
	}
	if callerRef == "" || limit < 1 || limit > 51 {
		return nil, errors.New("Researchflow Run history query arguments are invalid")
	}
	query := `SELECT
		r.run_ref, r.status, r.template_ref, r.template_version,
		r.system_as_of, r.created_at, r.started_at, r.finished_at,
		(EXISTS (
			SELECT 1 FROM researchflow_run_results rr
			WHERE rr.run_ref = r.run_ref AND rr.result_ref = r.result_ref
		) OR EXISTS (
			SELECT 1 FROM researchflow_result_summaries rs
			WHERE rs.run_ref = r.run_ref AND rs.result_summary_ref = r.result_summary_ref
		) OR EXISTS (
			SELECT 1
			FROM researchflow_stages s
			INNER JOIN researchflow_stage_output_resources payload
				ON payload.resource_ref = s.output_ref
				AND payload.resource_kind = 'payload'
				AND payload.run_ref = s.run_ref
				AND payload.stage_ref = s.stage_ref
				AND payload.stage_code = s.stage_code
				AND payload.template_version = r.template_version
			INNER JOIN researchflow_attempts a
				ON a.attempt_ref = payload.attempt_ref
				AND a.run_ref = s.run_ref
				AND a.stage_ref = s.stage_ref
				AND a.attempt_no = s.attempt_no
				AND a.output_ref = payload.resource_ref
				AND a.fencing_token > 0
			INNER JOIN researchflow_stage_output_resources quality
				ON quality.resource_ref = s.quality_summary_ref
				AND quality.resource_kind = 'quality_summary'
				AND quality.run_ref = s.run_ref
				AND quality.stage_ref = s.stage_ref
				AND quality.attempt_ref = payload.attempt_ref
				AND quality.stage_code = payload.stage_code
				AND quality.template_version = payload.template_version
				AND quality.registry_version = payload.registry_version
				AND quality.registry_fingerprint = payload.registry_fingerprint
				AND quality.output_type = payload.output_type
				AND quality.schema_version = payload.schema_version
				AND quality.created_at = payload.created_at
			WHERE s.run_ref = r.run_ref
				AND ((s.status = 'succeeded' AND a.status = 'succeeded')
					OR (s.status = 'degraded' AND a.status = 'degraded'))
		)),
		r.termination_reason
		FROM researchflow_runs r
		INNER JOIN researchflow_run_idempotency i
			ON i.run_ref = r.run_ref AND i.operation = 'CreateRun'
		WHERE i.caller_ref = ?`
	args := []any{callerRef}
	if before != nil {
		if before.CreatedAt.IsZero() || before.RunRef == "" || len(before.RunRef) > 255 {
			return nil, errors.New("Researchflow Run history cursor is invalid")
		}
		cursorTime, err := formatResearchflowTime(before.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("encode Researchflow Run history cursor: %w", err)
		}
		query += " AND (r.created_at < ? OR (r.created_at = ? AND r.run_ref < ?))"
		args = append(args, cursorTime, cursorTime, before.RunRef)
	}
	query += " ORDER BY r.created_at DESC, r.run_ref DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query Researchflow Run history for caller: %w", err)
	}
	defer rows.Close()

	items := make([]application.RunHistoryItem, 0, limit)
	for rows.Next() {
		var item application.RunHistoryItem
		var status, systemAsOf, createdAt string
		var startedAt, finishedAt, terminationReason sql.NullString
		if err := rows.Scan(
			&item.RunRef, &status, &item.TemplateRef, &item.TemplateVersion,
			&systemAsOf, &createdAt, &startedAt, &finishedAt,
			&item.ResultAvailable, &terminationReason,
		); err != nil {
			return nil, fmt.Errorf("scan Researchflow Run history row: %w", err)
		}
		item.Status = status
		if item.SystemAsOf, err = parseResearchflowTime(systemAsOf); err != nil {
			return nil, fmt.Errorf("decode Run history SystemAsOf: %w", err)
		}
		if item.CreatedAt, err = parseResearchflowTime(createdAt); err != nil {
			return nil, fmt.Errorf("decode Run history CreatedAt: %w", err)
		}
		if item.StartedAt, err = parseNullableResearchflowTime(startedAt); err != nil {
			return nil, fmt.Errorf("decode Run history StartedAt: %w", err)
		}
		if item.FinishedAt, err = parseNullableResearchflowTime(finishedAt); err != nil {
			return nil, fmt.Errorf("decode Run history FinishedAt: %w", err)
		}
		if terminationReason.Valid {
			value := terminationReason.String
			item.TerminationReason = &value
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Researchflow Run history: %w", err)
	}
	return items, nil
}
