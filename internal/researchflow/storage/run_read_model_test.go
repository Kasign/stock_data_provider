package storage

import (
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

func TestRunReadModelMapsDomainInsideStorageBoundary(t *testing.T) {
	local := time.Date(2026, 12, 2, 15, 0, 0, 123, time.FixedZone("UTC+8", 8*60*60))
	started := local.Add(time.Minute)
	run := domain.Run{
		Ref: "run_1", SchemaVersion: "1.0.0", Status: domain.RunCreated, Version: 2,
		SystemAsOf: local, DeadlineAt: local.Add(time.Hour), TemplateRef: "daily",
		TemplateVersion: "1.0.0", TemplateFingerprint: "fingerprint",
		InputSnapshotRefs: []string{}, CorrelationID: "corr_1", CreatedAt: local,
		StartedAt:         &started,
		TerminationReason: "",
	}
	stages := []domain.Stage{{
		Ref: "stage_1", RunRef: "run_1", Code: "quote", Status: domain.StageReady,
		Version: 1, AttemptNo: 3, Dependencies: nil, DiagnosticRefs: nil, ReasonCodes: []string{},
		CreatedAt: local,
	}}
	got := runReadModelFromDomain(run, stages)
	if got.Run.RunRef != "run_1" || got.Run.Status != string(domain.RunCreated) ||
		got.Stages[0].StageRef != "stage_1" || got.Stages[0].Status != string(domain.StageReady) || got.Stages[0].AttemptNo != 3 {
		t.Fatalf("identity/status mapping failed: %#v", got)
	}
	if got.Run.InputSnapshotRefs == nil || got.Stages[0].DependencyStageRefs == nil ||
		got.Stages[0].DiagnosticRefs == nil || got.Stages[0].ReasonCodes == nil {
		t.Fatal("nil Domain collections must become non-nil Application read collections")
	}
	if got.Run.StartedAt == nil || got.Run.StartedAt.Location() != time.UTC ||
		got.Run.SystemAsOf.Location() != time.UTC || got.Stages[0].CreatedAt.Location() != time.UTC {
		t.Fatal("all mapped timestamps must be normalized to UTC")
	}
	if got.Run.TerminationReason != nil || got.ResultSummary != nil {
		t.Fatal("empty termination reason and absent summary must map to null pointers")
	}
	got.Run.InputSnapshotRefs = append(got.Run.InputSnapshotRefs, "changed")
	if len(run.InputSnapshotRefs) != 0 {
		t.Fatal("read model must not share mutable slices with Domain")
	}
}

func TestRunReadModelMapsResultSummaryWithoutSharingMaps(t *testing.T) {
	summary := &domain.ResultSummary{
		StageOutcomes:     map[string]domain.StageStatus{"quote": domain.StageSucceeded},
		ExcludedStages:    []domain.ExcludedStage{{StageCode: "news", RuleVersion: "v1", ReasonCode: "not_applicable"}},
		RiskGateDecisions: map[string]string{"risk": "pass"},
	}
	got := resultSummaryReadModelFromDomain(summary)
	if got == nil || got.StageOutcomes["quote"] != string(domain.StageSucceeded) ||
		got.RiskGateDecisions["risk"] != "pass" || len(got.ExcludedStages) != 1 {
		t.Fatalf("result summary mapping lost values: %#v", got)
	}
	got.StageOutcomes["quote"] = "failed"
	got.RiskGateDecisions["risk"] = "blocked"
	if summary.StageOutcomes["quote"] != domain.StageSucceeded || summary.RiskGateDecisions["risk"] != "pass" {
		t.Fatal("read model must not share mutable maps with Domain")
	}
	if got.MissingStageCodes == nil || got.ReasonCodes == nil || got.BlockedStageCodes == nil {
		t.Fatal("summary collections must be non-nil")
	}
}
