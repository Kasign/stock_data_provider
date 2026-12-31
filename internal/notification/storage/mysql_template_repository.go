package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"example.com/stock-analysis-flow/internal/notification/template"
)

// MySQLTemplateRepository 持久化当前模板定义；连接池由 Server 管理。
type MySQLTemplateRepository struct {
	db     *sql.DB
	limits template.Limits
}

var _ template.Repository = (*MySQLTemplateRepository)(nil)

func NewMySQLTemplateRepository(db *sql.DB, limits template.Limits) (*MySQLTemplateRepository, error) {
	if db == nil {
		return nil, errors.New("notification storage: database is required")
	}
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	return &MySQLTemplateRepository{db: db, limits: limits}, nil
}

// ListIDsPage 有界枚举当前模板 ID；模板正文由 Registry 按 ID 读取并校验。
func (r *MySQLTemplateRepository) ListIDsPage(
	ctx context.Context,
	afterTemplateID string,
	limit int,
) ([]string, string, bool, error) {
	if r == nil || r.db == nil || ctx == nil || limit < 1 || limit > 1000 ||
		(afterTemplateID != "" && (afterTemplateID != strings.TrimSpace(afterTemplateID) ||
			len(afterTemplateID) > 128)) {
		return nil, afterTemplateID, false, errors.New("notification storage: invalid template page request")
	}
	query := `SELECT template_id FROM notification_templates
		ORDER BY template_id ASC LIMIT ?`
	args := []any{limit + 1}
	if afterTemplateID != "" {
		query = `SELECT template_id FROM notification_templates
			WHERE template_id > ?
			ORDER BY template_id ASC LIMIT ?`
		args = []any{afterTemplateID, limit + 1}
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, afterTemplateID, false, fmt.Errorf("notification storage: list template ids: %w", err)
	}
	defer rows.Close()

	ids := make([]string, 0, limit+1)
	for rows.Next() {
		var templateID string
		if err := rows.Scan(&templateID); err != nil {
			return nil, afterTemplateID, false, fmt.Errorf("notification storage: scan template id: %w", err)
		}
		if templateID == "" || templateID != strings.TrimSpace(templateID) || len(templateID) > 128 {
			return nil, afterTemplateID, false, errors.New("notification storage: persisted template id is invalid")
		}
		ids = append(ids, templateID)
	}
	if err := rows.Err(); err != nil {
		return nil, afterTemplateID, false, fmt.Errorf("notification storage: iterate template ids: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, afterTemplateID, false, fmt.Errorf("notification storage: close template ids: %w", err)
	}
	complete := len(ids) <= limit
	if !complete {
		ids = ids[:limit]
	}
	next := afterTemplateID
	if len(ids) > 0 {
		next = ids[len(ids)-1]
	}
	return ids, next, complete, nil
}

func (r *MySQLTemplateRepository) Save(ctx context.Context, definition template.Definition) (string, bool, error) {
	if r == nil || r.db == nil || ctx == nil {
		return "", false, errors.New("notification storage: repository is not configured")
	}
	if err := template.ValidateDefinition(definition, r.limits); err != nil {
		return "", false, err
	}
	digest, err := template.DefinitionDigest(definition)
	if err != nil {
		return "", false, err
	}
	bindings, err := json.Marshal(definition.VariableBindings)
	if err != nil {
		return "", false, fmt.Errorf("notification storage: encode template bindings: %w", err)
	}
	existing, existingDigest, found, loadErr := r.Get(ctx, definition.TemplateID)
	if loadErr != nil {
		return "", false, loadErr
	}
	if found {
		if existingDigest == digest && equalTemplateDefinitions(existing, definition) {
			return digest, true, nil
		}
		_, err = r.db.ExecContext(ctx, `UPDATE notification_templates SET
			event_type = ?, format = ?, subject_template = ?, body_template = ?,
			variable_bindings = ?, digest = ?
			WHERE template_id = ?`,
			definition.EventType, string(definition.Format), definition.SubjectTemplate,
			definition.BodyTemplate, bindings, digest, definition.TemplateID,
		)
		if err != nil {
			return "", false, fmt.Errorf("notification storage: update template: %w", err)
		}
		return digest, false, nil
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO notification_templates (
		template_id, event_type, format,
		subject_template, body_template, variable_bindings, digest
	) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		definition.TemplateID, definition.EventType,
		string(definition.Format), definition.SubjectTemplate, definition.BodyTemplate, bindings, digest,
	)
	if err == nil {
		return digest, false, nil
	}
	if !isMySQLDuplicateKey(err) {
		return "", false, fmt.Errorf("notification storage: create template: %w", err)
	}
	existing, existingDigest, found, loadErr = r.Get(ctx, definition.TemplateID)
	if loadErr != nil {
		return "", false, loadErr
	}
	if !found {
		return "", false, fmt.Errorf("notification storage: template unique constraint conflict: %w", err)
	}
	if existingDigest == digest && equalTemplateDefinitions(existing, definition) {
		return digest, true, nil
	}
	_, err = r.db.ExecContext(ctx, `UPDATE notification_templates SET
		event_type = ?, format = ?, subject_template = ?, body_template = ?,
		variable_bindings = ?, digest = ?
		WHERE template_id = ?`,
		definition.EventType, string(definition.Format), definition.SubjectTemplate,
		definition.BodyTemplate, bindings, digest, definition.TemplateID,
	)
	if err != nil {
		return "", false, fmt.Errorf("notification storage: overwrite template after insert race: %w", err)
	}
	return digest, false, nil
}

func (r *MySQLTemplateRepository) Get(ctx context.Context, templateID string) (template.Definition, string, bool, error) {
	if r == nil || r.db == nil || ctx == nil || templateID == "" {
		return template.Definition{}, "", false, errors.New("notification storage: repository or template identity is invalid")
	}
	var result template.Definition
	var format string
	var bindings []byte
	var storedDigest string
	err := r.db.QueryRowContext(ctx, `SELECT template_id, event_type,
		format, subject_template, body_template, variable_bindings, digest
		FROM notification_templates WHERE template_id = ?`, templateID,
	).Scan(&result.TemplateID, &result.EventType,
		&format, &result.SubjectTemplate, &result.BodyTemplate, &bindings, &storedDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return template.Definition{}, "", false, nil
	}
	if err != nil {
		return template.Definition{}, "", false, fmt.Errorf("notification storage: get template: %w", err)
	}
	result.Format = template.Format(format)
	if err := json.Unmarshal(bindings, &result.VariableBindings); err != nil {
		return template.Definition{}, "", false, fmt.Errorf("notification storage: decode template bindings: %w", err)
	}
	if err := template.ValidateDefinition(result, r.limits); err != nil {
		return template.Definition{}, "", false, fmt.Errorf("notification storage: persisted template definition is invalid: %w", err)
	}
	actualDigest, err := template.DefinitionDigest(result)
	if err != nil {
		return template.Definition{}, "", false, err
	}
	if actualDigest != storedDigest {
		return template.Definition{}, "", false, errors.New("notification storage: persisted template digest mismatch")
	}
	result.VariableBindings = cloneTemplateBindings(result.VariableBindings)
	return result, storedDigest, true, nil
}

func equalTemplateDefinitions(left, right template.Definition) bool {
	if left.TemplateID != right.TemplateID ||
		left.EventType != right.EventType ||
		left.Format != right.Format || left.SubjectTemplate != right.SubjectTemplate ||
		left.BodyTemplate != right.BodyTemplate || len(left.VariableBindings) != len(right.VariableBindings) {
		return false
	}
	for key, value := range left.VariableBindings {
		if right.VariableBindings[key] != value {
			return false
		}
	}
	return true
}

func cloneTemplateBindings(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}
