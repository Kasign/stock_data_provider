package diagnostics

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/news/adapters/parser"
	"example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	"example.com/stock-analysis-flow/internal/news/domain"
	platformdiag "example.com/stock-analysis-flow/internal/platform/diagnostics"
	"example.com/stock-analysis-flow/internal/platform/fault"
)

// StorageProbe exposes only low-risk read-only checks. The implementation borrows
// the shared SQL pool; this package never owns a DB client or diagnostics runner.
type StorageProbe interface {
	Ping(context.Context) error
	RequiredSchemaTableCount() int
	MissingSchemaTables(context.Context) ([]string, error)
}

// ObservationRetentionProbe 只读取到期 backlog，不执行清理或改变数据。
type ObservationRetentionProbe interface {
	ObservationRetentionBacklog(context.Context, time.Time) (int, *time.Time, error)
}

// ObservationRetentionCheck 报告已到期但尚未清除的候选载荷数量。
func ObservationRetentionCheck(probe ObservationRetentionProbe) platformdiag.Check {
	return platformdiag.Check{
		ID: "news.observation.retention_backlog", Name: "News observation retention backlog",
		Required: true, Timeout: 5 * time.Second,
		Run: func(ctx context.Context) (platformdiag.Observation, error) {
			if err := ctx.Err(); err != nil {
				return platformdiag.Observation{}, err
			}
			if probe == nil {
				return platformdiag.Observation{}, fault.New(
					fault.ClassUnavailable, "news.observation.retention_probe_unavailable",
					"News observation retention probe is unavailable", nil,
				)
			}
			checkedAt := time.Now().UTC()
			count, oldest, err := probe.ObservationRetentionBacklog(ctx, checkedAt)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return platformdiag.Observation{}, ctxErr
			}
			if err != nil {
				return platformdiag.Observation{}, fault.New(
					fault.ClassUnavailable, "news.observation.retention_backlog_query_failed",
					"News observation retention backlog query failed", err,
				)
			}
			if count < 0 || (count == 0 && oldest != nil) || (count > 0 && oldest == nil) {
				return platformdiag.Observation{}, fault.New(
					fault.ClassInternal, "news.observation.retention_backlog_invalid",
					"News observation retention backlog returned inconsistent counters", nil,
				)
			}
			attributes := map[string]string{"overdue_count": fmt.Sprintf("%d", count)}
			if oldest != nil {
				attributes["oldest_overdue_at"] = oldest.UTC().Format(time.RFC3339Nano)
			}
			if count > 0 {
				return platformdiag.Observation{
					Status: platformdiag.StatusDegraded, ReasonCode: "news.observation.retention_backlog",
					SafeMessage: "Expired observation payloads are awaiting purge",
					CheckedAt:   checkedAt, Attributes: attributes,
				}, nil
			}
			return platformdiag.Observation{
				Status: platformdiag.StatusHealthy, SafeMessage: "No expired observation payloads are awaiting purge",
				CheckedAt: checkedAt, Attributes: attributes,
			}, nil
		},
	}
}

// ProviderConfigChecks reports optional Provider configuration without exposing
// endpoint values or credentials and without making billable upstream requests.
func ProviderConfigChecks(config newsconfig.Config) []platformdiag.Check {
	return []platformdiag.Check{
		providerConfigCheck("bocha", "Bocha", config.Bocha().Configured()),
		providerConfigCheck("tavily", "Tavily", config.Tavily().Configured()),
		providerConfigCheck("brave", "Brave", config.Brave().Configured()),
		providerConfigCheck("searxng", "SearXNG", config.SearXNG().Configured()),
	}
}

func providerConfigCheck(code, name string, configured bool) platformdiag.Check {
	return platformdiag.Check{
		ID:       "news.provider." + code + ".configuration",
		Name:     name + " provider configuration",
		Required: false,
		Timeout:  time.Second,
		Run: func(ctx context.Context) (platformdiag.Observation, error) {
			if err := ctx.Err(); err != nil {
				return platformdiag.Observation{}, err
			}
			if !configured {
				return platformdiag.Observation{
					Status: platformdiag.StatusSkipped, ReasonCode: "news.provider.not_configured",
					SafeMessage: "Provider is not configured", CheckedAt: time.Now().UTC(),
				}, nil
			}
			return platformdiag.Observation{
				Status: platformdiag.StatusHealthy, SafeMessage: "Provider configuration is present",
				CheckedAt: time.Now().UTC(), Attributes: map[string]string{"configured": "true"},
			}, nil
		},
	}
}

// ProviderOutputPolicyCheck is the fail-closed fallback used when no resolver is wired.
// Prefer ProviderOutputPolicyResolverCheck when the composition root has a resolver.
// Neither check authorizes persistence; a concrete request must still be evaluated.
func ProviderOutputPolicyCheck() platformdiag.Check {
	return platformdiag.Check{
		ID: "news.provider.output_policy", Name: "News provider output policy readiness",
		Required: true, Timeout: time.Second,
		Run: func(ctx context.Context) (platformdiag.Observation, error) {
			if err := ctx.Err(); err != nil {
				return platformdiag.Observation{}, err
			}
			return platformdiag.Observation{
				Status:      platformdiag.StatusDegraded,
				ReasonCode:  "news.provider.output_policy_unavailable",
				SafeMessage: "Trusted Provider output policy evaluation is not configured; Provider persistence remains blocked",
				CheckedAt:   time.Now().UTC(),
				Attributes: map[string]string{
					"policy_catalog":       "unavailable",
					"policy_evaluator":     "unavailable",
					"provider_persistence": "blocked",
				},
			}, nil
		},
	}
}

// ParserChecks executes deterministic local RSS/Atom fixtures. It performs no
// network access and never includes source payloads in diagnostic attributes.
func ParserChecks() []platformdiag.Check {
	return []platformdiag.Check{
		parserCheck("rss", parser.FeedRSS, []byte(`<rss version="2.0"><channel><title>News diagnostics</title><item><guid>check-1</guid><title>Probe</title></item></channel></rss>`)),
		parserCheck("atom", parser.FeedAtom, []byte(`<feed xmlns="http://www.w3.org/2005/Atom"><title>News diagnostics</title><entry><id>urn:news-check:1</id><title>Probe</title></entry></feed>`)),
	}
}

func parserCheck(code string, expected parser.FeedFormat, payload []byte) platformdiag.Check {
	return platformdiag.Check{
		ID:       "news.parser." + code,
		Name:     code + " parser self-check",
		Required: true,
		Timeout:  2 * time.Second,
		Run: func(ctx context.Context) (platformdiag.Observation, error) {
			if err := ctx.Err(); err != nil {
				return platformdiag.Observation{}, err
			}
			feed, err := parser.ParseFeed(payload, time.Now().UTC())
			if err != nil || feed.Format != expected {
				return platformdiag.Observation{}, fault.New(
					fault.ClassInternal, "news.parser.self_check_failed",
					"News feed parser self-check failed", err,
				)
			}
			return platformdiag.Observation{
				Status: platformdiag.StatusHealthy, SafeMessage: "Feed parser self-check passed",
				CheckedAt: time.Now().UTC(),
				Attributes: map[string]string{
					"format": string(feed.Format), "fixture_entries": fmt.Sprintf("%d", len(feed.Entries)),
				},
			}, nil
		},
	}
}

// SourceEndpointCheck verifies that a registered endpoint is internally
// consistent and passes its configured URL allowlist. It does not fetch the URL.
func SourceEndpointCheck(catalog app.SourceCatalog, sourceID, endpointID string, required bool) platformdiag.Check {
	sum := sha256.Sum256([]byte(sourceID + "\x00" + endpointID))
	checkID := "news.source.endpoint." + hex.EncodeToString(sum[:12])
	return platformdiag.Check{
		ID: checkID, Name: "News source endpoint readiness", Required: required, Timeout: 3 * time.Second,
		Run: func(ctx context.Context) (platformdiag.Observation, error) {
			if err := ctx.Err(); err != nil {
				return platformdiag.Observation{}, err
			}
			if catalog == nil {
				return platformdiag.Observation{}, fault.New(
					fault.ClassUnavailable, "news.source.catalog_unavailable",
					"News source catalog is unavailable", nil,
				)
			}
			registration, err := catalog.LookupEndpoint(ctx, sourceID, endpointID)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return platformdiag.Observation{}, ctxErr
			}
			if err != nil {
				if errors.Is(err, app.ErrSourceEndpointNotFound) {
					return platformdiag.Observation{
						Status: platformdiag.StatusSkipped, ReasonCode: "news.source.endpoint_not_registered",
						SafeMessage: "Source endpoint is not registered", CheckedAt: time.Now().UTC(),
					}, nil
				}
				return platformdiag.Observation{}, fault.New(
					fault.ClassUnavailable, "news.source.catalog_lookup_failed",
					"News source catalog lookup failed", err,
				)
			}
			if registration.SourceID != sourceID || registration.EndpointID != endpointID {
				return platformdiag.Observation{}, fault.New(
					fault.ClassInternal, "news.source.registration_mismatch",
					"Source catalog returned a mismatched endpoint", nil,
				)
			}
			if !registration.Enabled {
				return platformdiag.Observation{
					Status: platformdiag.StatusSkipped, ReasonCode: "news.source.endpoint_disabled",
					SafeMessage: "Source endpoint is disabled", CheckedAt: time.Now().UTC(),
				}, nil
			}
			if registration.AccessMethod != domain.AccessRSS &&
				registration.AccessMethod != domain.AccessLicensedFeed &&
				registration.AccessMethod != domain.AccessOfficialAPI {
				return platformdiag.Observation{
					Status: platformdiag.StatusSkipped, ReasonCode: "news.source.access_method_unsupported",
					SafeMessage: "Source endpoint access method is not supported", CheckedAt: time.Now().UTC(),
					Attributes: map[string]string{"access_method": string(registration.AccessMethod)},
				}, nil
			}
			if registration.SourcePolicyVersionID == "" ||
				(registration.EndpointPolicy != nil && registration.EndpointPolicyVersionID == "") ||
				(registration.EndpointPolicy == nil && registration.EndpointPolicyVersionID != "") {
				return platformdiag.Observation{
					Status: platformdiag.StatusDegraded, ReasonCode: "news.source.policy_version_invalid",
					SafeMessage: "Source endpoint policy version is incomplete", CheckedAt: time.Now().UTC(),
				}, nil
			}
			decision := domain.EvaluateSourceURL(registration.URL, registration.URLPolicy)
			if !decision.Allowed {
				return platformdiag.Observation{
					Status: platformdiag.StatusFailed, ReasonCode: "news.source.endpoint_url_rejected",
					SafeMessage: "Source endpoint URL is rejected by its allowlist", CheckedAt: time.Now().UTC(),
				}, nil
			}
			return platformdiag.Observation{
				Status: platformdiag.StatusHealthy, SafeMessage: "Source endpoint registration is ready",
				CheckedAt: time.Now().UTC(),
				Attributes: map[string]string{
					"access_method":    string(registration.AccessMethod),
					"policy_versioned": "true",
				},
			}, nil
		},
	}
}

// SourceCollectionPolicyCheck verifies that the current persisted Source/Endpoint policy
// versions still match the trusted Catalog snapshot. It does not authorize a concrete
// collection request; CollectSource must evaluate that request again before network access.
func SourceCollectionPolicyCheck(
	catalog app.SourceCatalog,
	resolver app.CurrentSourceCollectionPolicyResolver,
	sourceID, endpointID string,
	required bool,
) platformdiag.Check {
	sum := sha256.Sum256([]byte(sourceID + "\x00" + endpointID))
	checkID := "news.source.collection_policy." + hex.EncodeToString(sum[:12])
	return platformdiag.Check{
		ID: checkID, Name: "News source collection policy version readiness",
		Required: required, Timeout: 4 * time.Second,
		Run: func(ctx context.Context) (platformdiag.Observation, error) {
			if err := ctx.Err(); err != nil {
				return platformdiag.Observation{}, err
			}
			if catalog == nil || resolver == nil ||
				strings.TrimSpace(sourceID) == "" || strings.TrimSpace(endpointID) == "" {
				return platformdiag.Observation{}, fault.New(
					fault.ClassUnavailable, "news.source.collection_policy_dependency_unavailable",
					"Source collection policy diagnostic dependencies are unavailable", nil,
				)
			}
			registration, err := catalog.LookupEndpoint(ctx, sourceID, endpointID)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return platformdiag.Observation{}, ctxErr
			}
			if err != nil {
				if errors.Is(err, app.ErrSourceEndpointNotFound) {
					return platformdiag.Observation{
						Status: platformdiag.StatusSkipped, ReasonCode: "news.source.endpoint_not_registered",
						SafeMessage: "Source endpoint is not registered", CheckedAt: time.Now().UTC(),
					}, nil
				}
				return platformdiag.Observation{}, fault.New(
					fault.ClassUnavailable, "news.source.catalog_lookup_failed",
					"Source catalog lookup failed during policy readiness check", err,
				)
			}
			if registration.SourceID != sourceID || registration.EndpointID != endpointID {
				return platformdiag.Observation{}, fault.New(
					fault.ClassInternal, "news.source.registration_mismatch",
					"Source catalog returned a mismatched endpoint", nil,
				)
			}
			if !registration.Enabled {
				return platformdiag.Observation{
					Status: platformdiag.StatusSkipped, ReasonCode: "news.source.endpoint_disabled",
					SafeMessage: "Source endpoint is disabled", CheckedAt: time.Now().UTC(),
				}, nil
			}
			if registration.SourcePolicyVersionID == "" ||
				(registration.EndpointPolicy != nil && registration.EndpointPolicyVersionID == "") ||
				(registration.EndpointPolicy == nil && registration.EndpointPolicyVersionID != "") {
				return platformdiag.Observation{
					Status: platformdiag.StatusDegraded, ReasonCode: "news.source.policy_version_invalid",
					SafeMessage: "Source endpoint policy version is incomplete", CheckedAt: time.Now().UTC(),
				}, nil
			}
			sourcePolicy, endpointPolicy, err := resolver.ResolveCurrentSourceCollectionPolicies(
				ctx, sourceID, registration.SourcePolicyVersionID,
				endpointID, registration.EndpointPolicyVersionID,
			)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return platformdiag.Observation{}, ctxErr
			}
			if err != nil {
				return platformdiag.Observation{}, fault.New(
					fault.ClassUnavailable, "news.source.current_policy_lookup_failed",
					"Current Source/Endpoint policy could not be verified", err,
				)
			}
			if (registration.EndpointPolicy == nil) != (endpointPolicy == nil) {
				return platformdiag.Observation{}, fault.New(
					fault.ClassInternal, "news.source.endpoint_policy_snapshot_mismatch",
					"Current Endpoint policy does not match the registered policy snapshot", nil,
				)
			}
			checkedAt := time.Now().UTC()
			attributes := map[string]string{
				"source_policy_versioned":     "true",
				"source_authorization_status": string(sourcePolicy.Status),
				"endpoint_policy_present":     strconv.FormatBool(endpointPolicy != nil),
			}
			if endpointPolicy != nil {
				attributes["endpoint_authorization_status"] = string(endpointPolicy.Status)
			}
			if sourcePolicy.Status == domain.AuthorizationPending ||
				sourcePolicy.Status == domain.AuthorizationRevoked {
				return platformdiag.Observation{
					Status: platformdiag.StatusDegraded, ReasonCode: "news.source.current_policy_not_collectable",
					SafeMessage: "Current Source policy is not in an active collection authorization state",
					CheckedAt:   checkedAt, Attributes: attributes,
				}, nil
			}
			if sourcePolicy.Status != domain.AuthorizationApproved &&
				sourcePolicy.Status != domain.AuthorizationRestricted {
				return platformdiag.Observation{}, fault.New(
					fault.ClassInternal, "news.source.current_policy_status_invalid",
					"Current Source policy has an unsupported authorization status", nil,
				)
			}
			if !sourcePolicy.EffectiveAt.IsZero() && checkedAt.Before(sourcePolicy.EffectiveAt) {
				return platformdiag.Observation{
					Status: platformdiag.StatusDegraded, ReasonCode: "news.source.current_policy_not_yet_effective",
					SafeMessage: "Current Source policy is not yet effective",
					CheckedAt:   checkedAt, Attributes: attributes,
				}, nil
			}
			if sourcePolicy.ExpiresAt != nil && !checkedAt.Before(*sourcePolicy.ExpiresAt) {
				return platformdiag.Observation{
					Status: platformdiag.StatusDegraded, ReasonCode: "news.source.current_policy_expired",
					SafeMessage: "Current Source policy has expired",
					CheckedAt:   checkedAt, Attributes: attributes,
				}, nil
			}
			if endpointPolicy != nil {
				if endpointPolicy.Status == domain.AuthorizationPending ||
					endpointPolicy.Status == domain.AuthorizationRevoked {
					return platformdiag.Observation{
						Status: platformdiag.StatusDegraded, ReasonCode: "news.source.current_policy_not_collectable",
						SafeMessage: "Current Endpoint policy is not in an active collection authorization state",
						CheckedAt:   checkedAt, Attributes: attributes,
					}, nil
				}
				if endpointPolicy.Status != "" &&
					endpointPolicy.Status != domain.AuthorizationApproved &&
					endpointPolicy.Status != domain.AuthorizationRestricted {
					return platformdiag.Observation{}, fault.New(
						fault.ClassInternal, "news.source.current_policy_status_invalid",
						"Current Endpoint policy has an unsupported authorization status", nil,
					)
				}
				if !endpointPolicy.EffectiveAt.IsZero() && checkedAt.Before(endpointPolicy.EffectiveAt) {
					return platformdiag.Observation{
						Status: platformdiag.StatusDegraded, ReasonCode: "news.source.current_policy_not_yet_effective",
						SafeMessage: "Current Endpoint policy is not yet effective",
						CheckedAt:   checkedAt, Attributes: attributes,
					}, nil
				}
				if endpointPolicy.ExpiresAt != nil && !checkedAt.Before(*endpointPolicy.ExpiresAt) {
					return platformdiag.Observation{
						Status: platformdiag.StatusDegraded, ReasonCode: "news.source.current_policy_expired",
						SafeMessage: "Current Endpoint policy has expired",
						CheckedAt:   checkedAt, Attributes: attributes,
					}, nil
				}
			}
			return platformdiag.Observation{
				Status:      platformdiag.StatusHealthy,
				SafeMessage: "Current Source/Endpoint policy versions match the registered snapshot",
				CheckedAt:   checkedAt, Attributes: attributes,
			}, nil
		},
	}
}

// StorageChecks verifies the shared database connection and News-owned schema.
// It does not create tables, run migrations, or inspect stored article content.
func StorageChecks(probe StorageProbe) []platformdiag.Check {
	return []platformdiag.Check{
		{
			ID: "news.storage.connection", Name: "News storage connection", Required: true, Timeout: 3 * time.Second,
			Run: func(ctx context.Context) (platformdiag.Observation, error) {
				if err := ctx.Err(); err != nil {
					return platformdiag.Observation{}, err
				}
				if probe == nil {
					return platformdiag.Observation{}, fault.New(
						fault.ClassUnavailable, "news.storage.probe_unavailable",
						"News storage probe is unavailable", nil,
					)
				}
				pingErr := probe.Ping(ctx)
				if ctxErr := ctx.Err(); ctxErr != nil {
					return platformdiag.Observation{}, ctxErr
				}
				if pingErr != nil {
					return platformdiag.Observation{}, fault.New(
						fault.ClassUnavailable, "news.storage.connection_failed",
						"News storage is unavailable", pingErr,
					)
				}
				return platformdiag.Observation{
					Status: platformdiag.StatusHealthy, SafeMessage: "News storage connection is healthy",
					CheckedAt: time.Now().UTC(), Attributes: map[string]string{"database": "mariadb"},
				}, nil
			},
		},
		{
			ID: "news.storage.schema", Name: "News storage schema", Required: true, Timeout: 5 * time.Second,
			Run: func(ctx context.Context) (platformdiag.Observation, error) {
				if err := ctx.Err(); err != nil {
					return platformdiag.Observation{}, err
				}
				if probe == nil {
					return platformdiag.Observation{}, fault.New(
						fault.ClassUnavailable, "news.storage.probe_unavailable",
						"News storage probe is unavailable", nil,
					)
				}
				missing, err := probe.MissingSchemaTables(ctx)
				if ctxErr := ctx.Err(); ctxErr != nil {
					return platformdiag.Observation{}, ctxErr
				}
				if err != nil {
					return platformdiag.Observation{}, fault.New(
						fault.ClassUnavailable, "news.storage.schema_check_failed",
						"News storage schema check failed", err,
					)
				}
				if len(missing) > 0 {
					return platformdiag.Observation{
						Status: platformdiag.StatusDegraded, ReasonCode: "news.storage.schema_incomplete",
						SafeMessage: "News storage schema is incomplete", CheckedAt: time.Now().UTC(),
						Attributes: map[string]string{
							"missing_table_count": fmt.Sprintf("%d", len(missing)),
							"missing_tables":      strings.Join(missing, ","),
						},
					}, nil
				}
				return platformdiag.Observation{
					Status: platformdiag.StatusHealthy, SafeMessage: "News storage schema is ready",
					CheckedAt: time.Now().UTC(), Attributes: map[string]string{"required_tables": strconv.Itoa(probe.RequiredSchemaTableCount())},
				}, nil
			},
		},
	}
}

// ProviderOutputPolicyResolverCheck reports whether the trusted policy binding can
// be resolved for one Provider. It deliberately does not authorize a concrete
// persistence request; IngestProviderCandidate must evaluate that request again.
func ProviderOutputPolicyResolverCheck(resolver app.ProviderOutputPolicyResolver, providerCode string) platformdiag.Check {
	providerCode = strings.TrimSpace(providerCode)
	sum := sha256.Sum256([]byte(providerCode))
	checkID := "news.provider.output_policy_resolver." + hex.EncodeToString(sum[:12])
	return platformdiag.Check{
		ID: checkID, Name: "News Provider output policy resolver readiness",
		Required: true, Timeout: 3 * time.Second,
		Run: func(ctx context.Context) (platformdiag.Observation, error) {
			if err := ctx.Err(); err != nil {
				return platformdiag.Observation{}, err
			}
			if resolver == nil || providerCode == "" {
				return platformdiag.Observation{
					Status:      platformdiag.StatusDegraded,
					ReasonCode:  "news.provider.output_policy_resolver_unavailable",
					SafeMessage: "Trusted Provider output policy resolver is unavailable; Provider persistence remains blocked",
					CheckedAt:   time.Now().UTC(),
					Attributes: map[string]string{
						"policy_resolver": "unavailable", "provider_persistence": "blocked",
					},
				}, nil
			}
			binding, err := resolver.ResolveProviderOutputPolicy(ctx, providerCode)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return platformdiag.Observation{}, ctxErr
			}
			if err != nil {
				return platformdiag.Observation{
					Status:      platformdiag.StatusUnavailable,
					ReasonCode:  "news.provider.output_policy_lookup_failed",
					SafeMessage: "Trusted Provider output policy lookup failed; Provider persistence remains blocked",
					CheckedAt:   time.Now().UTC(),
					Attributes: map[string]string{
						"policy_resolver": "lookup_failed", "provider_persistence": "blocked",
					},
				}, nil
			}
			if binding.ProviderCode != providerCode ||
				strings.TrimSpace(binding.PolicyRef) == "" ||
				strings.TrimSpace(binding.PolicyVersion) == "" {
				return platformdiag.Observation{
					Status:      platformdiag.StatusDegraded,
					ReasonCode:  "news.provider.output_policy_binding_invalid",
					SafeMessage: "Trusted Provider output policy binding is incomplete or mismatched; Provider persistence remains blocked",
					CheckedAt:   time.Now().UTC(),
					Attributes: map[string]string{
						"policy_resolver": "available", "provider_persistence": "blocked",
					},
				}, nil
			}
			return platformdiag.Observation{
				Status:      platformdiag.StatusDegraded,
				ReasonCode:  "news.provider.output_policy_not_evaluated",
				SafeMessage: "Provider output policy binding is available, but request-specific persistence authorization has not been evaluated",
				CheckedAt:   time.Now().UTC(),
				Attributes: map[string]string{
					"policy_resolver": "available", "provider_persistence": "blocked",
				},
			}, nil
		},
	}
}
