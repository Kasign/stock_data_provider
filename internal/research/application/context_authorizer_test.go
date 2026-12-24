package application

import (
	"context"
	"errors"
	"testing"
	"time"

	researchcontext "example.com/stock-analysis-flow/internal/research/context"
	researchevidence "example.com/stock-analysis-flow/internal/research/evidence"
)

type evidenceContextRepositoryFake struct {
	record researchevidence.Evidence
	err    error
	get    int
}

func (f *evidenceContextRepositoryFake) Append(context.Context, researchevidence.Evidence) error {
	return nil
}

func (f *evidenceContextRepositoryFake) Get(context.Context, string) (researchevidence.Evidence, error) {
	f.get++
	return f.record, f.err
}

type evidenceContextAuthorizerFake struct {
	calls  int
	err    error
	caller string
}

func (f *evidenceContextAuthorizerFake) AuthorizeEvidence(_ context.Context, caller string, _ researchevidence.PurposeCode, _ researchevidence.Evidence) error {
	f.calls++
	f.caller = caller
	return f.err
}

func validEvidenceContextForAuthorizationTest(systemAsOf time.Time) researchcontext.Context {
	return researchcontext.Context{
		SchemaVersion:  researchcontext.SchemaVersion,
		ContextID:      "ctx-1",
		ContextVersion: 1,
		SystemAsOf:     systemAsOf,
		SectionRefs: []researchcontext.SectionRef{{
			SectionID:      "news",
			SectionVersion: "1.0.0",
			SourceOwner:    researchcontext.SourceOwnerNews,
			EvidenceRefs:   []string{"ev-1"},
			Included:       true,
			SystemAsOf:     systemAsOf,
		}},
		IncludedSections: []string{"news"},
	}
}

func TestNewEvidenceContextAuthorizerRequiresCompleteDependencies(t *testing.T) {
	if _, err := NewEvidenceContextAuthorizer("service:researchflow", nil, nil); err == nil {
		t.Fatal("Context Authorizer accepted missing dependencies")
	}
	if _, err := NewEvidenceContextAuthorizer(" ", &evidenceContextRepositoryFake{}, &evidenceContextAuthorizerFake{}); err == nil {
		t.Fatal("Context Authorizer accepted an invalid trusted CallerRef")
	}
}

func TestEvidenceContextAuthorizerRechecksIncludedEvidence(t *testing.T) {
	now := time.Now().UTC()
	repository := &evidenceContextRepositoryFake{record: researchevidence.Evidence{EvidenceID: "ev-1", SystemAsOf: now}}
	authorizer := &evidenceContextAuthorizerFake{}
	subject, err := NewEvidenceContextAuthorizer("service:researchflow", repository, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	if err := subject.AuthorizeContext(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, validEvidenceContextForAuthorizationTest(now)); err != nil {
		t.Fatalf("AuthorizeContext() error = %v", err)
	}
	if repository.get != 1 || authorizer.calls != 1 || authorizer.caller != "service:researchflow" {
		t.Fatalf("evidence authorization was not rechecked: get=%d calls=%d caller=%s", repository.get, authorizer.calls, authorizer.caller)
	}
}

func TestEvidenceContextAuthorizerRejectsUntrustedCaller(t *testing.T) {
	now := time.Now().UTC()
	repository := &evidenceContextRepositoryFake{record: researchevidence.Evidence{EvidenceID: "ev-1", SystemAsOf: now}}
	authorizer := &evidenceContextAuthorizerFake{}
	subject, err := NewEvidenceContextAuthorizer("service:researchflow", repository, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	err = subject.AuthorizeContext(context.Background(), "untrusted", researchevidence.PurposeResearchAnalysis, validEvidenceContextForAuthorizationTest(now))
	if err == nil || !errors.Is(err, ErrEvidenceContextAccessDenied) {
		t.Fatalf("untrusted caller error = %v, want access denied", err)
	}
	if authorizer.calls != 0 {
		t.Fatal("untrusted caller reached Evidence authorization")
	}
}

func TestEvidenceContextAuthorizerRejectsNonNewsSection(t *testing.T) {
	now := time.Now().UTC()
	value := validEvidenceContextForAuthorizationTest(now)
	value.SectionRefs[0].SourceOwner = researchcontext.SourceOwnerQuant
	subject, err := NewEvidenceContextAuthorizer(
		"service:researchflow",
		&evidenceContextRepositoryFake{record: researchevidence.Evidence{EvidenceID: "ev-1", SystemAsOf: now}},
		&evidenceContextAuthorizerFake{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := subject.AuthorizeContext(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, value); err == nil {
		t.Fatal("non-News section must fail closed")
	}
}

func TestEvidenceContextAuthorizerRejectsEvidenceAuthorizationFailure(t *testing.T) {
	now := time.Now().UTC()
	subject, err := NewEvidenceContextAuthorizer(
		"service:researchflow",
		&evidenceContextRepositoryFake{record: researchevidence.Evidence{EvidenceID: "ev-1", SystemAsOf: now}},
		&evidenceContextAuthorizerFake{
			err: NewAuthorizationError(AuthorizationDenied, errors.New("revoked")),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := subject.AuthorizeContext(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, validEvidenceContextForAuthorizationTest(now)); err == nil {
		t.Fatal("revoked Evidence authorization must fail closed")
	}
}

func TestEvidenceContextAuthorizerAcceptsEquivalentZeroOffsetLocation(t *testing.T) {
	zeroOffset := time.FixedZone("UTC+0", 0)
	now := time.Date(2026, 11, 9, 7, 0, 0, 0, zeroOffset)
	repository := &evidenceContextRepositoryFake{record: researchevidence.Evidence{EvidenceID: "ev-1", SystemAsOf: now}}
	authorizer := &evidenceContextAuthorizerFake{}
	subject, err := NewEvidenceContextAuthorizer("service:researchflow", repository, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	if err := subject.AuthorizeContext(context.Background(), "service:researchflow", researchevidence.PurposeResearchAnalysis, validEvidenceContextForAuthorizationTest(now)); err != nil {
		t.Fatalf("equivalent UTC instant must be accepted: %v", err)
	}
}
