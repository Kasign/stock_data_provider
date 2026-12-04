package bootstrap

import (
	"context"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/notification/template"
)

// defaultTemplateDefinitions 是随 Notification 首次启用发布的基础文本模板。
// 模板只展示事件标识、状态和时间，不把整个事件 Payload 展开到通知渠道。
func defaultTemplateDefinitions() []template.Definition {
	return []template.Definition{
		{
			TemplateID: "researchflow-run-terminal", Version: 1,
			EventType: "researchflow.run.terminal", SchemaVersion: "1.0.0",
			Format:       template.FormatText,
			BodyTemplate: "Researchflow run {{.run_ref}} finished with status {{.status}} at {{.finished_at}}.",
			VariableBindings: map[string]string{
				"run_ref": "/run_ref", "status": "/status", "finished_at": "/finished_at",
			},
		},
		{
			TemplateID: "research-event-lifecycle", Version: 1,
			EventType: "research.event.lifecycle_changed", SchemaVersion: "1.0.0",
			Format:       template.FormatText,
			BodyTemplate: "Research event {{.research_event_ref}} changed to {{.current_state}} (version {{.event_version}}) at {{.changed_at}}.",
			VariableBindings: map[string]string{
				"research_event_ref": "/research_event_ref",
				"current_state":      "/current_state",
				"event_version":      "/event_version",
				"changed_at":         "/changed_at",
			},
		},
		{
			TemplateID: "quant-risk-decision-changed", Version: 1,
			EventType: "quant.risk_decision.changed", SchemaVersion: "1.0.0",
			Format:       template.FormatText,
			BodyTemplate: "Risk decision {{.decision_id}} changed to {{.current_status}} under rule set {{.rule_set_version}} at {{.evaluated_at}}.",
			VariableBindings: map[string]string{
				"decision_id":      "/decision_id",
				"current_status":   "/current_status",
				"rule_set_version": "/rule_set_version",
				"evaluated_at":     "/evaluated_at",
			},
		},
	}
}

// publishInitialTemplates publishes immutable version-1 templates idempotently.
// A pre-existing different definition is a hard startup error; no version is overwritten.
func publishInitialTemplates(
	ctx context.Context,
	repository template.Repository,
	limits template.Limits,
) error {
	if ctx == nil || repository == nil {
		return errors.New("notification bootstrap: initial template publisher is unavailable")
	}
	if err := limits.Validate(); err != nil {
		return err
	}
	for _, definition := range defaultTemplateDefinitions() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := template.ValidateDefinition(definition, limits); err != nil {
			return fmt.Errorf("notification bootstrap: invalid initial template %s/%d: %w", definition.TemplateID, definition.Version, err)
		}
		expectedDigest, err := template.DefinitionDigest(definition)
		if err != nil {
			return fmt.Errorf("notification bootstrap: digest initial template %s/%d: %w", definition.TemplateID, definition.Version, err)
		}
		storedDigest, _, err := repository.Create(ctx, definition)
		if err != nil {
			return fmt.Errorf("notification bootstrap: publish initial template %s/%d: %w", definition.TemplateID, definition.Version, err)
		}
		if storedDigest != expectedDigest {
			return fmt.Errorf("notification bootstrap: initial template %s/%d digest mismatch", definition.TemplateID, definition.Version)
		}
	}
	return nil
}
