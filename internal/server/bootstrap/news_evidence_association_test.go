package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
)

const (
	newsAssociationTestRunRef                    = "run:researchflow:news-001"
	newsAssociationTestNewsID                    = "news:sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newsAssociationUnrelatedNewsID               = "news:sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	newsAssociationTestOutputRef                 = "stage_output:sha256:1111111111111111111111111111111111111111111111111111111111111111"
	newsAssociationTestQualityRef                = "stage_output:sha256:2222222222222222222222222222222222222222222222222222222222222222"
	newsAssociationTestPrepareEvidenceStageRef    = "stage:news.prepare_evidence"
)

type newsAssociationRunReaderStub struct {
	stages []newsapp.RunEvidenceStage
	err    error
	calls  int
}

func (stub *newsAssociationRunReaderStub) GetRunEvidenceStages(_ context.Context, _ string) ([]newsapp.RunEvidenceStage, error) {
	stub.calls++
	return append([]newsapp.RunEvidenceStage(nil), stub.stages...), stub.err
}

type newsAssociationOutputReaderStub struct {
	content      json.RawMessage
	err          error
	calls        int
	expectations []newsapp.EvidenceOutputExpectation
}

func (stub *newsAssociationOutputReaderStub) ReadEvidenceOutput(
	_ context.Context,
	_ string,
	expectation newsapp.EvidenceOutputExpectation,
) (newsapp.EvidenceOutputResource, error) {
	stub.calls++
	stub.expectations = append(stub.expectations, expectation)
	if stub.err != nil {
		return newsapp.EvidenceOutputResource{}, stub.err
	}
	if expectation.PayloadValidator == nil || expectation.QualitySummaryValidator == nil {
		return newsapp.EvidenceOutputResource{}, errors.New("missing production output validators")
	}
	if err := expectation.PayloadValidator(stub.content); err != nil {
		return newsapp.EvidenceOutputResource{}, err
	}
	return newsapp.EvidenceOutputResource{Content: append([]byte(nil), stub.content...)}, nil
}

func newsAssociationStage(runRef, code, status string) newsapp.RunEvidenceStage {
	outputRef, qualityRef := newsAssociationTestOutputRef, newsAssociationTestQualityRef
	return newsapp.RunEvidenceStage{
		Ref: newsAssociationTestPrepareEvidenceStageRef, RunRef: runRef, Code: code, Status: status,
		OutputRef: &outputRef, QualitySummaryRef: &qualityRef,
	}
}

func newsAssociationPreparedEvidencePayload(t *testing.T, newsIDs ...string) json.RawMessage {
	t.Helper()
	output := newsstage.PreparedEvidenceOutput{
		Status: "success", NewsIDs: newsIDs, FeedNewsCount: 0, SearchStatus: "success",
		SearchFailureCode: "", SearchOutcomes: []newsstage.PreparedProviderOutcome{},
		SearchCandidateCount: len(newsIDs), SearchIngestedCount: len(newsIDs),
		SearchIngestFailedCount: 0, Diagnostics: []string{},
	}
	payload, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := newsstage.ValidatePreparedEvidencePayload(payload); err != nil {
		t.Fatalf("News Prepare Evidence fixture does not pass the production Validator: %v", err)
	}
	return payload
}

func newsAssociationVerifier(
	stages []newsapp.RunEvidenceStage,
	content json.RawMessage,
) (newsapp.RunEvidenceAssociationVerifier, *newsAssociationOutputReaderStub, error) {
	outputs := &newsAssociationOutputReaderStub{content: content}
	verifier, err := newsmodulebootstrap.NewRunEvidenceAssociationVerifier(
		&newsAssociationRunReaderStub{stages: stages}, outputs,
	)
	return verifier, outputs, err
}

func TestNewsEvidenceAssociationMatchesFeedOutput(t *testing.T) {
	payload := newsAssociationPreparedEvidencePayload(t, "news:0001", newsAssociationTestNewsID)
	stage := newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsPrepareEvidenceStageCode, "succeeded")
	verifier, outputs, err := newsAssociationVerifier([]newsapp.RunEvidenceStage{stage}, payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.VerifyEvidenceAssociation(context.Background(), newsAssociationTestRunRef, newsapp.GetEvidenceRequest{NewsID: newsAssociationTestNewsID}); err != nil {
		t.Fatalf("same-Run evidence association must succeed: %v", err)
	}
	if outputs.calls != 1 {
		t.Fatalf("Stage Output reads = %d, want 1", outputs.calls)
	}
	expectation := outputs.expectations[0]
	if expectation.StageCode != newsmodulebootstrap.NewsPrepareEvidenceStageCode ||
		expectation.OutputType != newsstage.PrepareEvidenceOutputType ||
		expectation.SchemaVersion != newsstage.PrepareEvidenceSchemaVersion ||
		expectation.PayloadSchemaRef != newsstage.PrepareEvidencePayloadSchemaRef ||
		expectation.QualitySummarySchemaRef != newsstage.PrepareEvidenceQualitySummarySchemaRef ||
		expectation.ExpectedStageRef != newsAssociationTestPrepareEvidenceStageRef ||
		expectation.ExpectedOutputRef != newsAssociationTestOutputRef ||
		expectation.ExpectedQualitySummaryRef != newsAssociationTestQualityRef {
		t.Fatalf("News association expectation drifted from persisted output contract: %+v", expectation)
	}
}

func TestNewsEvidenceAssociationRejectsUnrelatedOrMissingStage(t *testing.T) {
	payload := newsAssociationPreparedEvidencePayload(t, newsAssociationTestNewsID)
	cases := []struct {
		name     string
		stages   []newsapp.RunEvidenceStage
		newsID   string
		wantRead int
	}{
		{"different news id", []newsapp.RunEvidenceStage{newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsPrepareEvidenceStageCode, "succeeded")}, newsAssociationUnrelatedNewsID, 1},
		{"run has no evidence stage", []newsapp.RunEvidenceStage{newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsSearchStageCode, "succeeded")}, newsAssociationTestNewsID, 0},
		{"news stage did not succeed", []newsapp.RunEvidenceStage{newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsPrepareEvidenceStageCode, "failed")}, newsAssociationTestNewsID, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verifier, outputs, err := newsAssociationVerifier(tc.stages, payload)
			if err != nil {
				t.Fatal(err)
			}
			err = verifier.VerifyEvidenceAssociation(context.Background(), newsAssociationTestRunRef, newsapp.GetEvidenceRequest{NewsID: tc.newsID})
			if !errors.Is(err, newsapp.ErrEvidenceAssociationNotFound) {
				t.Fatalf("error = %v, want ErrEvidenceAssociationNotFound", err)
			}
			if outputs.calls != tc.wantRead {
				t.Fatalf("Stage Output reads = %d, want %d", outputs.calls, tc.wantRead)
			}
		})
	}
}

func TestNewsEvidenceAssociationFailsClosedOnInconsistentEvidence(t *testing.T) {
	payload := newsAssociationPreparedEvidencePayload(t, newsAssociationTestNewsID)
	valid := newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsPrepareEvidenceStageCode, "succeeded")
	noOutput := valid
	noOutput.OutputRef = nil
	noQuality := valid
	noQuality.QualitySummaryRef = nil
	foreign := newsAssociationStage("run:researchflow:other", newsmodulebootstrap.NewsPrepareEvidenceStageCode, "succeeded")
	cases := []struct {
		name   string
		stages []newsapp.RunEvidenceStage
	}{
		{"succeeded stage without output ref", []newsapp.RunEvidenceStage{noOutput}},
		{"succeeded stage without quality ref", []newsapp.RunEvidenceStage{noQuality}},
		{"duplicate stage code", []newsapp.RunEvidenceStage{valid, valid}},
		{"stage belongs to another run", []newsapp.RunEvidenceStage{foreign}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verifier, _, err := newsAssociationVerifier(tc.stages, payload)
			if err != nil {
				t.Fatal(err)
			}
			err = verifier.VerifyEvidenceAssociation(context.Background(), newsAssociationTestRunRef, newsapp.GetEvidenceRequest{NewsID: newsAssociationTestNewsID})
			if !errors.Is(err, newsapp.ErrEvidenceAssociationIntegrity) {
				t.Fatalf("error = %v, want fail-closed ErrEvidenceAssociationIntegrity", err)
			}
		})
	}
}

func TestNewsEvidenceAssociationPropagatesReadFailures(t *testing.T) {
	payload := newsAssociationPreparedEvidencePayload(t, newsAssociationTestNewsID)
	outputs := &newsAssociationOutputReaderStub{content: payload, err: errors.New("Stage Output unavailable")}
	verifier, err := newsmodulebootstrap.NewRunEvidenceAssociationVerifier(
		&newsAssociationRunReaderStub{stages: []newsapp.RunEvidenceStage{
			newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsPrepareEvidenceStageCode, "succeeded"),
		}}, outputs,
	)
	if err != nil {
		t.Fatal(err)
	}
	err = verifier.VerifyEvidenceAssociation(context.Background(), newsAssociationTestRunRef, newsapp.GetEvidenceRequest{NewsID: newsAssociationTestNewsID})
	if err == nil || errors.Is(err, newsapp.ErrEvidenceAssociationNotFound) {
		t.Fatalf("read failure must propagate, not degrade to not-found: %v", err)
	}
}

func TestNewsEvidenceAssociationRejectsInvalidArgumentsAndRunReadFailure(t *testing.T) {
	payload := newsAssociationPreparedEvidencePayload(t, newsAssociationTestNewsID)
	for _, runRef := range []string{"", "  ", newsAssociationTestRunRef + " ", " " + newsAssociationTestRunRef} {
		verifier, outputs, err := newsAssociationVerifier([]newsapp.RunEvidenceStage{
			newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsPrepareEvidenceStageCode, "succeeded"),
		}, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifier.VerifyEvidenceAssociation(context.Background(), runRef, newsapp.GetEvidenceRequest{NewsID: newsAssociationTestNewsID}); err == nil {
			t.Fatalf("invalid runRef %q must be rejected", runRef)
		}
		if outputs.calls != 0 {
			t.Fatalf("invalid runRef triggered %d output reads", outputs.calls)
		}
	}
	for _, newsID := range []string{"", "  ", " news:0001 "} {
		verifier, _, err := newsAssociationVerifier(nil, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifier.VerifyEvidenceAssociation(context.Background(), newsAssociationTestRunRef, newsapp.GetEvidenceRequest{NewsID: newsID}); err == nil {
			t.Fatalf("invalid NewsID %q must be rejected", newsID)
		}
	}
	verifier, err := newsmodulebootstrap.NewRunEvidenceAssociationVerifier(
		&newsAssociationRunReaderStub{err: errors.New("Run store unavailable")},
		&newsAssociationOutputReaderStub{content: payload},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifier.VerifyEvidenceAssociation(context.Background(), newsAssociationTestRunRef, newsapp.GetEvidenceRequest{NewsID: newsAssociationTestNewsID}); err == nil ||
		errors.Is(err, newsapp.ErrEvidenceAssociationNotFound) {
		t.Fatalf("Run read failure must propagate: %v", err)
	}
}

func TestNewsEvidenceAssociationListsExactRunIdentities(t *testing.T) {
	payload := newsAssociationPreparedEvidencePayload(t, "news:0001", newsAssociationTestNewsID)
	stage := newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsPrepareEvidenceStageCode, "degraded")
	verifier, _, err := newsAssociationVerifier([]newsapp.RunEvidenceStage{stage}, payload)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := verifier.ListEvidenceIdentities(context.Background(), newsAssociationTestRunRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "news:0001" || ids[1] != newsAssociationTestNewsID {
		t.Fatalf("listed identities = %v, want exactly the Run identity set in persisted order", ids)
	}

	empty, _, err := newsAssociationVerifier([]newsapp.RunEvidenceStage{
		newsAssociationStage(newsAssociationTestRunRef, newsmodulebootstrap.NewsSearchStageCode, "succeeded"),
	}, payload)
	if err != nil {
		t.Fatal(err)
	}
	if ids, err := empty.ListEvidenceIdentities(context.Background(), newsAssociationTestRunRef); err != nil || len(ids) != 0 {
		t.Fatalf("a Run with no evidence-bearing Stage must list no identities: %v %v", ids, err)
	}

	if _, err := empty.ListEvidenceIdentities(context.Background(), ""); !errors.Is(err, newsapp.ErrEvidenceAssociationUnavailable) {
		t.Fatalf("empty Run ref must fail closed, got %v", err)
	}
}
