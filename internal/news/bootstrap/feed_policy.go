package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
)

// policyPublication is the deterministic persistence payload for one trusted
// News policy version. ExpectedCurrentVersion is enforced by the application
// writer's compare-and-swap operation.
type policyPublication struct {
	PolicyType             string
	PolicyRef              string
	PolicyVersion          string
	ExpectedCurrentVersion string
	Payload                []byte
}

// publishFeedPolicies persists trusted Feed source, endpoint and provider
// output policy versions. The Root composition calls it only after the
// complete in-memory workflow composition has passed validation.
func publishFeedPolicies(
	ctx context.Context,
	sources []newsconfig.FeedSource,
	providerPolicies []newsconfig.ProviderOutputPolicyRegistration,
	repository interface {
		newsapp.NewsPolicyVersionWriter
		newsapp.ConditionalNewsPolicyVersionWriter
	},
) error {
	publications, err := feedPolicyPublications(sources, providerPolicies)
	if err != nil {
		return err
	}
	if len(publications) == 0 {
		return nil
	}
	if ctx == nil || repository == nil {
		return errors.New("News Feed policy publication dependencies are required")
	}
	publisher, err := newsapp.NewPublishNewsPolicyVersion(repository)
	if err != nil {
		return fmt.Errorf("create News Feed policy publisher: %w", err)
	}
	for _, publication := range publications {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := publisher.ExecuteIfCurrent(
			ctx, publication.PolicyType, publication.PolicyRef, publication.PolicyVersion,
			publication.ExpectedCurrentVersion, publication.Payload,
		); err != nil {
			return fmt.Errorf("publish News policy %s/%s@%s with expected current %q: %w",
				publication.PolicyType, publication.PolicyRef, publication.PolicyVersion,
				publication.ExpectedCurrentVersion, err)
		}
	}
	return nil
}

func feedPolicyPublications(
	sources []newsconfig.FeedSource,
	providerPolicies []newsconfig.ProviderOutputPolicyRegistration,
) ([]policyPublication, error) {
	publications := make([]policyPublication, 0, len(sources)*2+len(providerPolicies))
	seen := make(map[string]policyPublication, cap(publications))
	add := func(publication policyPublication) error {
		key := publication.PolicyType + "\x00" + publication.PolicyRef
		if previous, exists := seen[key]; exists {
			if previous.PolicyVersion != publication.PolicyVersion ||
				previous.ExpectedCurrentVersion != publication.ExpectedCurrentVersion ||
				string(previous.Payload) != string(publication.Payload) {
				return fmt.Errorf("News Feed policy %s/%s has conflicting version expectations",
					publication.PolicyType, publication.PolicyRef)
			}
			return nil
		}
		seen[key] = publication
		publications = append(publications, publication)
		return nil
	}
	for _, source := range sources {
		payload, err := json.Marshal(source.SourcePolicy)
		if err != nil {
			return nil, fmt.Errorf("encode News Feed source policy %q: %w", source.SourceID, err)
		}
		if err := add(policyPublication{
			PolicyType: newsdomain.NewsPolicyTypeSource, PolicyRef: source.SourceID,
			PolicyVersion:          source.SourcePolicyVersionID,
			ExpectedCurrentVersion: source.ExpectedCurrentSourcePolicyVersionID, Payload: payload,
		}); err != nil {
			return nil, err
		}
		if source.EndpointPolicy == nil {
			continue
		}
		endpointPayload, err := json.Marshal(source.EndpointPolicy)
		if err != nil {
			return nil, fmt.Errorf("encode News Feed endpoint policy %q: %w", source.EndpointID, err)
		}
		if err := add(policyPublication{
			PolicyType: newsdomain.NewsPolicyTypeEndpoint, PolicyRef: source.EndpointID,
			PolicyVersion:          source.EndpointPolicyVersionID,
			ExpectedCurrentVersion: source.ExpectedCurrentEndpointPolicyVersionID, Payload: endpointPayload,
		}); err != nil {
			return nil, err
		}
	}
	for _, policy := range providerPolicies {
		payload, err := json.Marshal(policy.Policy)
		if err != nil {
			return nil, fmt.Errorf("encode News Provider output policy %q: %w", policy.ProviderCode, err)
		}
		if err := add(policyPublication{
			PolicyType: newsdomain.NewsPolicyTypeProviderOutput, PolicyRef: policy.PolicyRef,
			PolicyVersion:          policy.PolicyVersion,
			ExpectedCurrentVersion: policy.ExpectedCurrentPolicyVersion, Payload: payload,
		}); err != nil {
			return nil, err
		}
	}
	sort.Slice(publications, func(i, j int) bool {
		if publications[i].PolicyType != publications[j].PolicyType {
			return publications[i].PolicyType < publications[j].PolicyType
		}
		return publications[i].PolicyRef < publications[j].PolicyRef
	})
	return publications, nil
}
