package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

const (
	CNINFOEnabledEnv           = "NEWS_CNINFO_ENABLED"
	CNINFOPageSizeEnv          = "NEWS_CNINFO_PAGE_SIZE"
	CNINFOLookbackDaysEnv      = "NEWS_CNINFO_LOOKBACK_DAYS"
	CNINFOMarketsEnv           = "NEWS_CNINFO_MARKETS"
	maximumFeedSources         = 32
	defaultFeedIngestRetention = 10 * 365 * 24 * time.Hour
)

var feedIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// FeedSource 是经过启动配置校验的只读 Source/Endpoint 注册快照。
// ExpectedCurrentSourcePolicyVersionID 是显式版本前置条件：空值允许首次初始化；
// 当前已是相同目标版本且载荷一致时幂等成功；更新到新版本时必须填写期望替换的当前版本，避免旧配置回退。
type FeedSource struct {
	SourceID                               string
	EndpointID                             string
	URL                                    string
	PublisherName                          string
	PublisherDomain                        string
	AccessMethod                           domain.AccessMethod
	SourcePolicy                           domain.SourcePolicy
	SourcePolicyVersionID                  string
	ExpectedCurrentSourcePolicyVersionID   string
	EndpointPolicy                         *domain.EndpointPolicy
	EndpointPolicyVersionID                string
	ExpectedCurrentEndpointPolicyVersionID string
	ProviderCode                           string
	ProviderOutputPolicyRef                string
	ProviderOutputPolicyVersionID          string
	URLPolicy                              domain.SourceURLPolicy
	MaxResponseBytes                       int64
	RequestParams                          map[string]string
}

// FeedSources returns a defensive copy of the trusted startup registrations.
func (c Config) FeedSources() []FeedSource {
	out := make([]FeedSource, len(c.feedSources))
	for i, value := range c.feedSources {
		out[i] = cloneFeedSource(value)
	}
	return out
}

type feedSourceJSON struct {
	SourceID                               string                  `json:"source_id"`
	EndpointID                             string                  `json:"endpoint_id"`
	URL                                    string                  `json:"url"`
	PublisherName                          string                  `json:"publisher_name"`
	PublisherDomain                        string                  `json:"publisher_domain"`
	AccessMethod                           domain.AccessMethod     `json:"access_method"`
	SourcePolicyVersionID                  string                  `json:"source_policy_version_id"`
	ExpectedCurrentSourcePolicyVersionID   string                  `json:"expected_current_source_policy_version_id"`
	EndpointPolicyVersionID                string                  `json:"endpoint_policy_version_id"`
	ExpectedCurrentEndpointPolicyVersionID string                  `json:"expected_current_endpoint_policy_version_id"`
	ProviderCode                           string                  `json:"provider_code"`
	ProviderOutputPolicyRef                string                  `json:"provider_output_policy_ref"`
	ProviderOutputPolicyVersionID          string                  `json:"provider_output_policy_version_id"`
	SourcePolicy                           feedSourcePolicyJSON    `json:"source_policy"`
	EndpointPolicy                         *feedEndpointPolicyJSON `json:"endpoint_policy"`
	URLPolicy                              feedURLPolicyJSON       `json:"url_policy"`
	MaxResponseBytes                       int64                   `json:"max_response_bytes"`
	RequestParams                          map[string]string       `json:"request_params"`
}

type feedSourcePolicyJSON struct {
	Status                domain.AuthorizationStatus `json:"status"`
	AllowedAccessMethods  []domain.AccessMethod      `json:"allowed_access_methods"`
	AllowedPurposes       []domain.Purpose           `json:"allowed_purposes"`
	AllowedContentKinds   []domain.ContentKind       `json:"allowed_content_kinds"`
	AllowedStorageModes   []domain.StorageMode       `json:"allowed_storage_modes"`
	AllowedMetadataFields []string                   `json:"allowed_metadata_fields"`
	MaxRetentionSeconds   int64                      `json:"max_retention_seconds"`
	EffectiveAt           time.Time                  `json:"effective_at"`
	ExpiresAt             *time.Time                 `json:"expires_at"`
	EvidenceRef           string                     `json:"evidence_ref"`
}

type feedEndpointPolicyJSON struct {
	Status                domain.AuthorizationStatus `json:"status"`
	AllowedAccessMethods  []domain.AccessMethod      `json:"allowed_access_methods"`
	AllowedPurposes       []domain.Purpose           `json:"allowed_purposes"`
	AllowedContentKinds   []domain.ContentKind       `json:"allowed_content_kinds"`
	AllowedStorageModes   []domain.StorageMode       `json:"allowed_storage_modes"`
	AllowedMetadataFields []string                   `json:"allowed_metadata_fields"`
	MaxRetentionSeconds   *int64                     `json:"max_retention_seconds"`
	EffectiveAt           time.Time                  `json:"effective_at"`
	ExpiresAt             *time.Time                 `json:"expires_at"`
	EvidenceRef           string                     `json:"evidence_ref"`
}

type feedURLPolicyJSON struct {
	AllowedSchemes []string `json:"allowed_schemes"`
	AllowedHosts   []string `json:"allowed_hosts"`
	AllowedPorts   []uint16 `json:"allowed_ports"`
}

func loadFeedSources(env platformconfig.Env) ([]FeedSource, error) {
	enabled, err := providerEnabled(env, CNINFOEnabledEnv)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}

	pageSize, err := configuredPositiveInt(env, CNINFOPageSizeEnv, 30, 1, 100)
	if err != nil {
		return nil, err
	}
	lookbackDays, err := configuredPositiveInt(env, CNINFOLookbackDaysEnv, 30, 1, 365)
	if err != nil {
		return nil, err
	}
	marketsRaw := strings.TrimSpace(env.String(CNINFOMarketsEnv, "sse,szse"))
	if marketsRaw == "" {
		marketsRaw = "sse,szse"
	}
	markets := strings.Split(marketsRaw, ",")
	seenMarkets := make(map[string]struct{}, len(markets))
	result := make([]FeedSource, 0, len(markets))
	for _, market := range markets {
		market = strings.ToLower(strings.TrimSpace(market))
		if market != "sse" && market != "szse" {
			return nil, fmt.Errorf("news config %s only accepts sse and szse", CNINFOMarketsEnv)
		}
		if _, exists := seenMarkets[market]; exists {
			return nil, fmt.Errorf("news config %s contains duplicate market", CNINFOMarketsEnv)
		}
		seenMarkets[market] = struct{}{}

		endpointID := "cninfo-his-announcement-" + market
		endpointPolicyVersion := "cninfo-endpoint-policy-" + market + "-v2"
		if market == "szse" {
			// Keep the existing SZSE endpoint identity while removing its fixed stock/date filter.
			endpointID = "cninfo-his-announcement"
			endpointPolicyVersion = "cninfo-endpoint-policy-v2"
		}
		effectiveAt := time.Date(2026, time.November, 27, 0, 0, 0, 0, time.UTC)
		entry := feedSourceJSON{
			SourceID: "cninfo", EndpointID: endpointID,
			URL:           "http://www.cninfo.com.cn/new/hisAnnouncement/query",
			PublisherName: "巨潮资讯网", PublisherDomain: "cninfo.com.cn",
			AccessMethod:                  domain.AccessOfficialAPI,
			SourcePolicyVersionID:         "cninfo-source-policy-v2",
			EndpointPolicyVersionID:       endpointPolicyVersion,
			ProviderCode:                  "cninfo",
			ProviderOutputPolicyRef:       "cninfo-provider-output-policy",
			ProviderOutputPolicyVersionID: "cninfo-provider-output-policy-v2",
			RequestParams: map[string]string{
				"pageNum":   "1",
				"pageSize":  strconv.Itoa(pageSize),
				"column":    market,
				"tabName":   "fulltext",
				"seDate":    "{{date_range:" + strconv.Itoa(lookbackDays) + "}}",
				"isHLtitle": "true",
			},
			SourcePolicy: feedSourcePolicyJSON{
				Status:                domain.AuthorizationApproved,
				AllowedAccessMethods:  []domain.AccessMethod{domain.AccessOfficialAPI},
				AllowedPurposes:       []domain.Purpose{domain.PurposeInternalPersonalResearch},
				AllowedContentKinds:   []domain.ContentKind{domain.ContentAbstract, domain.ContentMetadata},
				AllowedStorageModes:   []domain.StorageMode{domain.StorageTransient, domain.StoragePersistentExcerpt, domain.StoragePersistentMetadata},
				AllowedMetadataFields: []string{"announcements.announcementTime"},
				MaxRetentionSeconds:   int64((10 * 365 * 24 * time.Hour).Seconds()),
				EffectiveAt:           effectiveAt,
				EvidenceRef:           "personal-use:cninfo",
			},
			EndpointPolicy: &feedEndpointPolicyJSON{
				Status:                domain.AuthorizationApproved,
				AllowedAccessMethods:  []domain.AccessMethod{domain.AccessOfficialAPI},
				AllowedPurposes:       []domain.Purpose{domain.PurposeInternalPersonalResearch},
				AllowedContentKinds:   []domain.ContentKind{domain.ContentAbstract, domain.ContentMetadata},
				AllowedStorageModes:   []domain.StorageMode{domain.StorageTransient, domain.StoragePersistentExcerpt, domain.StoragePersistentMetadata},
				AllowedMetadataFields: []string{"announcements.announcementTime"},
				EffectiveAt:           effectiveAt,
				EvidenceRef:           "personal-use:" + endpointID,
			},
			URLPolicy: feedURLPolicyJSON{
				AllowedSchemes: []string{"http"},
				AllowedHosts:   []string{"www.cninfo.com.cn"},
				AllowedPorts:   []uint16{80},
			},
			MaxResponseBytes: 1 << 20,
		}
		value, err := convertFeedSource(entry)
		if err != nil {
			return nil, fmt.Errorf("built-in CNINFO source %s is invalid: %w", endpointID, err)
		}
		result = append(result, value)
	}
	return result, nil
}

func configuredPositiveInt(env platformconfig.Env, key string, fallback, minimum, maximum int) (int, error) {
	raw := strings.TrimSpace(env.String(key, ""))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < minimum || value > maximum {
		return 0, fmt.Errorf("news config %s must be between %d and %d", key, minimum, maximum)
	}
	return value, nil
}

func convertFeedSource(entry feedSourceJSON) (FeedSource, error) {
	value := FeedSource{
		SourceID:                               strings.TrimSpace(entry.SourceID),
		EndpointID:                             strings.TrimSpace(entry.EndpointID),
		URL:                                    strings.TrimSpace(entry.URL),
		PublisherName:                          strings.TrimSpace(entry.PublisherName),
		PublisherDomain:                        strings.TrimSpace(entry.PublisherDomain),
		AccessMethod:                           entry.AccessMethod,
		SourcePolicyVersionID:                  strings.TrimSpace(entry.SourcePolicyVersionID),
		ExpectedCurrentSourcePolicyVersionID:   strings.TrimSpace(entry.ExpectedCurrentSourcePolicyVersionID),
		EndpointPolicyVersionID:                strings.TrimSpace(entry.EndpointPolicyVersionID),
		ExpectedCurrentEndpointPolicyVersionID: strings.TrimSpace(entry.ExpectedCurrentEndpointPolicyVersionID),
		ProviderCode:                           strings.TrimSpace(entry.ProviderCode),
		ProviderOutputPolicyRef:                strings.TrimSpace(entry.ProviderOutputPolicyRef),
		ProviderOutputPolicyVersionID:          strings.TrimSpace(entry.ProviderOutputPolicyVersionID),
		MaxResponseBytes:                       entry.MaxResponseBytes,
		RequestParams:                          entry.RequestParams,
	}
	officialAPI := entry.AccessMethod == domain.AccessOfficialAPI
	if !feedIdentifierPattern.MatchString(value.SourceID) ||
		!feedIdentifierPattern.MatchString(value.EndpointID) ||
		!feedIdentifierPattern.MatchString(value.SourcePolicyVersionID) ||
		(value.ExpectedCurrentSourcePolicyVersionID != "" && !feedIdentifierPattern.MatchString(value.ExpectedCurrentSourcePolicyVersionID)) ||
		value.URL == "" || value.URL != entry.URL || value.PublisherName == "" || value.PublisherDomain == "" ||
		(value.AccessMethod != domain.AccessRSS && value.AccessMethod != domain.AccessLicensedFeed && !officialAPI) ||
		value.MaxResponseBytes < 0 || value.MaxResponseBytes > 16<<20 {
		return FeedSource{}, errors.New("invalid Feed source identity or endpoint")
	}
	if (entry.EndpointPolicy == nil && value.EndpointPolicyVersionID != "") ||
		(entry.EndpointPolicy != nil && !feedIdentifierPattern.MatchString(value.EndpointPolicyVersionID)) ||
		(value.ExpectedCurrentEndpointPolicyVersionID != "" && !feedIdentifierPattern.MatchString(value.ExpectedCurrentEndpointPolicyVersionID)) {
		return FeedSource{}, errors.New("invalid Feed endpoint policy version binding")
	}
	if value.ProviderCode != "" {
		if !feedIdentifierPattern.MatchString(value.ProviderCode) ||
			!feedIdentifierPattern.MatchString(value.ProviderOutputPolicyRef) ||
			!feedIdentifierPattern.MatchString(value.ProviderOutputPolicyVersionID) {
			return FeedSource{}, errors.New("invalid Feed provider policy version binding")
		}
	} else if value.ProviderOutputPolicyRef != "" || value.ProviderOutputPolicyVersionID != "" {
		return FeedSource{}, errors.New("provider policy binding requires provider_code")
	}
	// official_api 必须携带启动时锁定的固定 POST 参数；Feed 路径不得携带，避免配置串味。
	if officialAPI && len(value.RequestParams) == 0 {
		return FeedSource{}, errors.New("official_api source requires fixed request_params")
	}
	if !officialAPI && len(value.RequestParams) != 0 {
		return FeedSource{}, errors.New("request_params are only allowed for official_api source")
	}
	for key, item := range value.RequestParams {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(item) == "" || key != strings.TrimSpace(key) {
			return FeedSource{}, errors.New("invalid official_api request_params")
		}
	}

	if entry.SourcePolicy.MaxRetentionSeconds <= 0 ||
		entry.SourcePolicy.MaxRetentionSeconds > math.MaxInt64/int64(time.Second) {
		return FeedSource{}, errors.New("invalid Feed source policy retention")
	}
	value.SourcePolicy = domain.SourcePolicy{
		Status:                entry.SourcePolicy.Status,
		AllowedAccessMethods:  append([]domain.AccessMethod(nil), entry.SourcePolicy.AllowedAccessMethods...),
		AllowedPurposes:       append([]domain.Purpose(nil), entry.SourcePolicy.AllowedPurposes...),
		AllowedContentKinds:   append([]domain.ContentKind(nil), entry.SourcePolicy.AllowedContentKinds...),
		AllowedStorageModes:   append([]domain.StorageMode(nil), entry.SourcePolicy.AllowedStorageModes...),
		AllowedMetadataFields: append([]string(nil), entry.SourcePolicy.AllowedMetadataFields...),
		MaxRetention:          time.Duration(entry.SourcePolicy.MaxRetentionSeconds) * time.Second,
		EffectiveAt:           entry.SourcePolicy.EffectiveAt.UTC(),
		ExpiresAt:             cloneTime(entry.SourcePolicy.ExpiresAt),
		EvidenceRef:           strings.TrimSpace(entry.SourcePolicy.EvidenceRef),
	}
	if entry.EndpointPolicy != nil {
		if entry.EndpointPolicy.MaxRetentionSeconds != nil &&
			(*entry.EndpointPolicy.MaxRetentionSeconds <= 0 ||
				*entry.EndpointPolicy.MaxRetentionSeconds > math.MaxInt64/int64(time.Second)) {
			return FeedSource{}, errors.New("invalid Feed endpoint policy retention")
		}
		var maxRetention *time.Duration
		if entry.EndpointPolicy.MaxRetentionSeconds != nil {
			duration := time.Duration(*entry.EndpointPolicy.MaxRetentionSeconds) * time.Second
			maxRetention = &duration
		}
		value.EndpointPolicy = &domain.EndpointPolicy{
			Status:                entry.EndpointPolicy.Status,
			AllowedAccessMethods:  append([]domain.AccessMethod(nil), entry.EndpointPolicy.AllowedAccessMethods...),
			AllowedPurposes:       append([]domain.Purpose(nil), entry.EndpointPolicy.AllowedPurposes...),
			AllowedContentKinds:   append([]domain.ContentKind(nil), entry.EndpointPolicy.AllowedContentKinds...),
			AllowedStorageModes:   append([]domain.StorageMode(nil), entry.EndpointPolicy.AllowedStorageModes...),
			AllowedMetadataFields: append([]string(nil), entry.EndpointPolicy.AllowedMetadataFields...),
			MaxRetention:          maxRetention,
			EffectiveAt:           entry.EndpointPolicy.EffectiveAt.UTC(),
			ExpiresAt:             cloneTime(entry.EndpointPolicy.ExpiresAt),
			EvidenceRef:           strings.TrimSpace(entry.EndpointPolicy.EvidenceRef),
		}
		endpointPayload, err := json.Marshal(value.EndpointPolicy)
		if err != nil {
			return FeedSource{}, err
		}
		endpointSum := sha256.Sum256(endpointPayload)
		endpointVersion := domain.NewsPolicyVersion{
			PolicyType: domain.NewsPolicyTypeEndpoint, PolicyRef: value.EndpointID,
			PolicyVersion: value.EndpointPolicyVersionID, Payload: endpointPayload,
			PayloadHash: hex.EncodeToString(endpointSum[:]), CreatedAt: time.Now().UTC(),
		}
		if err := domain.ValidateNewsPolicyVersion(endpointVersion); err != nil {
			return FeedSource{}, err
		}
	}
	value.URLPolicy = domain.SourceURLPolicy{
		AllowedSchemes: append([]string(nil), entry.URLPolicy.AllowedSchemes...),
		AllowedHosts:   append([]string(nil), entry.URLPolicy.AllowedHosts...),
		AllowedPorts:   append([]uint16(nil), entry.URLPolicy.AllowedPorts...),
	}
	// CNINFO 的 adjunctUrl 是相对路径，PDF 文件由其静态域名提供。
	// 仅对已登记的 CNINFO 官方 API 来源追加这个精确主机，不开放通配子域名。
	if officialAPI && isCNINFOPublisherDomain(value.PublisherDomain) {
		value.URLPolicy.AllowedHosts = appendUniqueSourceHost(value.URLPolicy.AllowedHosts, "static.cninfo.com.cn")
		value.URLPolicy.AllowedSchemes = appendUniqueSourceScheme(value.URLPolicy.AllowedSchemes, "https")
		value.URLPolicy.AllowedPorts = appendUniqueSourcePort(value.URLPolicy.AllowedPorts, 443)
	}
	if !domain.EvaluateSourceURL(value.URL, value.URLPolicy).Allowed {
		return FeedSource{}, errors.New("Feed endpoint URL is outside its allowlist")
	}

	payload, err := json.Marshal(value.SourcePolicy)
	if err != nil {
		return FeedSource{}, err
	}
	sum := sha256.Sum256(payload)
	version := domain.NewsPolicyVersion{
		PolicyType: domain.NewsPolicyTypeSource, PolicyRef: value.SourceID,
		PolicyVersion: value.SourcePolicyVersionID, Payload: payload,
		PayloadHash: hex.EncodeToString(sum[:]), CreatedAt: time.Now().UTC(),
	}
	if err := domain.ValidateNewsPolicyVersion(version); err != nil {
		return FeedSource{}, err
	}

	retention := defaultFeedIngestRetention
	if value.SourcePolicy.MaxRetention < retention {
		retention = value.SourcePolicy.MaxRetention
	}
	now := time.Now().UTC()
	policyRequests := []domain.CollectionPolicyRequest{
		{
			AccessMethod: value.AccessMethod, Purpose: domain.PurposeInternalPersonalResearch,
			ContentKind: domain.ContentAbstract, StorageMode: domain.StorageTransient, Retention: retention,
		},
		{
			AccessMethod: value.AccessMethod, Purpose: domain.PurposeInternalPersonalResearch,
			ContentKind: domain.ContentAbstract, StorageMode: domain.StoragePersistentExcerpt, Retention: retention,
		},
	}
	for _, fieldPath := range value.SourcePolicy.AllowedMetadataFields {
		policyRequests = append(policyRequests, domain.CollectionPolicyRequest{
			AccessMethod: value.AccessMethod, Purpose: domain.PurposeInternalPersonalResearch,
			ContentKind: domain.ContentMetadata, StorageMode: domain.StoragePersistentMetadata,
			Retention: retention, FieldPath: fieldPath,
		})
	}
	for _, request := range policyRequests {
		decision := domain.EvaluateSourceCollectionPolicy(value.SourcePolicy, value.EndpointPolicy, request, now)
		if !decision.Allowed {
			return FeedSource{}, errors.New("Feed source policy does not authorize the required collection/storage path")
		}
	}
	return value, nil
}

func isCNINFOPublisherDomain(value string) bool {
	host := strings.ToLower(strings.TrimSpace(value))
	return host == "cninfo.com.cn" || host == "www.cninfo.com.cn"
}

func appendUniqueSourceHost(hosts []string, host string) []string {
	for _, existing := range hosts {
		if strings.EqualFold(strings.TrimSpace(existing), host) {
			return hosts
		}
	}
	return append(hosts, host)
}

func appendUniqueSourceScheme(schemes []string, scheme string) []string {
	for _, existing := range schemes {
		if strings.EqualFold(strings.TrimSpace(existing), scheme) {
			return schemes
		}
	}
	return append(schemes, scheme)
}

func appendUniqueSourcePort(ports []uint16, port uint16) []uint16 {
	for _, existing := range ports {
		if existing == port {
			return ports
		}
	}
	return append(ports, port)
}

func cloneFeedSource(value FeedSource) FeedSource {
	value.SourcePolicy.AllowedAccessMethods = append([]domain.AccessMethod(nil), value.SourcePolicy.AllowedAccessMethods...)
	value.SourcePolicy.AllowedPurposes = append([]domain.Purpose(nil), value.SourcePolicy.AllowedPurposes...)
	value.SourcePolicy.AllowedContentKinds = append([]domain.ContentKind(nil), value.SourcePolicy.AllowedContentKinds...)
	value.SourcePolicy.AllowedStorageModes = append([]domain.StorageMode(nil), value.SourcePolicy.AllowedStorageModes...)
	value.SourcePolicy.AllowedMetadataFields = append([]string(nil), value.SourcePolicy.AllowedMetadataFields...)
	value.SourcePolicy.ExpiresAt = cloneTime(value.SourcePolicy.ExpiresAt)
	if value.EndpointPolicy != nil {
		endpoint := *value.EndpointPolicy
		endpoint.AllowedAccessMethods = append([]domain.AccessMethod(nil), endpoint.AllowedAccessMethods...)
		endpoint.AllowedPurposes = append([]domain.Purpose(nil), endpoint.AllowedPurposes...)
		endpoint.AllowedContentKinds = append([]domain.ContentKind(nil), endpoint.AllowedContentKinds...)
		endpoint.AllowedStorageModes = append([]domain.StorageMode(nil), endpoint.AllowedStorageModes...)
		endpoint.AllowedMetadataFields = append([]string(nil), endpoint.AllowedMetadataFields...)
		endpoint.ExpiresAt = cloneTime(endpoint.ExpiresAt)
		if endpoint.MaxRetention != nil {
			retention := *endpoint.MaxRetention
			endpoint.MaxRetention = &retention
		}
		value.EndpointPolicy = &endpoint
	}
	value.URLPolicy.AllowedSchemes = append([]string(nil), value.URLPolicy.AllowedSchemes...)
	value.URLPolicy.AllowedHosts = append([]string(nil), value.URLPolicy.AllowedHosts...)
	value.URLPolicy.AllowedPorts = append([]uint16(nil), value.URLPolicy.AllowedPorts...)
	if value.RequestParams != nil {
		copied := make(map[string]string, len(value.RequestParams))
		for key, item := range value.RequestParams {
			copied[key] = item
		}
		value.RequestParams = copied
	}
	return value
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
