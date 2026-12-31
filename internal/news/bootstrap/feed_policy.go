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

// policySave 是一份可信 News 当前策略的持久化载荷。
type policySave struct {
	PolicyType string
	PolicyRef  string
	Payload    []byte
}

// publishFeedPolicies 覆盖保存可信 Feed 来源、入口和 Provider 输出的当前策略。
// Root 组合只在完整内存工作流校验通过后调用。
func publishFeedPolicies(
	ctx context.Context,
	sources []newsconfig.FeedSource,
	providerPolicies []newsconfig.ProviderOutputPolicyRegistration,
	repository newsapp.NewsPolicyWriter,
) error {
	publications, err := feedPolicySaves(sources, providerPolicies)
	if err != nil {
		return err
	}
	if len(publications) == 0 {
		return nil
	}
	if ctx == nil || repository == nil {
		return errors.New("News Feed policy save dependencies are required")
	}
	saver, err := newsapp.NewSaveNewsPolicy(repository)
	if err != nil {
		return fmt.Errorf("create News Feed policy saver: %w", err)
	}
	for _, publication := range publications {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := saver.Execute(ctx, publication.PolicyType, publication.PolicyRef, publication.Payload); err != nil {
			return fmt.Errorf("save News policy %s/%s: %w",
				publication.PolicyType, publication.PolicyRef, err)
		}
	}
	return nil
}

func feedPolicySaves(
	sources []newsconfig.FeedSource,
	providerPolicies []newsconfig.ProviderOutputPolicyRegistration,
) ([]policySave, error) {
	publications := make([]policySave, 0, len(sources)*2+len(providerPolicies))
	seen := make(map[string]policySave, cap(publications))
	add := func(publication policySave) error {
		key := publication.PolicyType + "\x00" + publication.PolicyRef
		if previous, exists := seen[key]; exists {
			if string(previous.Payload) != string(publication.Payload) {
				return fmt.Errorf("News Feed policy %s/%s has conflicting current payloads",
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
		if err := add(policySave{
			PolicyType: newsdomain.NewsPolicyTypeSource, PolicyRef: source.SourceID, Payload: payload,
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
		if err := add(policySave{
			PolicyType: newsdomain.NewsPolicyTypeEndpoint, PolicyRef: source.EndpointID, Payload: endpointPayload,
		}); err != nil {
			return nil, err
		}
	}
	for _, policy := range providerPolicies {
		payload, err := json.Marshal(policy.Policy)
		if err != nil {
			return nil, fmt.Errorf("encode News Provider output policy %q: %w", policy.ProviderCode, err)
		}
		if err := add(policySave{
			PolicyType: newsdomain.NewsPolicyTypeProviderOutput, PolicyRef: policy.PolicyRef, Payload: payload,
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
