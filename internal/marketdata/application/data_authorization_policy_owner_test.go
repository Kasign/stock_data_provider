package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/platform/security"
)

type dataPolicyOwnerRepositoryFake struct {
	current    authorization.CurrentPolicy
	saved      []authorization.PolicyRecord
	err        error
	resolveErr error
}

func (fake *dataPolicyOwnerRepositoryFake) SaveDataAuthorizationPolicy(
	_ context.Context, record authorization.PolicyRecord,
) error {
	if fake.err != nil {
		return fake.err
	}
	fake.saved = append(fake.saved, record)
	policy, err := authorization.DecodePolicyRecord(record)
	if err != nil {
		return err
	}
	fake.current = authorization.CurrentPolicy{Record: record, Policy: policy}
	return nil
}

func (fake *dataPolicyOwnerRepositoryFake) ResolveCurrentDataAuthorizationPolicy(context.Context) (authorization.CurrentPolicy, error) {
	if fake.resolveErr != nil {
		return authorization.CurrentPolicy{}, fake.resolveErr
	}
	if fake.err != nil {
		return authorization.CurrentPolicy{}, fake.err
	}
	return fake.current, nil
}

func dataPolicyOwnerContext(t *testing.T, method security.AuthMethod) context.Context {
	t.Helper()
	principal := security.Principal{
		Kind: security.IdentityOwner, AuthMethod: method, Subject: "owner",
	}
	if method == security.AuthMethodOwnerBearer {
		principal.Scopes = []string{security.ScopePlatformAdmin}
	}
	ctx, err := security.WithPrincipal(context.Background(), principal)
	if err != nil {
		t.Fatal(err)
	}
	return ctx
}

func validDataAccessPolicy(now time.Time) authorization.DataAccessPolicy {
	return authorization.DataAccessPolicy{
		Status:          authorization.PolicyApproved,
		AllowedSubjects: []string{"principal:service:quant"},
		AllowedPurposes: []string{"quant_analysis"},
		RequiredScopes:  []string{"data:read"},
		EffectiveAt:     now.Add(-time.Minute).UTC(),
	}
}

func TestDataAuthorizationPolicyOwnerSavesCurrentPolicy(t *testing.T) {
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	repository := &dataPolicyOwnerRepositoryFake{}
	owner, err := NewDataAuthorizationPolicyOwner(repository)
	if err != nil {
		t.Fatal(err)
	}
	owner.now = func() time.Time { return now }
	ctx := dataPolicyOwnerContext(t, security.AuthMethodOwnerSession)

	current, err := owner.Save(ctx, validDataAccessPolicy(now))
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if current.Policy.Status != authorization.PolicyApproved {
		t.Fatalf("unexpected current policy: %+v", current)
	}
	sum := sha256.Sum256(repository.saved[0].Payload)
	if repository.saved[0].PayloadHash != hex.EncodeToString(sum[:]) {
		t.Fatal("saved policy payload hash mismatch")
	}

	nextPolicy := validDataAccessPolicy(now)
	nextPolicy.AllowedSubjects = []string{"principal:service:researchflow"}
	current, err = owner.Save(ctx, nextPolicy)
	if err != nil {
		t.Fatalf("Save() overwrite error = %v", err)
	}
	if current.Policy.AllowedSubjects[0] != "principal:service:researchflow" {
		t.Fatalf("overwrite did not replace current policy: %+v", current)
	}
}

func TestDataAuthorizationPolicyOwnerDistinguishesUnpublishedPolicy(t *testing.T) {
	repository := &dataPolicyOwnerRepositoryFake{
		resolveErr: app.ErrDataAuthorizationPolicyNotPublished,
	}
	owner, err := NewDataAuthorizationPolicyOwner(repository)
	if err != nil {
		t.Fatal(err)
	}
	_, err = owner.Current(dataPolicyOwnerContext(t, security.AuthMethodOwnerSession))
	if !errors.Is(err, ErrDataPolicyNotPublished) {
		t.Fatalf("Current() error = %v, want policy-not-published", err)
	}
}

func TestDataAuthorizationPolicyOwnerRejectsNonSessionIdentity(t *testing.T) {
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	repository := &dataPolicyOwnerRepositoryFake{}
	owner, err := NewDataAuthorizationPolicyOwner(repository)
	if err != nil {
		t.Fatal(err)
	}
	owner.now = func() time.Time { return now }
	policy := validDataAccessPolicy(now)
	if _, err := owner.Save(dataPolicyOwnerContext(t, security.AuthMethodOwnerBearer), policy); !errors.Is(err, ErrDataPolicyOwnerDenied) {
		t.Fatalf("Save() Owner Bearer error = %v, want Owner Session denial", err)
	}
}

func TestDataAuthorizationPolicyOwnerRejectsInvalidPolicy(t *testing.T) {
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	repository := &dataPolicyOwnerRepositoryFake{}
	owner, err := NewDataAuthorizationPolicyOwner(repository)
	if err != nil {
		t.Fatal(err)
	}
	owner.now = func() time.Time { return now }
	policy := validDataAccessPolicy(now)
	policy.AllowedSubjects = nil
	if _, err := owner.Save(dataPolicyOwnerContext(t, security.AuthMethodOwnerSession), policy); !errors.Is(err, ErrDataPolicyInvalidChange) {
		t.Fatalf("Save() invalid policy error = %v, want invalid change", err)
	}
}

func TestDataAuthorizationPolicyOwnerReturnsUnavailableWhenStoreFails(t *testing.T) {
	repository := &dataPolicyOwnerRepositoryFake{err: errors.New("database unavailable")}
	owner, err := NewDataAuthorizationPolicyOwner(repository)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	owner.now = func() time.Time { return now }
	if _, err := owner.Save(dataPolicyOwnerContext(t, security.AuthMethodOwnerSession), validDataAccessPolicy(now)); !errors.Is(err, ErrDataPolicyOwnerUnavailable) {
		t.Fatalf("Save() store error = %v, want unavailable", err)
	}
}
