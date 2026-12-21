package storage

import (
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

// runReadModelFromDomain 是 Researchflow Storage Adapter 内唯一的 Domain
// 到 Application Read Model 映射入口。Domain 实体不离开模块内部。
func runReadModelFromDomain(run domain.Run, stages []domain.Stage) application.RunReadModel {
	out := application.RunReadModel{
		Run: application.RunSnapshot{
			SchemaVersion:        run.SchemaVersion,
			RunRef:               run.Ref,
			Status:               string(run.Status),
			Version:              run.Version,
			SystemAsOf:           run.SystemAsOf.UTC(),
			DeadlineAt:           run.DeadlineAt.UTC(),
			TemplateRef:          run.TemplateRef,
			TemplateVersion:      run.TemplateVersion,
			TemplateFingerprint:  run.TemplateFingerprint,
			InputSnapshotRefs:    readModelStrings(run.InputSnapshotRefs),
			ResultSummaryRef:     readModelStringPointer(run.ResultSummaryRef),
			ResultRef:            readModelStringPointer(run.ResultRef),
			OriginatingRequestID: readModelStringPointer(run.OriginatingRequestID),
			CorrelationID:        run.CorrelationID,
			TerminationReason:    readModelStringPointerFromString(run.TerminationReason),
			CreatedAt:            run.CreatedAt.UTC(),
			StartedAt:            readModelTimePointer(run.StartedAt),
			FinishedAt:           readModelTimePointer(run.FinishedAt),
		},
		Stages:        make([]application.StageSnapshot, 0, len(stages)),
		ResultSummary: resultSummaryReadModelFromDomain(run.ResultSummary),
	}
	for _, stage := range stages {
		out.Stages = append(out.Stages, application.StageSnapshot{
			SchemaVersion:       "1.0.0",
			StageRef:            stage.Ref,
			RunRef:              stage.RunRef,
			StageCode:           stage.Code,
			AttemptNo:           stage.AttemptNo,
			Status:              string(stage.Status),
			Version:             stage.Version,
			Required:            stage.Required,
			DependencyStageRefs: readModelStrings(stage.Dependencies),
			RetryPolicyRef:      stage.RetryPolicyRef,
			RetryAt:             readModelTimePointer(stage.RetryAt),
			OutputRef:           readModelStringPointer(stage.OutputRef),
			QualitySummaryRef:   readModelStringPointer(stage.QualitySummaryRef),
			DiagnosticRefs:      readModelStrings(stage.DiagnosticRefs),
			ReasonCodes:         readModelStrings(stage.ReasonCodes),
			CreatedAt:           stage.CreatedAt.UTC(),
			StartedAt:           readModelTimePointer(stage.StartedAt),
			FinishedAt:          readModelTimePointer(stage.FinishedAt),
		})
	}
	return out
}

func resultSummaryReadModelFromDomain(value *domain.ResultSummary) *application.ResultSummarySnapshot {
	if value == nil {
		return nil
	}
	out := &application.ResultSummarySnapshot{
		StageOutcomes:       make(map[string]string, len(value.StageOutcomes)),
		ExcludedStages:      make([]application.ExcludedStageSnapshot, 0, len(value.ExcludedStages)),
		MissingStageCodes:   readModelStrings(value.MissingStageCodes),
		DegradedStageCodes:  readModelStrings(value.DegradedStageCodes),
		BlockedStageCodes:   readModelStrings(value.BlockedStageCodes),
		ReasonCodes:         readModelStrings(value.ReasonCodes),
		Coverage:            value.Coverage,
		QualityStatus:       value.QualityStatus,
		RiskGateDecisions:   make(map[string]string, len(value.RiskGateDecisions)),
		ActionabilityStatus: value.ActionabilityStatus,
	}
	for code, status := range value.StageOutcomes {
		out.StageOutcomes[code] = string(status)
	}
	for _, item := range value.ExcludedStages {
		out.ExcludedStages = append(out.ExcludedStages, application.ExcludedStageSnapshot{
			StageCode: item.StageCode, RuleVersion: item.RuleVersion, ReasonCode: item.ReasonCode,
		})
	}
	for code, decision := range value.RiskGateDecisions {
		out.RiskGateDecisions[code] = decision
	}
	return out
}

func readModelStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string{}, values...)
}

func readModelStringPointer(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func readModelStringPointerFromString(value string) *string {
	if value == "" {
		return nil
	}
	copy := value
	return &copy
}

func readModelTimePointer(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}
