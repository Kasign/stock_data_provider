package stage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

const (
	CollectFeedsStageCode               = "news.collect_feeds"
	CollectFeedsOutputType              = "news.feed_collection"
	CollectFeedsSchemaVersion           = "1.0.0"
	CollectFeedsPayloadSchemaRef        = "doc/researchflow/schema/news-feed-collection-output-1.0.0.schema.json"
	CollectFeedsQualitySummarySchemaRef = "doc/researchflow/schema/news-feed-collection-quality-1.0.0.schema.json"
	defaultFeedEntryLimit               = 200
	defaultFeedRetention                = 10 * 365 * 24 * time.Hour
)

var ErrFeedCollectionAdapterRequired = errors.New("news stage: Feed collection use cases and registrations are required")

type FeedCollectionOutput struct {
	Status              string              `json:"status"`
	FailureCode         string              `json:"failure_code"`
	SourceCount         int                 `json:"source_count"`
	SuccessSourceCount  int                 `json:"success_source_count"`
	EmptySourceCount    int                 `json:"empty_source_count"`
	SkippedSourceCount  int                 `json:"skipped_source_count"`
	FailedSourceCount   int                 `json:"failed_source_count"`
	CollectedEntryCount int                 `json:"collected_entry_count"`
	IngestedCount       int                 `json:"ingested_count"`
	Sources             []FeedSourceOutcome `json:"sources"`
}

type FeedSourceOutcome struct {
	SourceID       string   `json:"source_id"`
	EndpointID     string   `json:"endpoint_id"`
	Status         string   `json:"status"`
	CollectedCount int      `json:"collected_count"`
	IngestedCount  int      `json:"ingested_count"`
	NewsIDs        []string `json:"news_ids"`
	ErrorCode      string   `json:"error_code"`
	Retryable      bool     `json:"retryable"`
	WarningCode    string   `json:"warning_code,omitempty"`
	WarningDetail  string   `json:"warning_detail,omitempty"`
}

type FeedCollectionQualitySummary struct {
	Status              string `json:"status"`
	SourceCount         int    `json:"source_count"`
	SuccessSourceCount  int    `json:"success_source_count"`
	EmptySourceCount    int    `json:"empty_source_count"`
	SkippedSourceCount  int    `json:"skipped_source_count"`
	FailedSourceCount   int    `json:"failed_source_count"`
	CollectedEntryCount int    `json:"collected_entry_count"`
	IngestedCount       int    `json:"ingested_count"`
}

type FeedCollectionResult struct {
	OutputType     string
	SchemaVersion  string
	Payload        json.RawMessage
	QualitySummary json.RawMessage
	Retryable      bool
	ReasonCodes    []string
	// QualifiedAvailability is an in-process G3 artifact for G4/G5. It is not
	// part of the frozen Stage payload and is never serialized to Stage output.
	QualifiedAvailability []app.QualifiedCollectedAvailability `json:"-"`
}

type FeedSourceCollector interface {
	Execute(context.Context, app.CollectSourceRequest) (app.CollectSourceResult, error)
}

type FeedSourceIngester interface {
	Execute(context.Context, app.IngestCollectedSourceRequest) ([]domain.Observation, error)
}

// FeedSourceIngesterWithVersions returns the persisted Observation together
// with the exact Version written in the same transaction. G4 requires this
// binding; a plain Observation-only ingester is not sufficient once a recorder
// is configured.
type FeedSourceIngesterWithVersions interface {
	FeedSourceIngester
	ExecuteWithVersions(context.Context, app.IngestCollectedSourceRequest) ([]app.IngestCollectedSourceResult, error)
}

// CollectedAvailabilityRecorder is the G4 boundary. It records already
// qualified candidates; it never creates a Decision or available_at value.
type CollectedAvailabilityRecorder interface {
	Execute(context.Context, app.RecordCollectedAvailabilityRequest) ([]domain.AvailabilityEvidence, error)
}

// CollectedAvailabilityQualifier is the G3 boundary. It consumes an already
// collected result and returns untrusted availability candidates; it never
// records Evidence or reaches available_at.
type CollectedAvailabilityQualifier interface {
	Execute(context.Context, app.QualifyCollectedAvailabilityRequest) ([]app.QualifiedCollectedAvailability, error)
}

// CollectedAvailabilityReviewer is the G5 boundary. It reviews only the
// Evidence returned by the G4 recorder in this same execution, producing
// append-only Decisions through the source-bound rule and binding resolver.
type CollectedAvailabilityReviewer interface {
	Execute(context.Context, app.ReviewCollectedAvailabilityRequest) ([]domain.AvailabilityDecision, error)
}

type FeedCollectionAdapter struct {
	registrations           []app.SourceEndpointRegistration
	collect                 FeedSourceCollector
	ingest                  FeedSourceIngester
	availabilityQualifier   CollectedAvailabilityQualifier
	qualificationFieldPaths []string
	availabilityRecorder    CollectedAvailabilityRecorder
	availabilityReviewer    CollectedAvailabilityReviewer
}

func NewFeedCollectionAdapter(
	registrations []app.SourceEndpointRegistration,
	collect FeedSourceCollector,
	ingest FeedSourceIngester,
) (*FeedCollectionAdapter, error) {
	if len(registrations) == 0 || collect == nil || ingest == nil {
		return nil, ErrFeedCollectionAdapterRequired
	}
	owned := make([]app.SourceEndpointRegistration, len(registrations))
	copy(owned, registrations)
	sort.Slice(owned, func(i, j int) bool {
		if owned[i].SourceID != owned[j].SourceID {
			return owned[i].SourceID < owned[j].SourceID
		}
		return owned[i].EndpointID < owned[j].EndpointID
	})
	for i, registration := range owned {
		if strings.TrimSpace(registration.SourceID) == "" ||
			strings.TrimSpace(registration.EndpointID) == "" ||
			!registration.Enabled || registration.SourcePolicy.MaxRetention <= 0 ||
			(i > 0 && owned[i-1].SourceID == registration.SourceID && owned[i-1].EndpointID == registration.EndpointID) {
			return nil, ErrFeedCollectionAdapterRequired
		}
	}
	return &FeedCollectionAdapter{registrations: owned, collect: collect, ingest: ingest}, nil
}

// NewFeedCollectionAdapterWithAvailabilityQualifier adds the G3 in-memory
// qualification step. Field paths are supplied only by the trusted startup
// qualification catalog and are copied/deduplicated before use.
func NewFeedCollectionAdapterWithAvailabilityQualifier(
	registrations []app.SourceEndpointRegistration,
	collect FeedSourceCollector,
	ingest FeedSourceIngester,
	qualifier CollectedAvailabilityQualifier,
	fieldPaths []string,
) (*FeedCollectionAdapter, error) {
	adapter, err := NewFeedCollectionAdapter(registrations, collect, ingest)
	if err != nil {
		return nil, err
	}
	if qualifier == nil || len(fieldPaths) == 0 {
		return nil, ErrFeedCollectionAdapterRequired
	}
	ownedPaths := make([]string, 0, len(fieldPaths))
	seen := make(map[string]struct{}, len(fieldPaths))
	for _, fieldPath := range fieldPaths {
		fieldPath = strings.TrimSpace(fieldPath)
		if fieldPath == "" {
			return nil, ErrFeedCollectionAdapterRequired
		}
		if _, exists := seen[fieldPath]; exists {
			continue
		}
		seen[fieldPath] = struct{}{}
		ownedPaths = append(ownedPaths, fieldPath)
	}
	sort.Strings(ownedPaths)
	adapter.availabilityQualifier = qualifier
	adapter.qualificationFieldPaths = ownedPaths
	return adapter, nil
}

// NewFeedCollectionAdapterWithAvailabilityRecording adds the G4 in-process
// Evidence recording step after a successful formal ingest. The ingester must
// expose persisted Version bindings; the frozen Stage payload is unchanged.
func NewFeedCollectionAdapterWithAvailabilityRecording(
	registrations []app.SourceEndpointRegistration,
	collect FeedSourceCollector,
	ingest FeedSourceIngester,
	qualifier CollectedAvailabilityQualifier,
	fieldPaths []string,
	recorder CollectedAvailabilityRecorder,
) (*FeedCollectionAdapter, error) {
	adapter, err := NewFeedCollectionAdapterWithAvailabilityQualifier(registrations, collect, ingest, qualifier, fieldPaths)
	if err != nil {
		return nil, err
	}
	if recorder == nil {
		return nil, ErrFeedCollectionAdapterRequired
	}
	if _, ok := ingest.(FeedSourceIngesterWithVersions); !ok {
		return nil, ErrFeedCollectionAdapterRequired
	}
	adapter.availabilityRecorder = recorder
	return adapter, nil
}

// NewFeedCollectionAdapterWithAvailabilityReview adds the G5 in-process review
// step after G4 Evidence recording. The reviewer receives only Evidence
// returned by this execution's recorder; the frozen Stage payload is unchanged.
func NewFeedCollectionAdapterWithAvailabilityReview(
	registrations []app.SourceEndpointRegistration,
	collect FeedSourceCollector,
	ingest FeedSourceIngester,
	qualifier CollectedAvailabilityQualifier,
	fieldPaths []string,
	recorder CollectedAvailabilityRecorder,
	reviewer CollectedAvailabilityReviewer,
) (*FeedCollectionAdapter, error) {
	adapter, err := NewFeedCollectionAdapterWithAvailabilityRecording(
		registrations, collect, ingest, qualifier, fieldPaths, recorder,
	)
	if err != nil {
		return nil, err
	}
	if reviewer == nil {
		return nil, ErrFeedCollectionAdapterRequired
	}
	adapter.availabilityReviewer = reviewer
	return adapter, nil
}

// SourceEndpointResourceRef is the stable, URL-free Source/Endpoint identity used for collection requests.
func SourceEndpointResourceRef(sourceID, endpointID string) string {
	if !validFeedResourceID(sourceID) || !validFeedResourceID(endpointID) {
		return ""
	}
	return sourceID + "/" + endpointID
}

// SourceEndpointSnapshotRef fingerprints the complete startup registration. A Run stores
// this opaque digest, not the endpoint URL or policy payload, so a restarted Worker cannot
// silently execute an older Run against a changed endpoint configuration.
func SourceEndpointSnapshotRef(registration app.SourceEndpointRegistration) string {
	identity := SourceEndpointResourceRef(registration.SourceID, registration.EndpointID)
	if identity == "" {
		return ""
	}
	raw, err := json.Marshal(registration)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	return identity + "@" + hex.EncodeToString(digest[:])
}

func validFeedResourceID(value string) bool {
	if value == "" || value != strings.TrimSpace(value) || len(value) > 128 {
		return false
	}
	first := value[0]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || (first >= '0' && first <= '9')) {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z') && !(char >= 'A' && char <= 'Z') &&
			!(char >= '0' && char <= '9') && char != '.' && char != '_' && char != '-' {
			return false
		}
	}
	return true
}

func splitSourceEndpointResourceRef(value string) (string, string, bool) {
	parts := strings.Split(value, "@")
	if len(parts) != 2 || len(parts[1]) != sha256.Size*2 || parts[1] != strings.ToLower(parts[1]) {
		return "", "", false
	}
	if _, err := hex.DecodeString(parts[1]); err != nil {
		return "", "", false
	}
	identity := strings.Split(parts[0], "/")
	if len(identity) != 2 || !validFeedResourceID(identity[0]) || !validFeedResourceID(identity[1]) {
		return "", "", false
	}
	return identity[0], identity[1], true
}

// Execute runs only the Source/Endpoint identities captured in the immutable Run resource snapshot.
// It persists authorized excerpts through the unified Application ingest use case;
// StageOutput contains identifiers and counters only, never article content or URLs.
func (a *FeedCollectionAdapter) Execute(
	ctx context.Context,
	runID, stageCode string,
	allowedSourceEndpointRefs []string,
) (FeedCollectionResult, error) {
	if a == nil || a.collect == nil || a.ingest == nil || ctx == nil ||
		strings.TrimSpace(runID) == "" || stageCode != CollectFeedsStageCode || len(allowedSourceEndpointRefs) == 0 {
		return FeedCollectionResult{}, ErrFeedCollectionAdapterRequired
	}
	registrations := make(map[string]app.SourceEndpointRegistration, len(a.registrations))
	for _, registration := range a.registrations {
		registrations[SourceEndpointSnapshotRef(registration)] = registration
	}
	resourceRefs := append([]string(nil), allowedSourceEndpointRefs...)
	for i, ref := range resourceRefs {
		if ref != strings.TrimSpace(ref) {
			return FeedCollectionResult{}, ErrFeedCollectionAdapterRequired
		}
		if _, _, ok := splitSourceEndpointResourceRef(ref); !ok {
			return FeedCollectionResult{}, ErrFeedCollectionAdapterRequired
		}
		for j := 0; j < i; j++ {
			if resourceRefs[j] == ref {
				return FeedCollectionResult{}, ErrFeedCollectionAdapterRequired
			}
		}
	}
	sort.Strings(resourceRefs)
	output := FeedCollectionOutput{
		Status: "success", SourceCount: len(resourceRefs),
		Sources: make([]FeedSourceOutcome, 0, len(resourceRefs)),
	}
	reasonSet := make(map[string]struct{})
	retryableFailureCount := 0
	allQualifiedAvailability := make([]app.QualifiedCollectedAvailability, 0)
	// Availability evidence/review enriches News records but is not required for
	// the records themselves to be useful. Keep a successful ingest successful;
	// expose enrichment failures as warnings instead of hiding persisted News IDs.
	setAvailabilityWarning := func(outcome *FeedSourceOutcome, warningCode string, cause error, reason string) {
		outcome.WarningCode = warningCode
		if cause != nil {
			outcome.WarningDetail = cause.Error()
		}
		reasonSet[reason] = struct{}{}
	}
	for _, resourceRef := range resourceRefs {
		if err := ctx.Err(); err != nil {
			return FeedCollectionResult{}, err
		}
		sourceID, endpointID, _ := splitSourceEndpointResourceRef(resourceRef)
		registration, exists := registrations[resourceRef]
		if !exists {
			output.SkippedSourceCount++
			output.Sources = append(output.Sources, FeedSourceOutcome{
				SourceID: sourceID, EndpointID: endpointID, Status: "skipped",
				NewsIDs: []string{}, ErrorCode: "source_registration_unavailable",
			})
			reasonSet["news_feed_source_skipped"] = struct{}{}
			continue
		}
		retention := defaultFeedRetention
		if registration.SourcePolicy.MaxRetention < retention {
			retention = registration.SourcePolicy.MaxRetention
		}
		outcome := FeedSourceOutcome{
			SourceID: registration.SourceID, EndpointID: registration.EndpointID,
			Status: "success", NewsIDs: []string{},
		}
		collection, err := a.collect.Execute(ctx, app.CollectSourceRequest{
			SourceID: registration.SourceID, EndpointID: registration.EndpointID,
			Purpose:     domain.PurposeInternalPersonalResearch,
			ContentKind: domain.ContentAbstract, StorageMode: domain.StorageTransient,
			Retention: retention, MaxEntries: defaultFeedEntryLimit,
		})
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return FeedCollectionResult{}, ctxErr
			}
			var collectionErr *app.SourceCollectionError
			if errors.As(err, &collectionErr) {
				outcome.ErrorCode = collectionErr.Code
				outcome.Retryable = collectionErr.Retryable
				if collectionErr.Skipped {
					outcome.Status = "skipped"
					output.SkippedSourceCount++
					reasonSet["news_feed_source_skipped"] = struct{}{}
				} else {
					outcome.Status = "failed"
					output.FailedSourceCount++
					reasonSet[feedCollectionFailureReason(collectionErr)] = struct{}{}
					if collectionErr.Retryable {
						retryableFailureCount++
					}
				}
			} else {
				outcome.Status = "failed"
				outcome.ErrorCode = "source_collection_failed"
				output.FailedSourceCount++
				reasonSet["news_feed_source_failed"] = struct{}{}
			}
			output.Sources = append(output.Sources, outcome)
			continue
		}
		outcome.CollectedCount = len(collection.Entries)
		output.CollectedEntryCount += len(collection.Entries)
		var qualifiedAvailability []app.QualifiedCollectedAvailability
		if a.availabilityQualifier != nil && len(a.qualificationFieldPaths) > 0 {
			qualifiedAvailability, err = a.availabilityQualifier.Execute(ctx, app.QualifyCollectedAvailabilityRequest{
				Registration: registration,
				Collection:   collection,
				FieldPaths:   a.qualificationFieldPaths,
			})
			if err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return FeedCollectionResult{}, ctxErr
				}
				// Availability qualification is optional enrichment. If it fails,
				// continue with the collected News instead of blocking ingestion.
				setAvailabilityWarning(&outcome, "availability_qualification_failed", err, "news_feed_availability_qualification_failed")
				qualifiedAvailability = nil
			}
		}
		ingestRequest := app.IngestCollectedSourceRequest{
			Collection:        collection,
			IdempotencyPrefix: strings.Join([]string{runID, stageCode, registration.SourceID, registration.EndpointID}, "/"),
			Purpose:           domain.PurposeInternalPersonalResearch,
			Retention:         retention,
		}
		var observations []domain.Observation
		var ingestedResults []app.IngestCollectedSourceResult
		if a.availabilityRecorder != nil {
			versionedIngest, ok := a.ingest.(FeedSourceIngesterWithVersions)
			if !ok {
				return FeedCollectionResult{}, ErrFeedCollectionAdapterRequired
			}
			ingestedResults, err = versionedIngest.ExecuteWithVersions(ctx, ingestRequest)
			for _, result := range ingestedResults {
				observations = append(observations, result.Observation)
			}
		} else {
			observations, err = a.ingest.Execute(ctx, ingestRequest)
		}
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return FeedCollectionResult{}, ctxErr
			}
			outcome.Status = "failed"
			outcome.ErrorCode = "formal_ingest_failed"
			output.FailedSourceCount++
			reasonSet["news_feed_ingest_failed"] = struct{}{}
			output.Sources = append(output.Sources, outcome)
			continue
		}
		seenNewsIDs := make(map[string]struct{}, len(observations))
		for _, observation := range observations {
			if observation.NewsID == "" {
				continue
			}
			if _, exists := seenNewsIDs[observation.NewsID]; exists {
				continue
			}
			seenNewsIDs[observation.NewsID] = struct{}{}
			outcome.NewsIDs = append(outcome.NewsIDs, observation.NewsID)
		}
		sort.Strings(outcome.NewsIDs)
		outcome.IngestedCount = len(observations)
		output.IngestedCount += len(observations)
		// 到这里正式 News 记录已经成功入库，NewsIDs 和 IngestedCount 已经从持久化结果生成。
		// 后续 Availability Evidence 记录和复核只是补充“来源何时可用”的证据，失败不能
		// 抹掉已入库的新闻，也不能把正式采集结果伪装成失败；具体失败原因写入 Warning。
		if a.availabilityRecorder != nil && len(qualifiedAvailability) > 0 {
			recordedEvidence, recordErr := a.availabilityRecorder.Execute(ctx, app.RecordCollectedAvailabilityRequest{
				Qualified: qualifiedAvailability, Ingest: ingestedResults,
			})
			if recordErr != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return FeedCollectionResult{}, ctxErr
				}
				setAvailabilityWarning(&outcome, "availability_evidence_record_failed", recordErr, "news_feed_availability_record_failed")
				qualifiedAvailability = nil
			}
			if recordErr == nil && a.availabilityReviewer != nil && len(recordedEvidence) > 0 {
				if _, reviewErr := a.availabilityReviewer.Execute(ctx, app.ReviewCollectedAvailabilityRequest{
					Evidence: recordedEvidence,
				}); reviewErr != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return FeedCollectionResult{}, ctxErr
					}
					setAvailabilityWarning(&outcome, "availability_decision_review_failed", reviewErr, "news_feed_availability_review_failed")
					qualifiedAvailability = nil
				}
			}
		}
		allQualifiedAvailability = append(allQualifiedAvailability, qualifiedAvailability...)
		if len(collection.Entries) == 0 {
			outcome.Status = "empty"
			output.EmptySourceCount++
		} else {
			output.SuccessSourceCount++
		}
		output.Sources = append(output.Sources, outcome)
	}

	// Stage 的主任务是采集并持久化 News：可用性证据是可选增强，不参与成功计数。
	// 因此只有采集/入库失败或来源被跳过才改变整体状态；单独的 Warning 保留在每个来源结果中。
	switch {
	case output.FailedSourceCount == 0 && output.SkippedSourceCount == 0 && output.IngestedCount == 0:
		output.Status = "empty"
	case output.FailedSourceCount == 0 && output.SkippedSourceCount == 0:
		output.Status = "success"
	case output.SuccessSourceCount > 0 || output.EmptySourceCount > 0:
		output.Status = "partial"
	case output.FailedSourceCount > 0 && retryableFailureCount == output.FailedSourceCount && output.SkippedSourceCount == 0:
		output.Status = "failed_retryable"
		output.FailureCode = "news_feed_retryable_source_failure"
	case output.SkippedSourceCount == output.SourceCount:
		output.Status = "failed"
		output.FailureCode = "news_feed_all_sources_skipped"
	default:
		output.Status = "failed"
		output.FailureCode = "news_feed_collection_failed"
	}

	reasons := make([]string, 0, len(reasonSet))
	for reason := range reasonSet {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	payload, err := json.Marshal(output)
	if err != nil {
		return FeedCollectionResult{}, fmt.Errorf("marshal News Feed collection output: %w", err)
	}
	quality, err := json.Marshal(FeedCollectionQualitySummary{
		Status: output.Status, SourceCount: output.SourceCount,
		SuccessSourceCount: output.SuccessSourceCount, EmptySourceCount: output.EmptySourceCount,
		SkippedSourceCount: output.SkippedSourceCount, FailedSourceCount: output.FailedSourceCount,
		CollectedEntryCount: output.CollectedEntryCount, IngestedCount: output.IngestedCount,
	})
	if err != nil {
		return FeedCollectionResult{}, fmt.Errorf("marshal News Feed collection quality summary: %w", err)
	}
	return FeedCollectionResult{
		OutputType: CollectFeedsOutputType, SchemaVersion: CollectFeedsSchemaVersion,
		Payload: payload, QualitySummary: quality,
		Retryable:             retryableFailureCount > 0 && retryableFailureCount == output.FailedSourceCount && output.SkippedSourceCount == 0,
		ReasonCodes:           reasons,
		QualifiedAvailability: allQualifiedAvailability,
	}, nil
}

func feedCollectionFailureReason(err *app.SourceCollectionError) string {
	if err != nil && err.Retryable {
		return "news_feed_retryable_source_failure"
	}
	return "news_feed_source_failed"
}

func ValidateFeedCollectionPayload(raw json.RawMessage) error {
	var output FeedCollectionOutput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&output); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("News Feed payload contains trailing JSON")
	}
	if output.Status != "success" && output.Status != "empty" && output.Status != "partial" &&
		output.Status != "failed" && output.Status != "failed_retryable" {
		return errors.New("News Feed payload status is invalid")
	}
	if output.SourceCount < 1 || output.SourceCount != len(output.Sources) ||
		output.SuccessSourceCount < 0 || output.EmptySourceCount < 0 ||
		output.SkippedSourceCount < 0 || output.FailedSourceCount < 0 ||
		output.SuccessSourceCount+output.EmptySourceCount+output.SkippedSourceCount+output.FailedSourceCount != output.SourceCount ||
		output.CollectedEntryCount < 0 || output.IngestedCount < 0 {
		return errors.New("News Feed payload counters are inconsistent")
	}
	seen := make(map[string]struct{}, len(output.Sources))
	var successCount, emptyCount, skippedCount, failedCount int
	var retryableFailureCount int
	var collectedCount, ingestedCount int
	for _, source := range output.Sources {
		key := source.SourceID + "\x00" + source.EndpointID
		if source.SourceID == "" || source.EndpointID == "" || source.CollectedCount < 0 ||
			source.IngestedCount < 0 || source.NewsIDs == nil {
			return errors.New("News Feed source outcome is invalid")
		}
		if _, exists := seen[key]; exists {
			return errors.New("News Feed source outcome identity is duplicated")
		}
		seen[key] = struct{}{}
		collectedCount += source.CollectedCount
		ingestedCount += source.IngestedCount
		for i, newsID := range source.NewsIDs {
			if newsID == "" || (i > 0 && source.NewsIDs[i-1] >= newsID) {
				return errors.New("News Feed source News IDs must be non-empty, unique and sorted")
			}
		}
		switch source.Status {
		case "success":
			successCount++
			if source.ErrorCode != "" || source.Retryable || source.CollectedCount == 0 {
				return errors.New("successful News Feed source carries invalid failure metadata or no entries")
			}
		case "empty":
			emptyCount++
			if source.ErrorCode != "" || source.Retryable || source.CollectedCount != 0 || source.IngestedCount != 0 {
				return errors.New("empty News Feed source carries content or failure metadata")
			}
		case "skipped":
			skippedCount++
			if source.ErrorCode == "" || source.Retryable || source.IngestedCount != 0 || len(source.NewsIDs) != 0 {
				return errors.New("skipped News Feed source carries invalid failure metadata")
			}
		case "failed":
			failedCount++
			if source.Retryable {
				retryableFailureCount++
			}
			if source.ErrorCode == "" || source.IngestedCount != 0 || len(source.NewsIDs) != 0 {
				return errors.New("failed News Feed source is missing error code or carries persisted News IDs")
			}
		default:
			return errors.New("News Feed source status is invalid")
		}
	}
	if successCount != output.SuccessSourceCount || emptyCount != output.EmptySourceCount ||
		skippedCount != output.SkippedSourceCount || failedCount != output.FailedSourceCount ||
		collectedCount != output.CollectedEntryCount || ingestedCount != output.IngestedCount {
		return errors.New("News Feed aggregate counters do not match source outcomes")
	}
	switch output.Status {
	case "success":
		if output.FailureCode != "" || output.FailedSourceCount != 0 || output.SkippedSourceCount != 0 ||
			output.SuccessSourceCount+output.EmptySourceCount == 0 {
			return errors.New("successful News Feed status is inconsistent")
		}
	case "empty":
		if output.FailureCode != "" || output.FailedSourceCount != 0 || output.SkippedSourceCount != 0 ||
			output.SuccessSourceCount != 0 || output.EmptySourceCount == 0 || output.IngestedCount != 0 {
			return errors.New("empty News Feed status is inconsistent")
		}
	case "partial":
		if output.FailureCode != "" || output.SuccessSourceCount+output.EmptySourceCount == 0 ||
			output.FailedSourceCount+output.SkippedSourceCount == 0 {
			return errors.New("partial News Feed status is inconsistent")
		}
	case "failed_retryable":
		if output.FailureCode != "news_feed_retryable_source_failure" || output.FailedSourceCount == 0 ||
			retryableFailureCount != output.FailedSourceCount ||
			output.SuccessSourceCount != 0 || output.EmptySourceCount != 0 || output.SkippedSourceCount != 0 {
			return errors.New("retryable News Feed failure status is inconsistent")
		}
	case "failed":
		if output.FailureCode == "" || output.SuccessSourceCount != 0 || output.EmptySourceCount != 0 {
			return errors.New("failed News Feed status is inconsistent")
		}
	}
	return nil
}

func ValidateFeedCollectionQualitySummary(raw json.RawMessage) error {
	var summary FeedCollectionQualitySummary
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&summary); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("News Feed quality summary contains trailing JSON")
	}
	if summary.Status != "success" && summary.Status != "empty" && summary.Status != "partial" &&
		summary.Status != "failed" && summary.Status != "failed_retryable" {
		return errors.New("News Feed quality summary status is invalid")
	}
	if summary.SourceCount < 1 || summary.SuccessSourceCount < 0 || summary.EmptySourceCount < 0 ||
		summary.SkippedSourceCount < 0 || summary.FailedSourceCount < 0 ||
		summary.SuccessSourceCount+summary.EmptySourceCount+summary.SkippedSourceCount+summary.FailedSourceCount != summary.SourceCount ||
		summary.CollectedEntryCount < 0 || summary.IngestedCount < 0 {
		return errors.New("News Feed quality summary counters are inconsistent")
	}
	switch summary.Status {
	case "success":
		if summary.FailedSourceCount != 0 || summary.SkippedSourceCount != 0 ||
			summary.SuccessSourceCount+summary.EmptySourceCount == 0 {
			return errors.New("successful News Feed quality summary is inconsistent")
		}
	case "empty":
		if summary.SuccessSourceCount != 0 || summary.FailedSourceCount != 0 ||
			summary.SkippedSourceCount != 0 || summary.EmptySourceCount == 0 || summary.IngestedCount != 0 {
			return errors.New("empty News Feed quality summary is inconsistent")
		}
	case "partial":
		if summary.SuccessSourceCount+summary.EmptySourceCount == 0 ||
			summary.FailedSourceCount+summary.SkippedSourceCount == 0 {
			return errors.New("partial News Feed quality summary is inconsistent")
		}
	case "failed_retryable":
		if summary.FailedSourceCount == 0 || summary.SuccessSourceCount != 0 ||
			summary.EmptySourceCount != 0 || summary.SkippedSourceCount != 0 {
			return errors.New("retryable News Feed quality summary is inconsistent")
		}
	case "failed":
		if summary.SuccessSourceCount != 0 || summary.EmptySourceCount != 0 ||
			summary.FailedSourceCount+summary.SkippedSourceCount == 0 {
			return errors.New("failed News Feed quality summary is inconsistent")
		}
	}
	return nil
}
