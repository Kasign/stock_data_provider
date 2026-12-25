package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
)

type dataAuthorizedDailyBarsBacktestRepositoryFake struct {
	decision app.DataAuthorizationDecision
	current  authorization.CurrentPolicy
	snapshot app.DailyBarsBacktestSnapshot
	err      error
}

func (f dataAuthorizedDailyBarsBacktestRepositoryFake) ReadDataAuthorizedDailyBarsBacktestSnapshot(
	context.Context, string, string,
) (app.DataAuthorizationDecision, app.DailyBarsBacktestSnapshot, authorization.CurrentPolicy, error) {
	return f.decision, f.snapshot, f.current, f.err
}

func TestAuthorizedDailyBarsBacktestSnapshotReaderRejectsAnotherPrincipal(t *testing.T) {
	now := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	_, policyStore, _ := newDataAuthorizationTestOwner(t, now)
	const snapshotRef = "data_snapshot:sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const authorizationRef = "data_authorization:test-ref"
	refJSON, err := json.Marshal(dataAuthorizationRef{
		SchemaVersion: "1.0.0", AuthorizationRef: authorizationRef, PolicyOwner: "data",
		PolicyVersion: policyStore.current.Version.PolicyVersion, Decision: "allowed",
		PurposeCode: "quant_analysis", ContentLevel: "full",
		SubjectRef: "principal:service:another-service", ResourceRef: snapshotRef,
		DecidedAt: now.Format(time.RFC3339Nano), Conditions: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	policySnapshotJSON, err := json.Marshal(authorizedDataPolicySnapshot{
		SchemaVersion: "1.0.0", SnapshotRef: policyStore.current.Version.PolicyVersion,
		Policies: []dataAuthorizationPolicyRecord{{
			PolicyType:    authorization.DataAccessPolicyType,
			PolicyRef:     authorization.DailyBarsV2PolicyRef,
			PolicyVersion: policyStore.current.Version.PolicyVersion,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewAuthorizedDailyBarsBacktestSnapshotReader(dataAuthorizedDailyBarsBacktestRepositoryFake{
		decision: app.DataAuthorizationDecision{AuthorizationRef: refJSON, PolicySnapshot: policySnapshotJSON},
		current:  policyStore.current,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = reader.Read(dataAuthorizationPrincipalContext(t), snapshotRef, authorizationRef, "quant_analysis")
	if !errors.Is(err, ErrDataAuthorizationDenied) {
		t.Fatalf("reader error = %v, want principal mismatch to be denied", err)
	}
}
