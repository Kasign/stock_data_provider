package bootstrap

import (
 "context"
 "encoding/json"
 "errors"
 "strings"
 "testing"

 newsapp "example.com/stock-analysis-flow/internal/news/app"
 newsdomain "example.com/stock-analysis-flow/internal/news/domain"
 newsstage "example.com/stock-analysis-flow/internal/news/stage"
 "example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type newsStageTestProvider struct {
 code string
 candidates []newsdomain.Candidate
 err error
}
func (p newsStageTestProvider) Code() string { return p.code }
func (p newsStageTestProvider) Search(context.Context, newsdomain.SearchRequest) ([]newsdomain.Candidate,error) { return p.candidates,p.err }

type cancelNewsStageTestProvider struct { cancel context.CancelFunc }
func (p cancelNewsStageTestProvider) Code() string { return "cancel_provider" }
func (p cancelNewsStageTestProvider) Search(context.Context, newsdomain.SearchRequest) ([]newsdomain.Candidate,error) { p.cancel(); return nil,context.Canceled }

type testNewsSearchStageExecutor struct {
 providers newsapp.ProviderSet
 next stageport.Executor
}
func (e testNewsSearchStageExecutor) ExecuteStage(ctx context.Context, request stageport.StageExecutionRequest) (stageport.StageExecutionResult,error) {
 return e.next.ExecuteStage(ctx,request)
}
func newNewsSearchExecutor(t *testing.T, providers newsapp.ProviderSet) testNewsSearchStageExecutor {
 t.Helper()
 executor,err:=NewNewsSearchStageExecutor(providers,NewSearchCandidatesAdapter)
 if err!=nil { t.Fatal(err) }
 return testNewsSearchStageExecutor{providers:providers,next:executor}
}
func testNewsResourcePolicy(codes []string) stageport.ResourcePolicySnapshot {
 sorted:=append([]string(nil),codes...)
 // Provider inventory must be canonical; the tests intentionally use deterministic inputs.
 return stageport.ResourcePolicySnapshot{PolicyRef:stageport.NewsSearchConfiguredProvidersRef,PolicyFingerprint:strings.Repeat("a",64),AllowedProviderCodes:sorted}
}
func executeNewsStageWithPolicy(t *testing.T, executor testNewsSearchStageExecutor, parameters string, allowed []string) stageport.StageExecutionResult {
 t.Helper()
 result,err:=executor.ExecuteStage(context.Background(),stageport.StageExecutionRequest{
  StageCode:NewsSearchStageCode,Parameters:json.RawMessage(parameters),ResourcePolicy:testNewsResourcePolicy(allowed),
 })
 if err!=nil { t.Fatal(err) }
 return result
}
func executeNewsStage(t *testing.T, executor testNewsSearchStageExecutor, parameters string) stageport.StageExecutionResult {
 t.Helper()
 codes,err:=SearchProviderCodes(executor.providers)
 if err!=nil { t.Fatal(err) }
 return executeNewsStageWithPolicy(t,executor,parameters,codes)
}

func TestNewsSearchStageExecutorEnforcesRunProviderAllowlist(t *testing.T) {
	providers := newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "bocha", candidates: []newsdomain.Candidate{{Title: "authorized", RawURL: "https://a.example/item"}}},
		newsStageTestProvider{code: "tavily", candidates: []newsdomain.Candidate{{Title: "not-authorized", RawURL: "https://b.example/item"}}},
	}}
	executor := newNewsSearchExecutor(t, providers)
	result := executeNewsStageWithPolicy(t, executor, `{"query":"market","limit":10}`, []string{"bocha"})
	if result.ProviderResult == nil {
		t.Fatal("authorized Provider should produce a result")
	}
	var payload newsstage.SearchCandidatesOutput
	if err := json.Unmarshal(result.ProviderResult.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Outcomes) != 1 || payload.Outcomes[0].ProviderCode != "bocha" {
		t.Fatalf("executor called Provider outside Run allowlist: %+v", payload.Outcomes)
	}
	if len(payload.Candidates) != 1 || payload.Candidates[0].Title != "authorized" {
		t.Fatalf("unexpected authorized Provider candidates: %+v", payload.Candidates)
	}
}

func TestNewsSearchStageExecutorReportsProviderRemovedAfterRunCreation(t *testing.T) {
	executor := newNewsSearchExecutor(t, newsapp.StaticProviderSet{})
	result := executeNewsStageWithPolicy(t, executor, `{"query":"market","limit":10}`, []string{"bocha"})
	if result.StageStatus != researchflowdomain.StageFailed || len(result.ReasonCodes) != 1 ||
		result.ReasonCodes[0] != "news_all_providers_skipped" {
		t.Fatalf("removed Provider must be an explicit skipped outcome, not silently replaced: %+v", result)
	}
	if result.ProviderResult == nil {
		t.Fatal("removed Provider outcome should remain observable")
	}
	var payload newsstage.SearchCandidatesOutput
	if err := json.Unmarshal(result.ProviderResult.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Outcomes) != 1 || payload.Outcomes[0].ProviderCode != "bocha" ||
		payload.Outcomes[0].Status != newsdomain.ProviderSkipped ||
		payload.Outcomes[0].ErrorCode != newsapp.ProviderErrorNotConfigured {
		t.Fatalf("removed Provider outcome is not explicit: %+v", payload.Outcomes)
	}
}

func TestNewsSearchStageExecutorRejectsInvalidResourcePolicy(t *testing.T) {
	executor := newNewsSearchExecutor(t, newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "bocha"},
	}})
	result, err := executor.ExecuteStage(context.Background(), researchflowapplication.StageExecutionRequest{
		Stage:      researchflowdomain.Stage{Code: newsstage.SearchCandidatesStageCode},
		Parameters: json.RawMessage(`{"query":"market","limit":10}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.StageStatus != researchflowdomain.StageFailed || len(result.ReasonCodes) != 1 ||
		result.ReasonCodes[0] != "news_resource_policy_invalid" {
		t.Fatalf("missing ResourcePolicy must fail closed: %+v", result)
	}
}

func TestNewsSearchStageExecutorMapsEmptyPartialRetryableAndInvalidResults(t *testing.T) {
	emptyExecutor := newNewsSearchExecutor(t, newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "empty_provider"},
	}})
	empty := executeNewsStage(t, emptyExecutor, `{"query":"market","limit":10}`)
	if empty.StageStatus != researchflowdomain.StageSucceeded || empty.ProviderResult == nil {
		t.Fatalf("empty search is a successful completed query: %+v", empty)
	}
	if err := researchflowapplication.ValidateStageExecutionResult(empty); err != nil {
		t.Fatal(err)
	}

	partialExecutor := newNewsSearchExecutor(t, newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "success_provider", candidates: []newsdomain.Candidate{{
			Title: "headline", RawURL: "https://publisher.example/item", PublisherName: "Publisher",
		}}},
		newsStageTestProvider{code: "timeout_provider", err: &newsapp.ProviderError{
			Code: newsapp.ProviderErrorTimeout, Retryable: true,
		}},
	}})
	partial := executeNewsStage(t, partialExecutor, `{"query":"market","limit":10}`)
	if partial.StageStatus != researchflowdomain.StageDegraded || partial.ProviderResult == nil {
		t.Fatalf("partial search must retain usable output as degraded: %+v", partial)
	}
	if err := researchflowapplication.ValidateStageExecutionResult(partial); err != nil {
		t.Fatal(err)
	}

	retryExecutor := newNewsSearchExecutor(t, newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "timeout_provider", err: &newsapp.ProviderError{
			Code: newsapp.ProviderErrorTimeout, Retryable: true,
		}},
	}})
	retry := executeNewsStageWithPolicy(t, retryExecutor, `{"query":"market","limit":10}`, []string{"removed_provider", "timeout_provider"})
	if retry.StageStatus != researchflowdomain.StageRetryWait || retry.AttemptStatus != researchflowdomain.AttemptFailed ||
		len(retry.ReasonCodes) != 1 || retry.ReasonCodes[0] != "news_provider_retryable_failure" {
		t.Fatalf("retryable all-provider failure was not mapped to retry_wait: %+v", retry)
	}
	if err := researchflowapplication.ValidateStageExecutionResult(retry); err != nil {
		t.Fatal(err)
	}
	if retry.ProviderResult == nil {
		t.Fatal("retryable Provider outcomes must be retained in the Stage diagnostic output")
	}
	var retryPayload newsstage.SearchCandidatesOutput
	if err := json.Unmarshal(retry.ProviderResult.Payload, &retryPayload); err != nil {
		t.Fatal(err)
	}
	if len(retryPayload.Outcomes) != 2 {
		t.Fatalf("retry diagnostic output lost a Provider Outcome: %+v", retryPayload.Outcomes)
	}

	permanentFailureExecutor := newNewsSearchExecutor(t, newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		newsStageTestProvider{code: "unauthorized_provider", err: &newsapp.ProviderError{
			Code: newsapp.ProviderErrorUnauthorized,
		}},
	}})
	permanentFailure := executeNewsStage(t, permanentFailureExecutor, `{"query":"market","limit":10}`)
	if permanentFailure.StageStatus != researchflowdomain.StageFailed ||
		permanentFailure.AttemptStatus != researchflowdomain.AttemptFailed ||
		len(permanentFailure.ReasonCodes) != 1 ||
		permanentFailure.ReasonCodes[0] != "news_all_provider_requests_failed" ||
		permanentFailure.ProviderResult == nil {
		t.Fatalf("non-retryable Provider failure must fail the Stage and retain its diagnostic output: %+v", permanentFailure)
	}
	if err := researchflowapplication.ValidateStageExecutionResult(permanentFailure); err != nil {
		t.Fatalf("non-retryable Provider failure is not a valid Researchflow outcome: %v", err)
	}
	var permanentFailurePayload newsstage.SearchCandidatesOutput
	if err := json.Unmarshal(permanentFailure.ProviderResult.Payload, &permanentFailurePayload); err != nil {
		t.Fatal(err)
	}
	if permanentFailurePayload.Status != newsdomain.SearchFailed ||
		permanentFailurePayload.FailureCode != "all_provider_requests_failed" ||
		len(permanentFailurePayload.Outcomes) != 1 ||
		permanentFailurePayload.Outcomes[0].Status != newsdomain.ProviderFailed ||
		permanentFailurePayload.Outcomes[0].ErrorCode != newsapp.ProviderErrorUnauthorized ||
		permanentFailurePayload.Outcomes[0].Retryable {
		t.Fatalf("non-retryable Provider failure evidence was lost or misclassified: %+v", permanentFailurePayload)
	}

	invalid := executeNewsStage(t, emptyExecutor, `{"query":"market","limit":10,"unknown":true}`)
	if invalid.StageStatus != researchflowdomain.StageFailed ||
		len(invalid.ReasonCodes) != 1 || invalid.ReasonCodes[0] != "news_search_invalid_parameters" {
		t.Fatalf("invalid parameters must fail closed: %+v", invalid)
	}
}

func TestNewsSearchStageExecutorPropagatesRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	executor := newNewsSearchExecutor(t, newsapp.StaticProviderSet{Providers: []newsapp.Provider{
		cancelNewsStageTestProvider{cancel: cancel},
	}})
	_, err := executor.ExecuteStage(ctx, researchflowapplication.StageExecutionRequest{
		Stage:          researchflowdomain.Stage{Code: newsstage.SearchCandidatesStageCode},
		Parameters:     json.RawMessage(`{"query":"market","limit":10}`),
		ResourcePolicy: testNewsResourcePolicy(t, []string{"cancel_provider"}),
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("request cancellation must propagate to Researchflow worker, got %v", err)
	}
}

func TestNewsSearchStageExecutorRejectsUnsupportedStageCode(t *testing.T) {
	executor := newNewsSearchExecutor(t, newsapp.StaticProviderSet{})
	_, err := executor.ExecuteStage(context.Background(), researchflowapplication.StageExecutionRequest{
		Stage: researchflowdomain.Stage{Code: "news.other"},
	})
	if err == nil {
		t.Fatal("unsupported Stage Code must be rejected")
	}
}
