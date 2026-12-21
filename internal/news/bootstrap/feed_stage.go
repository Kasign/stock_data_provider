package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	newsprovider "example.com/stock-analysis-flow/internal/news/adapters/provider"
	newssource "example.com/stock-analysis-flow/internal/news/adapters/source"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
)

// feedStage is the News-owned Feed application composition consumed by the
// Root Server's Researchflow Stage dispatcher.
type feedStage struct {
	Adapter          *newsstage.FeedCollectionAdapter
	ResourceRefs     []string
	SourcePolicies   []newsconfig.FeedSource
	ProviderPolicies []newsconfig.ProviderOutputPolicyRegistration

}

// newFeedSourceCatalog builds the immutable source catalog shared by Feed
// collection and News diagnostics. It keeps registration conversion and
// catalog validation inside the News module.
func newFeedSourceCatalog(
	sources []newsconfig.FeedSource,
) (newsapp.SourceCatalog, []newsapp.SourceEndpointRegistration, error) {
	registrations := feedRegistrations(sources)
	catalog, err := newssource.NewStaticSourceCatalog(registrations)
	if err != nil {
		return nil, nil, fmt.Errorf("validate trusted News Feed source catalog: %w", err)
	}
	return catalog, registrations, nil
}

func newFeedStage(
	ctx context.Context,
	cfg newsconfig.Config,
	client *platformhttpclient.Client,
	repository *Repository,
	ingestID func() string,
) (*feedStage, error) {
	feedSources := cfg.FeedSources()
	providerPolicies := cfg.ProviderOutputPolicies()
	if len(feedSources) == 0 {
		if len(qualifications) > 0 {
			return nil, errors.New("News availability qualifications require explicit trusted Feed source registrations")
		}
		// Provider 输出策略属于搜索 Provider 自身，不要求同时配置 Feed 来源。
		return nil, nil
	}
	if ctx == nil || client == nil || repository == nil || repository.ports == nil || ingestID == nil {
		return nil, errors.New("News Feed composition requires startup context, shared Platform HTTP Client, News Repository and ingest ID generator")
	}

	ports := repository.ports
	sourceCatalog, registrations, err := newFeedSourceCatalog(feedSources)
	if err != nil {
		return nil, err
	}
	providerBindings := providerPolicyBindings(providerPolicies)
	if err := validateG1Bindings(registrations, providerBindings, nil); err != nil {
		return nil, fmt.Errorf("validate News Feed source/provider bindings: %w", err)
	}
	var outputPolicyCatalog *newsprovider.StaticOutputPolicyCatalog
	if len(providerBindings) > 0 {
		outputPolicyCatalog, err = newsprovider.NewStaticOutputPolicyCatalog(providerBindings)
		if err != nil {
			return nil, fmt.Errorf("validate trusted News Provider output policy catalog: %w", err)
		}
	}

	transport, err := newssource.NewPlatformEndpointTransport(client, registrations)
	if err != nil {
		return nil, fmt.Errorf("bind News Feed endpoints to Platform HTTP Client: %w", err)
	}
	collect, err := newsapp.NewCollectSourceWithPolicyResolver(sourceCatalog, transport, ports)
	if err != nil {
		return nil, fmt.Errorf("create News Feed CollectSource use case: %w", err)
	}
	ingest, err := newsapp.NewIngestCollectedSourceWithProviderPolicies(
		ports, ingestID, sourceCatalog, outputPolicyCatalog,
	)
	if err != nil {
		return nil, fmt.Errorf("create News Feed IngestCollectedSource use case: %w", err)
	}
	// Feed 与 Search 统一使用 PublishedAt；采集后不再执行独立 AvailableAt 资格审核。
	adapter, err := newsstage.NewFeedCollectionAdapter(registrations, collect, ingest)
	if err != nil {
		return nil, fmt.Errorf("create News Feed collection Stage adapter: %w", err)
	}

	resourceRefs := make([]string, 0, len(registrations))
	for _, registration := range registrations {
		ref := newsstage.SourceEndpointSnapshotRef(registration)
		if ref == "" {
			return nil, errors.New("News Feed registration has an invalid Source/Endpoint identity")
		}
		resourceRefs = append(resourceRefs, ref)
	}
	sort.Strings(resourceRefs)
	// 保留每个 Endpoint 的策略快照。发布层会按 SourceID 对相同 Source 策略去重，
	// 但 Endpoint 策略必须逐个发布，不能在这里按 SourceID 丢弃同源的其他 Endpoint。
	sourcePolicies := append([]newsconfig.FeedSource(nil), feedSources...)
	return &feedStage{
		Adapter: adapter, ResourceRefs: resourceRefs,
		SourcePolicies: sourcePolicies, ProviderPolicies: providerPolicies,
	}, nil
}

// qualificationFieldPaths extracts the only field paths that G3 may
// qualify. Callers cannot supply arbitrary paths at collection time.
func qualificationFieldPaths(qualifications []newsapp.AvailabilitySourceQualification) []string {
	seen := make(map[string]struct{}, len(qualifications))
	paths := make([]string, 0, len(qualifications))
	for _, qualification := range qualifications {
		fieldPath := strings.TrimSpace(qualification.FieldPath)
		if fieldPath == "" {
			continue
		}
		if _, exists := seen[fieldPath]; exists {
			continue
		}
		seen[fieldPath] = struct{}{}
		paths = append(paths, fieldPath)
	}
	sort.Strings(paths)
	return paths
}

// availabilityReviewRuleVersion resolves the single review rule version
// declared by the trusted startup qualification catalog. A mixture of versions
// cannot be represented by one source-bound rule instance, so it fails closed
// instead of silently reviewing evidence under the wrong semantics.
func availabilityReviewRuleVersion(qualifications []newsapp.AvailabilitySourceQualification) (string, error) {
	if len(qualifications) == 0 {
		return "", errors.New("News availability qualification catalog is empty")
	}
	version := ""
	for _, qualification := range qualifications {
		candidate := strings.TrimSpace(qualification.ReviewRuleVersion)
		if candidate == "" || candidate != qualification.ReviewRuleVersion || len(candidate) > 128 {
			return "", errors.New("News availability qualification has an invalid review rule version")
		}
		if version == "" {
			version = candidate
			continue
		}
		if version != candidate {
			return "", errors.New("News availability qualifications declare conflicting review rule versions")
		}
	}
	if version == "" {
		return "", errors.New("News availability qualification catalog has no review rule version")
	}
	return version, nil
}

func feedRegistrations(feedSources []newsconfig.FeedSource) []newsapp.SourceEndpointRegistration {
	registrations := make([]newsapp.SourceEndpointRegistration, 0, len(feedSources))
	for _, source := range feedSources {
		registrations = append(registrations, newsapp.SourceEndpointRegistration{
			SourceID: source.SourceID, EndpointID: source.EndpointID, Enabled: true,
			URL: source.URL, PublisherName: source.PublisherName, PublisherDomain: source.PublisherDomain,
			AccessMethod: source.AccessMethod, SourcePolicy: source.SourcePolicy,
			SourcePolicyVersionID:         source.SourcePolicyVersionID,
			EndpointPolicy:                source.EndpointPolicy,
			EndpointPolicyVersionID:       source.EndpointPolicyVersionID,
			ProviderCode:                  source.ProviderCode,
			ProviderOutputPolicyRef:       source.ProviderOutputPolicyRef,
			ProviderOutputPolicyVersionID: source.ProviderOutputPolicyVersionID,
			URLPolicy:                     source.URLPolicy,
			MaxResponseBytes:              source.MaxResponseBytes,
			RequestParams:                 source.RequestParams,
		})
	}
	return registrations
}

func providerPolicyBindings(
	policies []newsconfig.ProviderOutputPolicyRegistration,
) []newsapp.ProviderOutputPolicyBinding {
	bindings := make([]newsapp.ProviderOutputPolicyBinding, 0, len(policies))
	for _, policy := range policies {
		bindings = append(bindings, newsapp.ProviderOutputPolicyBinding{
			ProviderCode:  policy.ProviderCode,
			PolicyRef:     policy.PolicyRef,
			PolicyVersion: policy.PolicyVersion,
			Policy:        policy.Policy,
		})
	}
	return bindings
}

func validateG1Bindings(
	registrations []newsapp.SourceEndpointRegistration,
	providerBindings []newsapp.ProviderOutputPolicyBinding,
	qualifications []newsapp.AvailabilitySourceQualification,
) error {
	providerByCode := make(map[string]newsapp.ProviderOutputPolicyBinding, len(providerBindings))
	for _, binding := range providerBindings {
		providerByCode[binding.ProviderCode] = binding
	}
	registrationByEndpoint := make(map[string]newsapp.SourceEndpointRegistration, len(registrations))
	for _, registration := range registrations {
		registrationByEndpoint[registration.SourceID+"\x00"+registration.EndpointID] = registration
		if registration.ProviderCode == "" {
			if registration.ProviderOutputPolicyRef != "" || registration.ProviderOutputPolicyVersionID != "" {
				return errors.New("News Feed registration has a partial provider policy binding")
			}
			continue
		}
		binding, exists := providerByCode[registration.ProviderCode]
		if !exists || binding.PolicyRef != registration.ProviderOutputPolicyRef ||
			binding.PolicyVersion != registration.ProviderOutputPolicyVersionID {
			return fmt.Errorf("News Feed registration %s/%s has no matching provider policy binding",
				registration.SourceID, registration.EndpointID)
		}
	}
	for _, qualification := range qualifications {
		registration, exists := registrationByEndpoint[qualification.SourceID+"\x00"+qualification.EndpointID]
		if !exists || registration.SourcePolicyVersionID != qualification.SourcePolicyVersionID ||
			registration.EndpointPolicyVersionID != qualification.EndpointPolicyVersionID ||
			registration.ProviderCode != qualification.ProviderCode ||
			registration.ProviderOutputPolicyRef != qualification.ProviderOutputPolicyRef ||
			registration.ProviderOutputPolicyVersionID != qualification.ProviderOutputPolicyVersionID ||
			registration.EndpointPolicy == nil {
			return fmt.Errorf("News qualification %q has no matching trusted registration", qualification.QualificationRef)
		}
		if !policyAllowsField(registration.SourcePolicy.AllowedMetadataFields, qualification.FieldPath) ||
			!policyAllowsField(registration.EndpointPolicy.AllowedMetadataFields, qualification.FieldPath) {
			return fmt.Errorf("News qualification %q field path is not authorized by source/endpoint policies", qualification.QualificationRef)
		}
		if qualification.ProviderCode != "" {
			binding, exists := providerByCode[qualification.ProviderCode]
			if !exists || binding.PolicyRef != qualification.ProviderOutputPolicyRef ||
				binding.PolicyVersion != qualification.ProviderOutputPolicyVersionID ||
				!policyAllowsField(binding.Policy.AllowedMetadataFields, qualification.FieldPath) {
				return fmt.Errorf("News qualification %q has no matching provider policy authorization", qualification.QualificationRef)
			}
		}
	}
	return nil
}

func policyAllowsField(values []string, fieldPath string) bool {
	for _, value := range values {
		if value == fieldPath {
			return true
		}
	}
	return false
}
