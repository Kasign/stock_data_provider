package application

import (
	"context"
	"encoding/json"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

// CreateRunCommand 是 Researchflow Application 接收的创建用例输入。
// HTTP 与其他跨层调用方不需要依赖 Domain 命令类型。
type CreateRunCommand struct {
	SchemaVersion     string
	IdempotencyKey    string
	TemplateRef       string
	TemplateVersion   string
	InputSnapshotRefs []string
	Parameters        json.RawMessage
}

func (command CreateRunCommand) domainCommand() domain.CreateRunCommand {
	var inputSnapshotRefs []string
	if command.InputSnapshotRefs != nil {
		inputSnapshotRefs = make([]string, len(command.InputSnapshotRefs))
		copy(inputSnapshotRefs, command.InputSnapshotRefs)
	}
	return domain.CreateRunCommand{
		SchemaVersion:     command.SchemaVersion,
		IdempotencyKey:    command.IdempotencyKey,
		TemplateRef:       command.TemplateRef,
		TemplateVersion:   command.TemplateVersion,
		InputSnapshotRefs: inputSnapshotRefs,
		Parameters:        append(json.RawMessage(nil), command.Parameters...),
	}
}

// CreateRun executes the Application command. Domain command conversion stays
// inside the Application boundary and is not exposed to Server or HTTP callers.
func (s *CreateRunService) CreateRun(ctx context.Context, command CreateRunCommand) (CreateRunResult, error) {
	return s.createRunDomain(ctx, command.domainCommand())
}
