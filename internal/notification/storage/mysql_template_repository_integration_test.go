package storage

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/template"
)

func TestNotificationMariaDBTemplateRepositoryIntegration(t *testing.T) {
	dsn := os.Getenv("NOTIFICATION_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NOTIFICATION_MARIADB_TEST_DSN to run Notification MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := openNotificationIntegrationDB(t, ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB through Platform Storage: %v", err)
	}
	defer db.Close()
	if err := initializeNotificationSchema(ctx, db); err != nil {
		t.Fatalf("apply Notification migrations: %v", err)
	}
	limits := template.Limits{MaxTemplateBytes: 8192, MaxOutputBytes: 8192, MaxPayloadDepth: 16}
	repository, err := NewMySQLTemplateRepository(db, limits)
	if err != nil {
		t.Fatal(err)
	}
	definition := template.Definition{
		TemplateID:       fmt.Sprintf("template-%d", time.Now().UnixNano()),
		EventType:        "quant.risk_decision.changed",
		Format:           template.FormatText,
		SubjectTemplate:  "Risk {{.status}}",
		BodyTemplate:     "Decision: {{.message}}",
		VariableBindings: map[string]string{"status": "/status", "message": "/message"},
	}
	digest, duplicate, err := repository.Save(ctx, definition)
	if err != nil || duplicate || digest == "" {
		t.Fatalf("save template: digest=%q duplicate=%v err=%v", digest, duplicate, err)
	}
	repeatedDigest, duplicate, err := repository.Save(ctx, definition)
	if err != nil || !duplicate || repeatedDigest != digest {
		t.Fatalf("identical save must be idempotent: digest=%q duplicate=%v err=%v", repeatedDigest, duplicate, err)
	}
	changed := definition
	changed.BodyTemplate = "Changed: {{.message}}"
	changedDigest, duplicate, err := repository.Save(ctx, changed)
	if err != nil || duplicate || changedDigest == digest {
		t.Fatalf("changed current template must overwrite: digest=%q duplicate=%v err=%v", changedDigest, duplicate, err)
	}
	loaded, loadedDigest, found, err := repository.Get(ctx, definition.TemplateID)
	if err != nil || !found || loadedDigest != changedDigest || loaded.BodyTemplate != changed.BodyTemplate {
		t.Fatalf("load current template: found=%v definition=%+v digest=%q err=%v", found, loaded, loadedDigest, err)
	}
	loaded.VariableBindings["message"] = "/tampered"
	reloaded, _, found, err := repository.Get(ctx, definition.TemplateID)
	if err != nil || !found || reloaded.VariableBindings["message"] != "/message" {
		t.Fatalf("returned bindings must not mutate persisted snapshot: %+v err=%v", reloaded, err)
	}
	if _, _, found, err := repository.Get(ctx, definition.TemplateID+"-missing"); err != nil || found {
		t.Fatalf("missing template should return found=false: found=%v err=%v", found, err)
	}

	other := definition
	other.TemplateID = definition.TemplateID + "-next"
	if _, duplicate, err := repository.Save(ctx, other); err != nil || duplicate {
		t.Fatalf("save second template: duplicate=%v err=%v", duplicate, err)
	}
	idsFirst, cursor, complete, err := repository.ListIDsPage(ctx, "", 1)
	if err != nil || complete || len(idsFirst) != 1 || idsFirst[0] != definition.TemplateID || cursor != definition.TemplateID {
		t.Fatalf("first template page: ids=%+v cursor=%q complete=%v err=%v", idsFirst, cursor, complete, err)
	}
	idsSecond, _, complete, err := repository.ListIDsPage(ctx, cursor, 1)
	if err != nil || !complete || len(idsSecond) != 1 || idsSecond[0] != other.TemplateID {
		t.Fatalf("second template page: ids=%+v complete=%v err=%v", idsSecond, complete, err)
	}

	if _, err := db.ExecContext(ctx, `UPDATE notification_templates
		SET body_template = ? WHERE template_id = ?`,
		"Tampered: {{.message}}", definition.TemplateID); err != nil {
		t.Fatalf("tamper persisted template fixture: %v", err)
	}
	if _, _, found, err := repository.Get(ctx, definition.TemplateID); err == nil || found {
		t.Fatalf("tampered template snapshot must fail digest validation: found=%v err=%v", found, err)
	}
}
