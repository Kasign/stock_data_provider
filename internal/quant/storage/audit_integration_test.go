package storage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/application"
)

func TestMySQLAccessAuditorAppendsCompactReadDiagnostic(t *testing.T) {
	db := openQuantIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	auditor, err := NewMySQLAccessAuditor(db)
	if err != nil {
		t.Fatal(err)
	}
	event := application.AccessAuditEvent{
		RunRef:           "run_0123456789abcdef0123456789abcdef",
		SubjectRef:       "service:researchflow",
		ResourceRef:      "quant_result:sha256:" + strings.Repeat("a", 64),
		Decision:         "allowed",
		ReasonCode:       "result_read",
		AuthorizationRef: "researchflow:run_0123456789abcdef0123456789abcdef",
		OccurredAt:       time.Date(2026, 11, 20, 3, 0, 0, 123456789, time.UTC),
	}
	if err := auditor.RecordResultAccess(ctx, event); err != nil {
		t.Fatalf("RecordResultAccess: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM quant_access_audit WHERE resource_ref = ?", event.ResourceRef)
	})
	var runRef, subject, resource, decision, reason, authorizationRef, occurredAt string
	if err := db.QueryRowContext(ctx, `SELECT run_ref, subject_ref, resource_ref, decision, reason_code, authorization_ref, occurred_at
		FROM quant_access_audit WHERE resource_ref = ?`, event.ResourceRef).
		Scan(&runRef, &subject, &resource, &decision, &reason, &authorizationRef, &occurredAt); err != nil {
		t.Fatal(err)
	}
	if runRef != event.RunRef || subject != event.SubjectRef || resource != event.ResourceRef ||
		decision != event.Decision || reason != event.ReasonCode ||
		authorizationRef != event.AuthorizationRef || occurredAt != event.OccurredAt.Format(time.RFC3339Nano) {
		t.Fatalf("persisted audit event mismatch: run=%q subject=%q resource=%q decision=%q reason=%q", runRef, subject, resource, decision, reason)
	}
}

func TestMySQLAccessAuditorRejectsInvalidEventAndCancellation(t *testing.T) {
	db := openQuantIntegrationDB(t)
	auditor, err := NewMySQLAccessAuditor(db)
	if err != nil {
		t.Fatal(err)
	}
	valid := application.AccessAuditEvent{
		RunRef:      "run_abcdef0123456789abcdef0123456789",
		SubjectRef:  "service:researchflow",
		ResourceRef: "quant_result:sha256:" + strings.Repeat("b", 64),
		Decision:    "denied",
		ReasonCode:  "result_not_associated_with_run",
		OccurredAt:  time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC),
	}
	missingRun := valid
	missingRun.RunRef = ""
	if err := auditor.RecordResultAccess(context.Background(), missingRun); !errors.Is(err, ErrInvalidAuditEvent) {
		t.Fatalf("missing RunRef error = %v", err)
	}
	invalid := valid
	invalid.Decision = "conditional"
	if err := auditor.RecordResultAccess(context.Background(), invalid); !errors.Is(err, ErrInvalidAuditEvent) {
		t.Fatalf("invalid decision error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := auditor.RecordResultAccess(ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled audit error = %v", err)
	}
}
