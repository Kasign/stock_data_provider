package bootstrap

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsresearchflow "example.com/stock-analysis-flow/internal/news/researchflow"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type newsFeedStageCollectorStub struct {
	entries map[string][]newsapp.CollectedSourceEntry
	errors  map[string]error
}

func (s newsFeedStageCollectorStub) Execute(ctx context.Context, request newsapp.CollectSourceRequest) (newsapp.CollectSourceResult, error) {
	if err := ctx.Err(); err != nil {
		return newsapp.CollectSourceResult{}, err
	}
	key := request.SourceID + "/" + request.EndpointID
	if err := s.errors[key]; err != nil {
		return newsapp.CollectSourceResult{}, err
	}
	return newsapp.CollectSourceResult{
		SourceID: request.SourceID, EndpointID: request.EndpointID,
		Entries: append([]newsapp.CollectedSourceEntry(nil), s.entries[key]...),
	}, nil
}

type newsFeedStageIngesterStub struct{}

func (newsFeedStageIngesterStub) Execute(ctx context.Context, request newsapp.IngestCollectedSourceRequest) ([]newsdomain.Observation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []newsdomain.Observation{{NewsID: "news-" + request.Collection.SourceID}}, nil
}

func newsFeedStageRegistration(sourceID string) newsapp.SourceEndpointRegistration {
	return newsapp.SourceEndpointRegistration{
		SourceID: sourceID, EndpointID: "primary", Enabled: true,
		URL:          "https://feeds.example/" + sourceID + ".xml",
		SourcePolicy: newsdomain.SourcePolicy{MaxRetention: 24 * time.Hour},
	}
}

func newsFeedStagePolicy(registrations ...newsapp.SourceEndpointRegistration) stageport.ResourcePolicySnapshot {
	refs := make([]string, 0, len(registrations))
	for _, registration := range registrations {
		refs = append(refs, newsstage.SourceEndpointSnapshotRef(registration))
	}
	sort.Strings(refs)
	return stageport.ResourcePolicySnapshot{
		PolicyRef:                 stageport.NewsFeedConfiguredSourcesRef,
		PolicyFingerprint:         strings.Repeat("b", 64),
		AllowedSourceEndpointRefs: refs,
	}
}

func TestNewsFeedStageExecutorMapsSuccessfulApplicationIngestToSucceeded(t *testing.T) {
	registration := newsFeedStageRegistration("source-a")
	adapter, err := newsstage.NewFeedCollectionAdapter([]newsapp.SourceEndpointRegistration{registration},
		newsFeedStageCollectorStub{entries: map[string][]newsapp.CollectedSourceEntry{
			"source-a/primary": {{Candidate: newsdomain.Candidate{Title: "授权摘要"}}},
		}}, newsFeedStageIngesterStub{})
	if err != nil {
		t.Fatal(err)
	}
	executor, err := newsresearchflow.NewFeedStageExecutor(adapter)
	if err != nil {
		t.Fatal(err)
	}
	result, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		RunRef:         "run-feed-success",
		AttemptRef:     "attempt-1",
		StageCode:      newsstage.CollectFeedsStageCode,
		ResourcePolicy: newsFeedStagePolicy(registration),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.StageStatus != stageport.StageSucceeded ||
		result.AttemptStatus != stageport.AttemptSucceeded || result.ProviderResult == nil {
		t.Fatalf("successful Feed Stage result = %+v", result)
	}
	var output newsstage.FeedCollectionOutput
	if err := json.Unmarshal(result.ProviderResult.Payload, &output); err != nil {
		t.Fatal(err)
	}
	if output.Status != "success" || output.IngestedCount != 1 {
		t.Fatalf("Feed Stage output = %+v", output)
	}
}

func TestNewsFeedStageExecutorRetriesPartialResultWhenRemainingFailureIsRetryable(t *testing.T) {
	first := newsFeedStageRegistration("source-a")
	second := newsFeedStageRegistration("source-b")
	adapter, err := newsstage.NewFeedCollectionAdapter([]newsapp.SourceEndpointRegistration{first, second},
		newsFeedStageCollectorStub{
			entries: map[string][]newsapp.CollectedSourceEntry{
				"source-b/primary": {{Candidate: newsdomain.Candidate{Title: "可用摘要"}}},
			},
			errors: map[string]error{
				"source-a/primary": &newsapp.SourceCollectionError{Code: "source_fetch_failed", Retryable: true},
			},
		}, newsFeedStageIngesterStub{})
	if err != nil {
		t.Fatal(err)
	}
	executor, err := newsresearchflow.NewFeedStageExecutor(adapter)
	if err != nil {
		t.Fatal(err)
	}
	result, err := executor.ExecuteStage(context.Background(), stageport.StageExecutionRequest{
		RunRef:         "run-feed-partial",
		AttemptRef:     "attempt-1",
		StageCode:      newsstage.CollectFeedsStageCode,
		ResourcePolicy: newsFeedStagePolicy(first, second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.StageStatus != stageport.StageRetryWait ||
		result.AttemptStatus != stageport.AttemptFailed || result.ProviderResult == nil ||
		len(result.ReasonCodes) != 1 || result.ReasonCodes[0] != "news_feed_retryable_source_failure" {
		t.Fatalf("retryable partial Feed Stage result = %+v", result)
	}
}
