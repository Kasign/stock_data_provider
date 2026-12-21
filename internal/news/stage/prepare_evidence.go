package stage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	PrepareEvidenceStageCode               = "news.prepare_evidence"
	PrepareEvidenceOutputType              = "news.prepare_evidence"
	PrepareEvidenceSchemaVersion           = "1.0.0"
	PrepareEvidencePayloadSchemaRef        = "doc/news/schema/NEWS-STAGE-prepare-evidence-payload-1.0.0.schema.json"
	PrepareEvidenceQualitySummarySchemaRef = "doc/news/schema/NEWS-STAGE-prepare-evidence-quality-summary-1.0.0.schema.json"
)

type PreparedProviderOutcome struct {
	ProviderCode         string         `json:"provider_code"`
	Status               string         `json:"status"`
	CandidateCount       int            `json:"candidate_count"`
	ErrorCode            string         `json:"error_code"`
	Retryable            bool           `json:"retryable"`
	DurationNS           int64          `json:"duration_ns"`
	ObservedAt           time.Time      `json:"observed_at"`
	IngestStatus         string         `json:"ingest_status"`
	IngestedCount        int            `json:"ingested_count"`
	IngestFailedCount    int            `json:"ingest_failed_count"`
	IngestFailureCode    string         `json:"ingest_failure_code"`
	IngestFailureReasons map[string]int `json:"ingest_failure_reasons,omitempty"`
}

type PreparedEvidenceParameters struct {
	Status                     string                    `json:"status"`
	NewsIDs                    []string                  `json:"news_ids"`
	FeedNewsCount              int                       `json:"feed_news_count"`
	SearchStatus               string                    `json:"search_status"`
	SearchFailureCode          string                    `json:"search_failure_code"`
	SearchOutcomes             []PreparedProviderOutcome `json:"search_outcomes"`
	SearchCandidateCount       int                       `json:"search_candidate_count"`
	SearchIngestedCount        int                       `json:"search_ingested_count"`
	SearchIngestFailedCount    int                       `json:"search_ingest_failed_count"`
	SearchIngestFailureReasons map[string]int            `json:"search_ingest_failure_reasons,omitempty"`
	Diagnostics                []string                  `json:"diagnostics"`
}

type PreparedEvidenceOutput = PreparedEvidenceParameters

type PreparedEvidenceQualitySummary struct {
	Status                  string `json:"status"`
	NewsCount               int    `json:"news_count"`
	FeedNewsCount           int    `json:"feed_news_count"`
	SearchCandidateCount    int    `json:"search_candidate_count"`
	SearchIngestedCount     int    `json:"search_ingested_count"`
	SearchIngestFailedCount int    `json:"search_ingest_failed_count"`
	ProviderCount           int    `json:"provider_count"`
	DiagnosticCount         int    `json:"diagnostic_count"`
}

type PreparedEvidenceResult struct {
	OutputType     string
	SchemaVersion  string
	Payload        json.RawMessage
	QualitySummary json.RawMessage
}

type PrepareEvidenceAdapter struct{}

func NewPrepareEvidenceAdapter() *PrepareEvidenceAdapter { return &PrepareEvidenceAdapter{} }

func DecodePreparedEvidenceParameters(raw json.RawMessage) (PreparedEvidenceParameters, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return PreparedEvidenceParameters{}, errors.New("news stage: prepared evidence parameters must be an object")
	}
	var value PreparedEvidenceParameters
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return PreparedEvidenceParameters{}, fmt.Errorf("news stage: invalid prepared evidence parameters: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return PreparedEvidenceParameters{}, errors.New("news stage: prepared evidence parameters contain trailing JSON")
	}
	if err := validatePreparedEvidence(value); err != nil {
		return PreparedEvidenceParameters{}, err
	}
	return value, nil
}

func (a *PrepareEvidenceAdapter) ExecuteParameters(ctx context.Context, raw json.RawMessage) (PreparedEvidenceResult, error) {
	if a == nil || ctx == nil {
		return PreparedEvidenceResult{}, errors.New("news stage: prepared evidence adapter is unavailable")
	}
	if err := ctx.Err(); err != nil {
		return PreparedEvidenceResult{}, err
	}
	value, err := DecodePreparedEvidenceParameters(raw)
	if err != nil {
		return PreparedEvidenceResult{}, err
	}
	payload, err := json.Marshal(PreparedEvidenceOutput(value))
	if err != nil {
		return PreparedEvidenceResult{}, err
	}
	summary, err := json.Marshal(PreparedEvidenceQualitySummary{
		Status: value.Status, NewsCount: len(value.NewsIDs), FeedNewsCount: value.FeedNewsCount,
		SearchCandidateCount: value.SearchCandidateCount, SearchIngestedCount: value.SearchIngestedCount,
		SearchIngestFailedCount: value.SearchIngestFailedCount, ProviderCount: len(value.SearchOutcomes),
		DiagnosticCount: len(value.Diagnostics),
	})
	if err != nil {
		return PreparedEvidenceResult{}, err
	}
	return PreparedEvidenceResult{OutputType: PrepareEvidenceOutputType, SchemaVersion: PrepareEvidenceSchemaVersion, Payload: payload, QualitySummary: summary}, nil
}

func ValidatePreparedEvidencePayload(raw json.RawMessage) error {
	value, err := DecodePreparedEvidenceParameters(raw)
	if err != nil {
		return err
	}
	if value.NewsIDs == nil || value.SearchOutcomes == nil || value.Diagnostics == nil {
		return errors.New("news stage: prepared evidence arrays must not be nil")
	}
	return nil
}

func ValidatePreparedEvidenceQualitySummary(raw json.RawMessage) error {
	var value PreparedEvidenceQualitySummary
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("news stage: prepared evidence quality summary contains trailing JSON")
	}
	if value.Status == "" || value.NewsCount < 0 || value.FeedNewsCount < 0 ||
		value.SearchCandidateCount < 0 || value.SearchIngestedCount < 0 ||
		value.SearchIngestFailedCount < 0 || value.ProviderCount < 0 || value.DiagnosticCount < 0 {
		return errors.New("news stage: prepared evidence quality summary is invalid")
	}
	return nil
}

func validatePreparedEvidence(value PreparedEvidenceParameters) error {
	switch value.Status {
	case "success", "partial", "empty", "failed", "skipped":
	default:
		return errors.New("news stage: prepared evidence status is invalid")
	}
	if value.NewsIDs == nil || value.SearchOutcomes == nil || value.Diagnostics == nil ||
		value.SearchStatus == "" || value.FeedNewsCount < 0 || value.SearchCandidateCount < 0 ||
		value.SearchIngestedCount < 0 || value.SearchIngestFailedCount < 0 ||
		value.SearchIngestedCount+value.SearchIngestFailedCount > value.SearchCandidateCount {
		return errors.New("news stage: prepared evidence fields are invalid")
	}
	seen := make(map[string]struct{}, len(value.NewsIDs))
	for _, id := range value.NewsIDs {
		if id == "" || strings.TrimSpace(id) != id {
			return errors.New("news stage: prepared evidence contains an invalid News ID")
		}
		if _, ok := seen[id]; ok {
			return errors.New("news stage: prepared evidence contains duplicate News IDs")
		}
		seen[id] = struct{}{}
	}
	for _, outcome := range value.SearchOutcomes {
		if outcome.ProviderCode == "" || outcome.Status == "" || outcome.CandidateCount < 0 ||
			outcome.DurationNS < 0 || outcome.ObservedAt.IsZero() || outcome.IngestedCount < 0 || outcome.IngestFailedCount < 0 {
			return errors.New("news stage: prepared provider outcome is invalid")
		}
		switch outcome.IngestStatus {
		case "not_run", "success", "partial", "failed":
		default:
			return errors.New("news stage: prepared provider ingest status is invalid")
		}
		if outcome.IngestFailureCode == "" && outcome.IngestStatus == "failed" {
			return errors.New("news stage: failed provider ingest must include a failure code")
		}

	}
	for _, diagnostic := range value.Diagnostics {
		if strings.TrimSpace(diagnostic) == "" {
			return errors.New("news stage: empty diagnostic is invalid")
		}
	}
	return nil
}
