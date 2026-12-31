package storage

import (
	"context"
	"database/sql"
	"errors"
	"sort"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

var _ app.CurrentIngestPolicyIdentityTransaction = (*mysqlNewsTransaction)(nil)

// LockCurrentIngestPolicies 在 Observation 身份事务中按固定顺序锁定并读取当前策略组合。
func (t *mysqlNewsTransaction) LockCurrentIngestPolicies(
	ctx context.Context,
	sourceRef, endpointRef, providerRef string,
) (app.LockedIngestPolicies, error) {
	providerOnly := sourceRef == "" && endpointRef == "" && providerRef != ""
	if t == nil || t.tx == nil || ctx == nil ||
		(!providerOnly && (sourceRef == "" || endpointRef == "")) {
		return app.LockedIngestPolicies{}, app.ErrNewsCurrentPolicyUnavailable
	}

	expected := make([]domain.AuthorizationPolicy, 0, 3)
	if !providerOnly {
		var endpointHash string
		err := t.tx.QueryRowContext(ctx, "SELECT payload_hash FROM news_policies WHERE policy_type = ? AND policy_ref = ? FOR UPDATE",
			domain.NewsPolicyTypeEndpoint, endpointRef,
		).Scan(&endpointHash)
		if err == nil {
			expected = append(expected, domain.AuthorizationPolicy{
				PolicyType: domain.NewsPolicyTypeEndpoint, PolicyRef: endpointRef, PayloadHash: endpointHash,
			})
		} else if !errors.Is(err, sql.ErrNoRows) {
			return app.LockedIngestPolicies{}, errors.Join(app.ErrNewsCurrentPolicyUnavailable, err)
		}
		expected = append(expected, domain.AuthorizationPolicy{
			PolicyType: domain.NewsPolicyTypeSource, PolicyRef: sourceRef,
		})
	}
	if providerRef != "" {
		expected = append(expected, domain.AuthorizationPolicy{
			PolicyType: domain.NewsPolicyTypeProviderOutput, PolicyRef: providerRef,
		})
	}
	sort.Slice(expected, func(i, j int) bool {
		if expected[i].PolicyType != expected[j].PolicyType {
			return expected[i].PolicyType < expected[j].PolicyType
		}
		return expected[i].PolicyRef < expected[j].PolicyRef
	})

	loaded, err := loadNewsPolicies(ctx, t.tx, expected, true)
	if err != nil {
		return app.LockedIngestPolicies{}, err
	}
	result := app.LockedIngestPolicies{}
	if !providerOnly {
		sourceValue, ok := loaded[domain.NewsPolicyTypeSource+"\x00"+sourceRef]
		if !ok || decodeCurrentPolicy(sourceValue.Payload, &result.SourcePolicy) != nil {
			return app.LockedIngestPolicies{}, app.ErrNewsCurrentPolicyUnavailable
		}
		result.SourcePolicyHash = sourceValue.PayloadHash
	}

	if endpointValue, ok := loaded[domain.NewsPolicyTypeEndpoint+"\x00"+endpointRef]; ok {
		result.EndpointPolicy = new(domain.EndpointPolicy)
		if decodeCurrentPolicy(endpointValue.Payload, result.EndpointPolicy) != nil {
			return app.LockedIngestPolicies{}, app.ErrNewsCurrentPolicyUnavailable
		}
		result.EndpointPolicyHash = endpointValue.PayloadHash
	}

	if providerRef != "" {
		providerValue, ok := loaded[domain.NewsPolicyTypeProviderOutput+"\x00"+providerRef]
		if !ok {
			return app.LockedIngestPolicies{}, app.ErrNewsCurrentPolicyUnavailable
		}
		result.ProviderPolicy = new(domain.ProviderOutputPolicy)
		if decodeCurrentPolicy(providerValue.Payload, result.ProviderPolicy) != nil {
			return app.LockedIngestPolicies{}, app.ErrNewsCurrentPolicyUnavailable
		}
		result.ProviderOutputPolicyHash = providerValue.PayloadHash
	}
	return result, nil
}
