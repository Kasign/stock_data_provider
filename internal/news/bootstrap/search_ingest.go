package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"

	newsprovider "example.com/stock-analysis-flow/internal/news/adapters/provider"
	newssource "example.com/stock-analysis-flow/internal/news/adapters/source"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
)

type SearchCandidateIngestResult struct {
	Status       string
	NewsIDs      []string
	Ingested     int
	Failed       int
	FailureCode  string
	ProviderRuns []SearchProviderIngestResult
}

type SearchProviderIngestResult struct {
	ProviderCode string
	Status       string
	Ingested     int
	Failed       int
	FailureCode  string
}

type SearchCandidateIngestor struct {
	useCase       *newsapp.IngestProviderCandidate
	registrations map[string]newsapp.SourceEndpointRegistration
	policies      map[string]newsconfig.ProviderOutputPolicyRegistration
}

func newSearchCandidateIngestor(
	cfg newsconfig.Config,
	providerCodes []string,
	repository *Repository,
	newID func() string,
) (*SearchCandidateIngestor, error) {
	if len(providerCodes) == 0 {
		return nil, nil
	}
	if repository == nil || repository.ports == nil || newID == nil {
		return nil, errors.New("News Search candidate ingestion dependencies are unavailable")
	}
	policies := cfg.ProviderOutputPolicies()
	policyByCode := make(map[string]newsconfig.ProviderOutputPolicyRegistration, len(policies))
	for _, policy := range policies {
		policyByCode[policy.ProviderCode] = policy
	}
	endpoints := map[string]string{
		"bocha":   cfg.Bocha().Endpoint(),
		"tavily":  cfg.Tavily().Endpoint(),
		"brave":   cfg.Brave().Endpoint(),
		"searxng": cfg.SearXNG().Endpoint(),
	}
	registrations := make([]newsapp.SourceEndpointRegistration, 0, len(providerCodes))
	registrationByCode := make(map[string]newsapp.SourceEndpointRegistration, len(providerCodes))
	for _, code := range providerCodes {
		policy, exists := policyByCode[code]
		if !exists {
			continue
		}
		endpoint := strings.TrimSpace(endpoints[code])
		parsed, err := url.Parse(endpoint)
		if err != nil || !parsed.IsAbs() || parsed.Hostname() == "" {
			continue
		}
		sourceID := "search-" + code
		payload, err := json.Marshal(policy.Policy)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(payload)
		sourceVersion := "search-" + hex.EncodeToString(sum[:8])
		registration := newsapp.SourceEndpointRegistration{
			SourceID:     sourceID,
			EndpointID:   "search-api",
			Enabled:      true,
			URL:          endpoint,
			AccessMethod: newsdomain.AccessOfficialAPI,
			SourcePolicy: newsdomain.SourcePolicy{
				Status:               policy.Policy.Status,
				AllowedAccessMethods: []newsdomain.AccessMethod{newsdomain.AccessOfficialAPI},
				AllowedPurposes:      append([]newsdomain.Purpose(nil), policy.Policy.AllowedPurposes...),
				AllowedContentKinds:  append([]newsdomain.ContentKind(nil), policy.Policy.AllowedContentKinds...),
				AllowedStorageModes:  append([]newsdomain.StorageMode(nil), policy.Policy.AllowedStorageModes...),
				MaxRetention:         policy.Policy.MaxPersistenceRetention,
				EffectiveAt:          policy.Policy.EffectiveAt,
				ExpiresAt:            policy.Policy.ExpiresAt,
				EvidenceRef:          policy.Policy.EvidenceRef,
			},
			SourcePolicyVersionID:         sourceVersion,
			ProviderCode:                  code,
			ProviderOutputPolicyRef:       policy.PolicyRef,
			ProviderOutputPolicyVersionID: policy.PolicyVersion,
			URLPolicy: newsdomain.SourceURLPolicy{
				AllowedSchemes: []string{"http", "https"},
				AllowedHosts:   []string{strings.ToLower(parsed.Hostname())},
				AllowAnyHost:   true,
			},
		}
		registrations = append(registrations, registration)
		registrationByCode[code] = registration
	}
	if len(registrations) == 0 {
		return &SearchCandidateIngestor{registrations: registrationByCode, policies: policyByCode}, nil
	}
	catalog, err := newssource.NewStaticSourceCatalog(registrations)
	if err != nil {
		return nil, err
	}
	bindings := providerPolicyBindings(policies)
	policyCatalog, err := newsprovider.NewStaticOutputPolicyCatalog(bindings)
	if err != nil {
		return nil, err
	}
	useCase, err := newsapp.NewIngestProviderCandidate(repository.ports, newID, catalog, policyCatalog)
	if err != nil {
		return nil, err
	}
	return &SearchCandidateIngestor{
		useCase: useCase, registrations: registrationByCode, policies: policyByCode,
	}, nil
}

func (i *SearchCandidateIngestor) Ingest(
	ctx context.Context,
	runKey string,
	targetSymbol, targetName string,
	candidates []newsdomain.Candidate,
) SearchCandidateIngestResult {
	result := SearchCandidateIngestResult{Status: "success", NewsIDs: []string{}}
	if i == nil || i.useCase == nil || ctx == nil || strings.TrimSpace(runKey) == "" {
		return SearchCandidateIngestResult{Status: "skipped", FailureCode: "search_ingest_not_configured"}
	}
	providerResults := make(map[string]*SearchProviderIngestResult)
	seenNews := make(map[string]struct{})
	for _, original := range candidates {
		if err := ctx.Err(); err != nil {
			result.Status = "partial"
			result.FailureCode = "context_cancelled"
			result.Failed++
			break
		}
		candidate := original
		if symbol := strings.TrimSpace(targetSymbol); symbol != "" && containsSearchSecurityReference(
			symbol, candidate.Title+" "+candidate.ProviderSummary,
		) {
			candidate.SubjectRefs = append(candidate.SubjectRefs, symbol)
		} else if name := strings.TrimSpace(targetName); name != "" && containsSearchCompanyNameReference(
			name, candidate.Title+" "+candidate.ProviderSummary,
		) {
			candidate.SubjectRefs = append(candidate.SubjectRefs, strings.TrimSpace(targetSymbol))
		}
		code := strings.TrimSpace(candidate.ProviderCode)
		providerResult := providerResults[code]
		if providerResult == nil {
			providerResult = &SearchProviderIngestResult{ProviderCode: code}
			providerResults[code] = providerResult
		}
		registration, exists := i.registrations[code]
		policy, policyExists := i.policies[code]
		if !exists || !policyExists || policy.Policy.MaxPersistenceRetention <= 0 {
			providerResult.Failed++
			providerResult.FailureCode = "provider_persistence_not_allowed"
			result.Failed++
			continue
		}
		if candidate.SourceItemID == "" {
			candidate.SourceItemID = candidate.ProviderItemID
		}
		identity := strings.TrimSpace(candidate.CanonicalURL)
		if identity == "" {
			identity = strings.TrimSpace(candidate.RawURL)
		}
		if identity == "" {
			identity = strings.TrimSpace(candidate.ProviderItemID)
		}
		if identity == "" {
			identity = strings.TrimSpace(candidate.Title)
		}
		digest := sha256.Sum256([]byte(runKey + "\x00" + code + "\x00" + identity))
		idempotencyKey := "search-" + hex.EncodeToString(digest[:])
		observation, err := i.useCase.Execute(ctx, newsapp.IngestProviderCandidateRequest{
			SourceID:       registration.SourceID,
			EndpointID:     registration.EndpointID,
			IdempotencyKey: idempotencyKey,
			Candidate:      candidate,
			Purpose:        newsdomain.PurposeInternalPersonalResearch,
			ContentKind:    newsdomain.ContentAbstract,
			StorageMode:    newsdomain.StoragePersistentExcerpt,
			Retention:      policy.Policy.MaxPersistenceRetention,
		})
		if err != nil || observation.NewsID == "" {
			providerResult.Failed++
			providerResult.FailureCode = "candidate_ingest_failed"
			result.Failed++
			continue
		}
		providerResult.Ingested++
		result.Ingested++
		if _, exists := seenNews[observation.NewsID]; !exists {
			seenNews[observation.NewsID] = struct{}{}
			result.NewsIDs = append(result.NewsIDs, observation.NewsID)
		}
	}
	for _, value := range providerResults {
		switch {
		case value.Failed > 0 && value.Ingested > 0:
			value.Status = "partial"
		case value.Failed > 0:
			value.Status = "failed"
		default:
			value.Status = "success"
		}
		result.ProviderRuns = append(result.ProviderRuns, *value)
	}
	sort.Slice(result.ProviderRuns, func(a, b int) bool {
		return result.ProviderRuns[a].ProviderCode < result.ProviderRuns[b].ProviderCode
	})
	if result.Failed > 0 && result.Ingested > 0 {
		result.Status = "partial"
	} else if result.Failed > 0 {
		result.Status = "failed"
	} else if result.Ingested == 0 {
		result.Status = "empty"
	}
	return result
}

func publishSearchSourcePolicies(
	ctx context.Context,
	ingestor *SearchCandidateIngestor,
	repository interface {
		newsapp.NewsPolicyVersionWriter
	},
) error {
	if ingestor == nil || len(ingestor.registrations) == 0 {
		return nil
	}
	if ctx == nil || repository == nil {
		return errors.New("News Search policy publication dependencies are unavailable")
	}
	publisher, err := newsapp.NewPublishNewsPolicyVersion(repository)
	if err != nil {
		return err
	}
	codes := make([]string, 0, len(ingestor.registrations))
	for code := range ingestor.registrations {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		registration := ingestor.registrations[code]
		if err := ctx.Err(); err != nil {
			return err
		}
		payload, err := json.Marshal(registration.SourcePolicy)
		if err != nil {
			return err
		}
		if err := publisher.Execute(ctx, newsdomain.NewsPolicyTypeSource, registration.SourceID,
			registration.SourcePolicyVersionID, payload); err != nil {
			return err
		}
	}
	return nil
}

func containsSearchCompanyNameReference(companyName, text string) bool {
	companyName = strings.ToLower(strings.Join(strings.Fields(companyName), " "))
	if len([]rune(companyName)) < 3 || companyName == "" {
		return false
	}
	text = strings.ToLower(strings.Join(strings.Fields(text), " "))
	return strings.Contains(text, companyName)
}

func containsSearchSecurityReference(symbol, text string) bool {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	text = strings.ToUpper(text)
	if symbol == "" || text == "" {
		return false
	}
	if strings.Contains(text, symbol) {
		return true
	}
	code := strings.SplitN(symbol, ".", 2)[0]
	if len(code) != 6 {
		return false
	}
	for index := 0; index+len(code) <= len(text); index++ {
		if text[index:index+len(code)] != code {
			continue
		}
		leftOK := index == 0 || !isASCIIDigit(text[index-1])
		right := index + len(code)
		rightOK := right == len(text) || !isASCIIDigit(text[right])
		if leftOK && rightOK {
			return true
		}
	}
	return false
}

func isASCIIDigit(value byte) bool {
	return value >= '0' && value <= '9'
}
