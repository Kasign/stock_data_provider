package stage

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"

	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/researchdata"
	"example.com/stock-analysis-flow/internal/quant/result"
)

const (
	FactorResearchStageCode           = "quant.factor.research"
	FactorResearchSeriesStageCode     = "quant.factor.research.series"
	FactorResearchOutputType          = "quant.factor_research_result"
	FactorResearchSeriesOutputType    = "quant.factor_research_series_result"
	FactorResearchSchemaVersion       = "3.0.0"
	FactorResearchSeriesSchemaVersion = "1.0.0"
)

var (
	ErrInvalidFactorResearchStageRequest = errors.New("invalid Quant factor research Stage request")
	factorResearchStageResultIDPattern   = regexp.MustCompile(`^quant_result:sha256:[0-9a-f]{64}$`)
)

type FactorResearchStageRequest struct {
	FactorCode      string                                   `json:"factor_code"`
	GroupCount      int                                      `json:"group_count"`
	SnapshotRequest researchdata.ResearchDataSnapshotRequest `json:"snapshot_request"`
}

type FactorResearchSeriesStageRequest struct {
	FactorCode           string                                        `json:"factor_code"`
	GroupCount           int                                           `json:"group_count"`
	SnapshotBatchRequest researchdata.ResearchDataSnapshotBatchRequest `json:"snapshot_batch_request"`
}

type FactorResearchStageOutput struct {
	ResultID string                       `json:"result_id"`
	Payload  result.FactorResearchPayload `json:"payload"`
}

type FactorResearchSeriesStageOutput struct {
	ResultID string                             `json:"result_id"`
	Payload  result.FactorResearchSeriesPayload `json:"payload"`
}

type FactorResearchQualitySummary struct {
	QualityStatus string `json:"quality_status"`
	ResultStatus  string `json:"result_status"`
	SampleCount   int    `json:"sample_count"`
	ExcludedCount int    `json:"excluded_count"`
}

type FactorResearchSeriesQualitySummary struct {
	QualityStatus string `json:"quality_status"`
	ResultStatus  string `json:"result_status"`
	DecisionCount int    `json:"decision_count"`
	ICSampleCount int    `json:"ic_sample_count"`
}

type FactorResearchAdapter struct {
	service *application.CreateFactorResearchService
}

type FactorResearchSeriesAdapter struct {
	service *application.CreateFactorResearchSeriesService
}

func NewFactorResearchAdapter(service *application.CreateFactorResearchService) (*FactorResearchAdapter, error) {
	if service == nil {
		return nil, ErrInvalidFactorResearchStageRequest
	}
	return &FactorResearchAdapter{service: service}, nil
}

func NewFactorResearchSeriesAdapter(service *application.CreateFactorResearchSeriesService) (*FactorResearchSeriesAdapter, error) {
	if service == nil {
		return nil, ErrInvalidFactorResearchStageRequest
	}
	return &FactorResearchSeriesAdapter{service: service}, nil
}

func (a *FactorResearchAdapter) Execute(
	ctx context.Context,
	request FactorResearchStageRequest,
) (FactorResearchStageOutput, FactorResearchQualitySummary, error) {
	if a == nil || a.service == nil || ctx == nil ||
		request.FactorCode == "" || request.GroupCount < 2 || request.GroupCount > 20 ||
		request.SnapshotRequest.Validate() != nil {
		return FactorResearchStageOutput{}, FactorResearchQualitySummary{}, ErrInvalidFactorResearchStageRequest
	}
	execution, err := a.service.Execute(ctx, application.CreateFactorResearchRequest{
		FactorCode: request.FactorCode, GroupCount: request.GroupCount, SnapshotRequest: request.SnapshotRequest,
	})
	if err != nil {
		return FactorResearchStageOutput{}, FactorResearchQualitySummary{}, err
	}
	return FactorResearchStageOutput{
			ResultID: execution.Manifest.ResultID,
			Payload:  execution.Payload,
		}, FactorResearchQualitySummary{
			QualityStatus: execution.Manifest.QualityStatus,
			ResultStatus:  execution.Manifest.ResultStatus,
			SampleCount:   execution.Payload.SampleCount,
			ExcludedCount: len(execution.Payload.Exclusions),
		}, nil
}

func (a *FactorResearchSeriesAdapter) Execute(
	ctx context.Context,
	request FactorResearchSeriesStageRequest,
) (FactorResearchSeriesStageOutput, FactorResearchSeriesQualitySummary, error) {
	if a == nil || a.service == nil || ctx == nil ||
		request.FactorCode == "" || request.GroupCount < 2 || request.GroupCount > 20 ||
		request.SnapshotBatchRequest.Validate() != nil {
		return FactorResearchSeriesStageOutput{}, FactorResearchSeriesQualitySummary{}, ErrInvalidFactorResearchStageRequest
	}
	execution, err := a.service.Execute(ctx, application.CreateFactorResearchSeriesRequest{
		FactorCode: request.FactorCode, GroupCount: request.GroupCount,
		SnapshotBatchRequest: request.SnapshotBatchRequest,
	})
	if err != nil {
		return FactorResearchSeriesStageOutput{}, FactorResearchSeriesQualitySummary{}, err
	}
	icCount := 0
	if execution.Payload.ICSeries != nil {
		icCount = execution.Payload.ICSeries.SampleCount
	}
	return FactorResearchSeriesStageOutput{
			ResultID: execution.Manifest.ResultID,
			Payload:  execution.Payload,
		}, FactorResearchSeriesQualitySummary{
			QualityStatus: execution.Manifest.QualityStatus,
			ResultStatus:  execution.Manifest.ResultStatus,
			DecisionCount: execution.Payload.DecisionCount,
			ICSampleCount: icCount,
		}, nil
}

func ValidateFactorResearchStageOutputJSON(raw json.RawMessage) error {
	var output FactorResearchStageOutput
	if json.Unmarshal(raw, &output) != nil ||
		!factorResearchStageResultIDPattern.MatchString(output.ResultID) {
		return ErrInvalidFactorResearchStageRequest
	}
	payload, err := json.Marshal(output.Payload)
	if err != nil {
		return ErrInvalidFactorResearchStageRequest
	}
	_, err = result.DecodeFactorResearchPayload(payload)
	return err
}

func ValidateFactorResearchSeriesStageOutputJSON(raw json.RawMessage) error {
	var output FactorResearchSeriesStageOutput
	if json.Unmarshal(raw, &output) != nil ||
		!factorResearchStageResultIDPattern.MatchString(output.ResultID) {
		return ErrInvalidFactorResearchStageRequest
	}
	payload, err := json.Marshal(output.Payload)
	if err != nil {
		return ErrInvalidFactorResearchStageRequest
	}
	_, err = result.DecodeFactorResearchSeriesPayload(payload)
	return err
}

func ValidateFactorResearchQualitySummaryJSON(raw json.RawMessage) error {
	var summary FactorResearchQualitySummary
	if json.Unmarshal(raw, &summary) != nil ||
		!validFactorResearchQualityStatus(summary.QualityStatus) ||
		!validFactorResearchResultStatus(summary.ResultStatus) ||
		summary.SampleCount < 0 || summary.ExcludedCount < 0 {
		return ErrInvalidFactorResearchStageRequest
	}
	return nil
}

func ValidateFactorResearchSeriesQualitySummaryJSON(raw json.RawMessage) error {
	var summary FactorResearchSeriesQualitySummary
	if json.Unmarshal(raw, &summary) != nil ||
		!validFactorResearchQualityStatus(summary.QualityStatus) ||
		!validFactorResearchResultStatus(summary.ResultStatus) ||
		summary.DecisionCount < 2 || summary.ICSampleCount < 0 ||
		summary.ICSampleCount > summary.DecisionCount {
		return ErrInvalidFactorResearchStageRequest
	}
	return nil
}

func validFactorResearchQualityStatus(value string) bool {
	return value == "valid" || value == "degraded" || value == "invalid" || value == "unknown"
}

func validFactorResearchResultStatus(value string) bool {
	return value == "completed" || value == "insufficient_data" || value == "insufficient_sample" || value == "rejected" || value == "failed"
}
