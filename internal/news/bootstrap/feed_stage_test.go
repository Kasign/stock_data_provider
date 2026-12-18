package bootstrap

import (
	"context"
	"testing"

	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
)

func TestFeedRegistrationsPropagateOfficialAPIParams(t *testing.T) {
	params := map[string]string{"stock": "600036,gssh0600036", "seDate": "2026-10-01~2026-11-27"}
	var source newsconfig.FeedSource
	for _, candidate := range g1BootstrapConfig(t).FeedSources() {
		if candidate.EndpointID == "cninfo-his-announcement" {
			source = candidate
			break
		}
	}
	if source.EndpointID == "" {
		t.Fatal("SZSE CNINFO endpoint registration is missing")
	}
	source.RequestParams = params
	catalog, registrations, err := newFeedSourceCatalog([]newsconfig.FeedSource{source})
	if err != nil {
		t.Fatal(err)
	}
	if len(registrations) != 1 {
		t.Fatalf("registrations=%d want 1", len(registrations))
	}
	got := registrations[0]
	resolved, err := catalog.LookupEndpoint(context.Background(), "cninfo", "cninfo-his-announcement")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.SourceID != got.SourceID || resolved.EndpointID != got.EndpointID {
		t.Fatalf("catalog registration = %+v, want %+v", resolved, got)
	}
	if got.AccessMethod != newsdomain.AccessOfficialAPI {
		t.Fatalf("access_method=%q", got.AccessMethod)
	}
	if got.RequestParams["stock"] != "600036,gssh0600036" || got.RequestParams["seDate"] != "2026-10-01~2026-11-27" {
		t.Fatalf("request_params not propagated: %v", got.RequestParams)
	}
}
