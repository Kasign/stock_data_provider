package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	newsprovider "example.com/stock-analysis-flow/internal/news/adapters/provider"
	newssource "example.com/stock-analysis-flow/internal/news/adapters/source"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
)

const newsFeedStageOutputRegistryVersion = "1.2.0"

type newsFeedStageComposition struct {
	catalog                 *newssource.StaticSourceCatalog
	providerCatalog         *newsprovider.StaticOutputPolicyCatalog
	qualificationCatalog    *newssource.StaticAvailabilityQualificationCatalog
	availabilityQualifier   *newsapp.QualifyCollectedAvailability
	availabilityRecorder    *newsapp.RecordCollectedAvailability
	availabilityReviewer    *newsapp.ReviewCollectedAvailability
	qualificationFieldPaths []string
	registrations           []newsapp.SourceEndpointRegistration
	sourcePolicies          []newsconfig.FeedSource
	providerPolicies        []newsconfig.ProviderOutputPolicyRegistration
	executor                researchflowapplication.StageExecutor
	registry                *stageoutput.Registry
	resourceRefs            []string
}

func newNewsFeedStageComposition(
	ctx context.Context,
	cfg newsconfig.Config,
	client *platformhttpclient.Client,
	repository newsmodulebootstrap.Repository,
) (*newsFeedStageComposition, error) {
	feedSources := cfg.FeedSources()
	providerPolicies := cfg.ProviderOutputPolicies()
	qualifications := cfg.AvailabilityQualifications()
	if len(feedSources) == 0 {
		if len(providerPolicies) > 0 || len(qualifications) > 0 {
			return nil, errors.New("News G1 qualifications/provider policies require explicit trusted Feed source registrations")
		}
		return nil, nil
	}
	if ctx == nil || client == nil || repository == nil {
		return nil, errors.New("News Feed composition requires startup context, shared Platform HTTP Client and News Repository")
	}

	registrations := newsFeedRegistrations(feedSources)
	providerBindings := newsProviderPolicyBindings(providerPolicies)
	if err := validateNewsG1Bindings(registrations, providerBindings, qualifications); err != nil {
		return nil, fmt.Errorf("validate News G1 source/provider/qualification bindings: %w", err)
	}
	sourceCatalog, err := newssource.NewStaticSourceCatalog(registrations)
	if err != nil {
		return nil, fmt.Errorf("validate trusted News Feed source catalog: %w", err)
	}
	var outputPolicyCatalog *newsprovider.StaticOutputPolicyCatalog
	if len(providerBindings) > 0 {
		outputPolicyCatalog, err = newsprovider.NewStaticOutputPolicyCatalog(providerBindings)
		if err != nil {
			return nil, fmt.Errorf("validate trusted News Provider output policy catalog: %w", err)
		}
	}
	qualificationCatalog, err := newssource.NewStaticAvailabilityQualificationCatalog(qualifications)
	if err != nil {
		return nil, fmt.Errorf("validate trusted News availability qualification catalog: %w", err)
	}
	qualificationFieldPaths := newsQualificationFieldPaths(qualifications)
	var availabilityQualifier *newsapp.QualifyCollectedAvailability
	var availabilityRecorder *newsapp.RecordCollectedAvailability
	var availabilityReviewer *newsapp.ReviewCollectedAvailability
	var reviewRuleVersion string
	if len(qualifications) > 0 {
		reviewRuleVersion, err = newsAvailabilityReviewRuleVersion(qualifications)
		if err != nil {
			return nil, fmt.Errorf("resolve News availability review rule version: %w", err)
		}
	}
	if len(qualificationFieldPaths) > 0 {
		availabilityQualifier, err = newsapp.NewQualifyCollectedAvailability(qualificationCatalog)
		if err != nil {
			return nil, fmt.Errorf("create News collected availability qualifier: %w", err)
		}
		var providerResolver newsapp.ProviderOutputPolicyResolver
		if outputPolicyCatalog != nil {
			providerResolver = outputPolicyCatalog
		}
		recordEvidence, err := newsapp.NewRecordAvailabilityEvidence(
			repository, sourceCatalog, providerResolver, newsFeedIngestID,
		)
		if err != nil {
			return nil, fmt.Errorf("create News availability evidence recorder: %w", err)
		}
		availabilityRecorder, err = newsapp.NewRecordCollectedAvailability(recordEvidence)
		if err != nil {
			return nil, fmt.Errorf("create News collected availability recorder: %w", err)
		}
		reviewRule, err := newsapp.NewSourceQualifiedAvailabilityReviewRule(qualificationCatalog, reviewRuleVersion)
		if err != nil {
			return nil, fmt.Errorf("create News source-qualified availability review rule: %w", err)
		}
		reviewDecision, err := newsapp.NewReviewAvailabilityDecision(
			repository, reviewRule, newsFeedIngestID, repository,
		)
		if err != nil {
			return nil, fmt.Errorf("create News availability decision reviewer: %w", err)
		}
		availabilityReviewer, err = newsapp.NewReviewCollectedAvailability(reviewDecision, reviewRuleVersion)
		if err != nil {
			return nil, fmt.Errorf("create News collected availability reviewer: %w", err)
		}
	}
	policies := make(map[string]newsconfig.FeedSource, len(feedSources))
	for _, source := range feedSources {
		if existing, ok := policies[source.SourceID]; ok {
			if existing.SourcePolicyVersionID != source.SourcePolicyVersionID ||
				existing.ExpectedCurrentSourcePolicyVersionID != source.ExpectedCurrentSourcePolicyVersionID {
				return nil, fmt.Errorf("News Feed source %q has conflicting policy version expectations", source.SourceID)
			}
			continue
		}
		policies[source.SourceID] = source
	}

	transport, err := newssource.NewPlatformEndpointTransport(client, registrations)
	if err != nil {
		return nil, fmt.Errorf("bind News Feed endpoints to Platform HTTP Client: %w", err)
	}
	collect, err := newsapp.NewCollectSourceWithPolicyResolver(sourceCatalog, transport, repository)
	if err != nil {
		return nil, fmt.Errorf("create News Feed CollectSource use case: %w", err)
	}
	ingest, err := newsapp.NewIngestCollectedSourceWithProviderPolicies(
		repository, newsFeedIngestID, sourceCatalog, outputPolicyCatalog,
	)
	if err != nil {
		return nil, fmt.Errorf("create News Feed IngestCollectedSource use case: %w", err)
	}
	var adapter *newsstage.FeedCollectionAdapter
	if availabilityReviewer != nil {
		adapter, err = newsstage.NewFeedCollectionAdapterWithAvailabilityReview(
			registrations, collect, ingest, availabilityQualifier, qualificationFieldPaths,
			availabilityRecorder, availabilityReviewer,
		)
	} else if availabilityQualifier != nil {
		adapter, err = newsstage.NewFeedCollectionAdapterWithAvailabilityRecording(
			registrations, collect, ingest, availabilityQualifier, qualificationFieldPaths, availabilityRecorder,
		)
	} else {
		adapter, err = newsstage.NewFeedCollectionAdapter(registrations, collect, ingest)
	}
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
	policySourceIDs := make([]string, 0, len(policies))
	for sourceID := range policies {
		policySourceIDs = append(policySourceIDs, sourceID)
	}
	sort.Strings(policySourceIDs)

	sourcePolicies := make([]newsconfig.FeedSource, 0, len(policies))
	for _, sourceID := range policySourceIDs {
		sourcePolicies = append(sourcePolicies, policies[sourceID])
	}
	return &newsFeedStageComposition{
		catalog: sourceCatalog, providerCatalog: outputPolicyCatalog,
		qualificationCatalog:    qualificationCatalog,
		availabilityQualifier:   availabilityQualifier,
		availabilityRecorder:    availabilityRecorder,
		availabilityReviewer:    availabilityReviewer,
		qualificationFieldPaths: qualificationFieldPaths,
		registrations:           registrations, sourcePolicies: sourcePolicies,
		providerPolicies: providerPolicies,
		executor:         newsFeedStageExecutor{adapter: adapter},
		resourceRefs:     resourceRefs,
	}, nil
}

// newsQualificationFieldPaths extracts the only field paths that G3 may
// qualify. Callers cannot supply arbitrary paths at collection time.
func newsQualificationFieldPaths(qualifications []newsapp.AvailabilitySourceQualification) []string {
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

// newsAvailabilityReviewRuleVersion resolves the single review rule version
// declared by the trusted startup qualification catalog. A mixture of versions
// cannot be represented by one source-bound rule instance, so it fails closed
// instead of silently reviewing evidence under the wrong semantics.
func newsAvailabilityReviewRuleVersion(qualifications []newsapp.AvailabilitySourceQualification) (string, error) {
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

func newsFeedIngestID() string {
	value, err := (researchflowIDGenerator{}).NewRef(context.Background(), "news")
	if err != nil {
		return ""
	}
	return value
}

type newsFeedStageExecutor struct {
	adapter *newsstage.FeedCollectionAdapter
}

func (e newsFeedStageExecutor) ExecuteStage(
	ctx context.Context,
	request researchflowapplication.StageExecutionRequest,
) (researchflowapplication.StageExecutionResult, error) {
	if request.Stage.Code != newsstage.CollectFeedsStageCode {
		return researchflowapplication.StageExecutionResult{}, fmt.Errorf("News Feed Stage Executor does not support stage code %q", request.Stage.Code)
	}
	policyRegistry, policyErr := resourcepolicy.NewRegistry()
	if policyErr != nil || e.adapter == nil ||
		request.ResourcePolicy.PolicyRef != resourcepolicy.NewsFeedConfiguredSourcesRef ||
		len(request.ResourcePolicy.AllowedProviderCodes) != 0 ||
		len(request.ResourcePolicy.AllowedSourceEndpointRefs) == 0 ||
		policyRegistry.ValidateSnapshot(request.ResourcePolicy) != nil {
		return failedNewsFeedStage("news_feed_resource_policy_invalid"), nil
	}
	output, err := e.adapter.Execute(ctx, request.Run.Ref, request.Stage.Code, request.ResourcePolicy.AllowedSourceEndpointRefs)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return researchflowapplication.StageExecutionResult{}, ctxErr
		}
		return failedNewsFeedStage("news_feed_adapter_failed"), nil
	}
	providerResult := &stageoutput.ProviderResult{
		OutputType: output.OutputType, SchemaVersion: output.SchemaVersion,
		Payload: output.Payload, QualitySummary: output.QualitySummary,
		DiagnosticRefs: []string{},
	}
	var payload newsstage.FeedCollectionOutput
	if err := json.Unmarshal(output.Payload, &payload); err != nil {
		return failedNewsFeedStage("news_feed_output_invalid"), nil
	}
	switch payload.Status {
	case "success", "empty":
		return researchflowapplication.StageExecutionResult{
			AttemptStatus:  researchflowdomain.AttemptSucceeded,
			StageStatus:    researchflowdomain.StageSucceeded,
			ProviderResult: providerResult,
		}, nil
	case "partial":
		if output.Retryable {
			return researchflowapplication.StageExecutionResult{
				AttemptStatus:  researchflowdomain.AttemptFailed,
				StageStatus:    researchflowdomain.StageRetryWait,
				ProviderResult: providerResult,
				ReasonCodes:    []string{"news_feed_retryable_source_failure"},
			}, nil
		}
		return researchflowapplication.StageExecutionResult{
			AttemptStatus:  researchflowdomain.AttemptDegraded,
			StageStatus:    researchflowdomain.StageDegraded,
			ProviderResult: providerResult,
			ReasonCodes:    output.ReasonCodes,
		}, nil
	case "failed_retryable":
		return researchflowapplication.StageExecutionResult{
			AttemptStatus:  researchflowdomain.AttemptFailed,
			StageStatus:    researchflowdomain.StageRetryWait,
			ProviderResult: providerResult,
			ReasonCodes:    []string{"news_feed_retryable_source_failure"},
		}, nil
	case "failed":
		reason := payload.FailureCode
		if reason == "" {
			reason = "news_feed_collection_failed"
		}
		return failedNewsFeedStageWithOutput(reason, providerResult), nil
	default:
		return failedNewsFeedStage("news_feed_status_invalid"), nil
	}
}

func failedNewsFeedStage(reasonCode string) researchflowapplication.StageExecutionResult {
	return researchflowapplication.StageExecutionResult{
		AttemptStatus: researchflowdomain.AttemptFailed,
		StageStatus:   researchflowdomain.StageFailed,
		ReasonCodes:   []string{reasonCode},
	}
}

func failedNewsFeedStageWithOutput(reasonCode string, output *stageoutput.ProviderResult) researchflowapplication.StageExecutionResult {
	result := failedNewsFeedStage(reasonCode)
	result.ProviderResult = output
	return result
}

func newsFeedRegistrations(feedSources []newsconfig.FeedSource) []newsapp.SourceEndpointRegistration {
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

func newsProviderPolicyBindings(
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

func validateNewsG1Bindings(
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
		if !newsPolicyAllowsField(registration.SourcePolicy.AllowedMetadataFields, qualification.FieldPath) ||
			!newsPolicyAllowsField(registration.EndpointPolicy.AllowedMetadataFields, qualification.FieldPath) {
			return fmt.Errorf("News qualification %q field path is not authorized by source/endpoint policies", qualification.QualificationRef)
		}
		if qualification.ProviderCode != "" {
			binding, exists := providerByCode[qualification.ProviderCode]
			if !exists || binding.PolicyRef != qualification.ProviderOutputPolicyRef ||
				binding.PolicyVersion != qualification.ProviderOutputPolicyVersionID ||
				!newsPolicyAllowsField(binding.Policy.AllowedMetadataFields, qualification.FieldPath) {
				return fmt.Errorf("News qualification %q has no matching provider policy authorization", qualification.QualificationRef)
			}
		}
	}
	return nil
}

func newsPolicyAllowsField(values []string, fieldPath string) bool {
	for _, value := range values {
		if value == fieldPath {
			return true
		}
	}
	return false
}
