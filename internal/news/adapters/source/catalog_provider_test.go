package source

import (
	"context"
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

func TestStaticSourceCatalogRequiresCompleteProviderBinding(t *testing.T) {
	registration := app.SourceEndpointRegistration{
		SourceID:                "cninfo",
		EndpointID:              "cninfo-his-announcement",
		SourcePolicy:            domain.SourcePolicy{Status: domain.AuthorizationApproved},
		ProviderCode:            "cninfo",
		ProviderOutputPolicyRef: "cninfo-provider-output-policy",
	}
	catalog, err := NewStaticSourceCatalog([]app.SourceEndpointRegistration{registration})
	if err != nil {
		t.Fatal(err)
	}
	got, err := catalog.LookupEndpoint(context.Background(), registration.SourceID, registration.EndpointID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ProviderCode != registration.ProviderCode ||
		got.ProviderOutputPolicyRef != registration.ProviderOutputPolicyRef {
		t.Fatalf("provider binding not preserved: %+v", got)
	}
}

func TestStaticSourceCatalogRejectsPartialProviderBinding(t *testing.T) {
	registration := app.SourceEndpointRegistration{
		SourceID:     "cninfo",
		EndpointID:   "cninfo-his-announcement",
		SourcePolicy: domain.SourcePolicy{Status: domain.AuthorizationApproved},
		ProviderCode: "cninfo",
	}
	if _, err := NewStaticSourceCatalog([]app.SourceEndpointRegistration{registration}); !errors.Is(err, ErrInvalidSourceCatalog) {
		t.Fatalf("partial provider binding error=%v, want ErrInvalidSourceCatalog", err)
	}
}
