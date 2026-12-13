package source

import (
	"testing"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
	"example.com/stock-analysis-flow/internal/platform/httpclient"
)

func TestNewPlatformEndpointTransportBindsEachEnabledFeedEndpoint(t *testing.T) {
	client, err := httpclient.New(httpclient.Config{})
	if err != nil {
		t.Fatalf("httpclient.New() error = %v", err)
	}
	defer client.CloseIdleConnections()

	transport, err := NewPlatformEndpointTransport(client, []app.SourceEndpointRegistration{
		{
			SourceID: "source-a", EndpointID: "rss-main", Enabled: true,
			URL: "https://feeds-a.example.com/rss?channel=market", AccessMethod: domain.AccessRSS,
			URLPolicy: domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"feeds-a.example.com"}},
		},
		{
			SourceID: "source-a", EndpointID: "rss-secondary", Enabled: true,
			URL: "https://feeds-b.example.com/rss", AccessMethod: domain.AccessLicensedFeed,
			URLPolicy: domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"feeds-b.example.com"}},
		},
		{
			SourceID: "source-a", EndpointID: "disabled", Enabled: false,
			URL: "https://disabled.example.com/rss", AccessMethod: domain.AccessRSS,
		},
		{
			SourceID: "source-a", EndpointID: "official-api", Enabled: true,
			URL: "https://api.example.com/news", AccessMethod: domain.AccessOfficialAPI,
			URLPolicy: domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"api.example.com", "static.example.com"}},
		},
	})
	if err != nil {
		t.Fatalf("NewPlatformEndpointTransport() error = %v", err)
	}
	if len(transport.doers) != 3 {
		t.Fatalf("bound endpoint count = %d, want 3", len(transport.doers))
	}
	if _, exists := transport.doers[EndpointKey{SourceID: "source-a", EndpointID: "official-api"}]; !exists {
		t.Fatal("official_api endpoint must receive a bound transport")
	}
	for key, doer := range transport.doers {
		platformDoer, ok := doer.(*platformHTTPDoer)
		if !ok || platformDoer.bound == nil {
			t.Fatalf("endpoint %+v is not backed by a Platform BoundDoer", key)
		}
	}
	if _, exists := transport.doers[EndpointKey{SourceID: "source-a", EndpointID: "disabled"}]; exists {
		t.Fatal("disabled endpoint must not receive a transport binding")
	}
}

func TestNewPlatformEndpointTransportRejectsDuplicateAndInvalidBindings(t *testing.T) {
	client, err := httpclient.New(httpclient.Config{})
	if err != nil {
		t.Fatalf("httpclient.New() error = %v", err)
	}
	defer client.CloseIdleConnections()

	duplicate := app.SourceEndpointRegistration{
		SourceID: "source-a", EndpointID: "rss", Enabled: true,
		URL: "https://feeds.example.com/rss", AccessMethod: domain.AccessRSS,
		URLPolicy: domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"feeds.example.com"}},
		URLPolicy: domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"feeds.example.com"}},
	}
	if _, err := NewPlatformEndpointTransport(client, []app.SourceEndpointRegistration{duplicate, duplicate}); err == nil {
		t.Fatal("duplicate endpoint binding must fail")
	}
	if _, err := NewPlatformEndpointTransport(client, []app.SourceEndpointRegistration{{
		SourceID: "source-a", EndpointID: "bad", Enabled: true,
		URL: "file:///etc/passwd", AccessMethod: domain.AccessRSS,
		URLPolicy: domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"feeds.example.com"}},
	}}); err == nil {
		t.Fatal("unsafe endpoint URL must fail")
	}
}

func TestNewPlatformEndpointTransportRejectsEmptySupportedEndpointSet(t *testing.T) {
	client, err := httpclient.New(httpclient.Config{})
	if err != nil {
		t.Fatalf("httpclient.New() error = %v", err)
	}
	defer client.CloseIdleConnections()

	_, err = NewPlatformEndpointTransport(client, []app.SourceEndpointRegistration{{
		SourceID: "source-a", EndpointID: "disabled", Enabled: false,
		URL: "https://feeds.example.com/rss", AccessMethod: domain.AccessRSS,
	}})
	if err == nil {
		t.Fatal("empty supported endpoint set must fail")
	}
}
