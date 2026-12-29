package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

var (
	ErrWorkflowTemplateNotFound = errors.New("Researchflow workflow template not found")
	ErrWorkflowTemplateCorrupt  = errors.New("Researchflow workflow template record is corrupt")
)

var _ application.TemplateRegistry = (*MySQLTemplateRegistry)(nil)

// MySQLTemplateRegistry stores one current workflow template definition per stable ref.
type MySQLTemplateRegistry struct {
	db    *sql.DB
	gates template.HardRiskGateRegistry
}

func NewMySQLTemplateRegistry(db *sql.DB, gates template.HardRiskGateRegistry) (*MySQLTemplateRegistry, error) {
	if db == nil {
		return nil, errors.New("Researchflow Template Registry SQL database is required")
	}
	return &MySQLTemplateRegistry{db: db, gates: gates}, nil
}

func (r *MySQLTemplateRegistry) Get(ctx context.Context, ref string) (template.WorkflowTemplate, error) {
	if r == nil || r.db == nil {
		return template.WorkflowTemplate{}, errors.New("Researchflow Template Registry is not configured")
	}
	if !validRegistryIdentity(ref) {
		return template.WorkflowTemplate{}, fmt.Errorf("%w: template ref is required", template.ErrInvalidTemplate)
	}
	var fingerprint, definition string
	err := r.db.QueryRowContext(ctx, `SELECT fingerprint, definition
		FROM researchflow_workflow_templates WHERE template_ref = ?`, ref,
	).Scan(&fingerprint, &definition)
	if errors.Is(err, sql.ErrNoRows) {
		return template.WorkflowTemplate{}, fmt.Errorf("%w: %s", ErrWorkflowTemplateNotFound, ref)
	}
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("read current Researchflow workflow template %s: %w", ref, err)
	}
	var result template.WorkflowTemplate
	decoder := json.NewDecoder(strings.NewReader(definition))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("%w: decode %s: %v", ErrWorkflowTemplateCorrupt, ref, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return template.WorkflowTemplate{}, fmt.Errorf("%w: trailing content in %s", ErrWorkflowTemplateCorrupt, ref)
	}
	if result.Ref != ref {
		return template.WorkflowTemplate{}, fmt.Errorf("%w: stored identity does not match %s", ErrWorkflowTemplateCorrupt, ref)
	}
	actual, err := template.Fingerprint(result)
	if err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("%w: fingerprint %s: %v", ErrWorkflowTemplateCorrupt, ref, err)
	}
	if !validSHA256Fingerprint(fingerprint) || actual != fingerprint ||
		(result.Fingerprint != "" && result.Fingerprint != fingerprint) {
		return template.WorkflowTemplate{}, fmt.Errorf("%w: fingerprint mismatch for %s", ErrWorkflowTemplateCorrupt, ref)
	}
	if err := template.Validate(result, r.gates); err != nil {
		return template.WorkflowTemplate{}, fmt.Errorf("%w: validate %s: %v", ErrWorkflowTemplateCorrupt, ref, err)
	}
	result.Fingerprint = fingerprint
	return cloneStoredWorkflowTemplate(result), nil
}

// Publish replaces the current definition for ref. Existing Runs remain isolated
// because CreateRun persists its own resolved template snapshot.
func (r *MySQLTemplateRegistry) Publish(ctx context.Context, value template.WorkflowTemplate) error {
	if r == nil || r.db == nil {
		return errors.New("Researchflow Template Registry is not configured")
	}
	if !validRegistryIdentity(value.Ref) {
		return fmt.Errorf("%w: template ref is required", template.ErrInvalidTemplate)
	}
	if err := template.Validate(value, r.gates); err != nil {
		return err
	}
	fingerprint, err := template.Fingerprint(value)
	if err != nil {
		return fmt.Errorf("fingerprint Researchflow workflow template: %w", err)
	}
	if value.Fingerprint != "" && value.Fingerprint != fingerprint {
		return fmt.Errorf("%w: supplied template fingerprint does not match definition", ErrWorkflowTemplateCorrupt)
	}
	value = cloneStoredWorkflowTemplate(value)
	value.Fingerprint = fingerprint
	definition, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode Researchflow workflow template: %w", err)
	}
	updatedAt, err := readDatabaseUTC(r.db, ctx)
	if err != nil {
		return fmt.Errorf("read database time for template publication: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO researchflow_workflow_templates
		(template_ref, fingerprint, definition, updated_at)
		VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE fingerprint = VALUES(fingerprint),
		definition = VALUES(definition), updated_at = VALUES(updated_at)`,
		value.Ref, fingerprint, string(definition), formatResearchflowTimeValue(updatedAt))
	if err != nil {
		return fmt.Errorf("publish current Researchflow workflow template %s: %w", value.Ref, err)
	}
	return nil
}

func validRegistryIdentity(value string) bool {
	return strings.TrimSpace(value) != "" && strings.TrimSpace(value) == value && len(value) <= 255
}

func cloneStoredWorkflowTemplate(value template.WorkflowTemplate) template.WorkflowTemplate {
	value.Stages = append([]template.StageDefinition(nil), value.Stages...)
	sort.Slice(value.Stages, func(i, j int) bool { return value.Stages[i].Code < value.Stages[j].Code })
	for i := range value.Stages {
		value.Stages[i].Dependencies = append([]string(nil), value.Stages[i].Dependencies...)
		sort.Strings(value.Stages[i].Dependencies)
		value.Stages[i].Retry.RetryableReasonCodes = append([]string(nil), value.Stages[i].Retry.RetryableReasonCodes...)
		sort.Strings(value.Stages[i].Retry.RetryableReasonCodes)
	}
	return value
}
