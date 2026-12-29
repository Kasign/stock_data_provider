package stage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"

	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/researchdata"
)

const (
	FactorResearchStageCode                      = "quant.factor.research"
	FactorResearchSeriesStageCode                = "quant.factor.research.series"
	FactorResearchOutputType                     = "quant.factor_research_result"
	FactorResearchSeriesOutputType               = "quant.factor_research_series_result"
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

// FactorResearchStageOutput 只保存 Quant Result 的稳定关联，不复制研究 Payload。
type FactorResearchStageOutput struct {
	ResultID             string `json:"result_id"`
	ResultType           string `json:"result_type"`
	SnapshotRef          string `json:"snapshot_ref"`
}

// FactorResearchSeriesStageOutput 只保存父级 Batch Result 的稳定关联。
type FactorResearchSeriesStageOutput struct {
	ResultID             string `json:"result_id"`
	ResultType           string `json:"result_type"`
	BatchSnapshotRef     string `json:"batch_snapshot_ref"`
}

type FactorResearchQualitySummary struct {
	QualityStatus     string `json:"quality_status"`
	ResultStatus      string `json:"result_status"`
	RankICStatus      string `json:"rank_ic_status"`
	GroupReturnStatus string `json:"group_return_status"`
	SampleCount       int    `json:"sample_count"`
	ExcludedCount     int    `json:"excluded_count"`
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
	if len(execution.Manifest.InputSnapshotRefs) != 1 ||
		execution.Manifest.InputSnapshotRefs[0] != execution.Payload.SnapshotRef {
		return FactorResearchStageOutput{}, FactorResearchQualitySummary{}, ErrInvalidFactorResearchStageRequest
	}
	return FactorResearchStageOutput{
			ResultID:             execution.Manifest.ResultID,
			ResultType:           execution.Manifest.ResultType,
			SnapshotRef:          execution.Manifest.InputSnapshotRefs[0],
		}, FactorResearchQualitySummary{
			QualityStatus:     execution.Manifest.QualityStatus,
			ResultStatus:      execution.Manifest.ResultStatus,
			RankICStatus:      execution.Payload.RankICStatus,
			GroupReturnStatus: execution.Payload.GroupReturnStatus,
			SampleCount:       execution.Payload.SampleCount,
			ExcludedCount:     len(execution.Payload.Exclusions),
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
	if len(execution.Manifest.InputSnapshotRefs) != 1 ||
		execution.Manifest.InputSnapshotRefs[0] != execution.Payload.BatchSnapshotRef {
		return FactorResearchSeriesStageOutput{}, FactorResearchSeriesQualitySummary{}, ErrInvalidFactorResearchStageRequest
	}
	return FactorResearchSeriesStageOutput{
			ResultID:             execution.Manifest.ResultID,
			ResultType:           execution.Manifest.ResultType,
			BatchSnapshotRef:     execution.Manifest.InputSnapshotRefs[0],
		}, FactorResearchSeriesQualitySummary{
			QualityStatus: execution.Manifest.QualityStatus,
			ResultStatus:  execution.Manifest.ResultStatus,
			DecisionCount: execution.Payload.DecisionCount,
			ICSampleCount: icCount,
		}, nil
}

func ValidateFactorResearchStageOutputJSON(raw json.RawMessage) error {
	var output FactorResearchStageOutput
	if decodeFactorResearchStageJSON(raw, &output) != nil ||
				!factorResearchStageResultIDPattern.MatchString(output.ResultID) ||
		output.ResultType != "factor_research" ||
				output.SnapshotRef == "" {
		return ErrInvalidFactorResearchStageRequest
	}
	return nil
}

func ValidateFactorResearchSeriesStageOutputJSON(raw json.RawMessage) error {
	var output FactorResearchSeriesStageOutput
	if decodeFactorResearchStageJSON(raw, &output) != nil ||
				!factorResearchStageResultIDPattern.MatchString(output.ResultID) ||
		output.ResultType != "factor_research_series" ||
				output.BatchSnapshotRef == "" {
		return ErrInvalidFactorResearchStageRequest
	}
	return nil
}

func ValidateFactorResearchQualitySummaryJSON(raw json.RawMessage) error {
	var summary FactorResearchQualitySummary
	if decodeFactorResearchStageJSON(raw, &summary) != nil ||
				!validFactorResearchQualityStatus(summary.QualityStatus) ||
		!validFactorResearchResultStatus(summary.ResultStatus) ||
		!validFactorResearchMetricStatus(summary.RankICStatus) ||
		!validFactorResearchMetricStatus(summary.GroupReturnStatus) ||
		summary.SampleCount < 0 || summary.ExcludedCount < 0 {
		return ErrInvalidFactorResearchStageRequest
	}
	return nil
}

func ValidateFactorResearchSeriesQualitySummaryJSON(raw json.RawMessage) error {
	var summary FactorResearchSeriesQualitySummary
	if decodeFactorResearchStageJSON(raw, &summary) != nil ||
				!validFactorResearchQualityStatus(summary.QualityStatus) ||
		!validFactorResearchResultStatus(summary.ResultStatus) ||
		summary.DecisionCount < 2 || summary.ICSampleCount < 0 ||
		summary.ICSampleCount > summary.DecisionCount {
		return ErrInvalidFactorResearchStageRequest
	}
	return nil
}

func decodeFactorResearchStageJSON(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	return ensureFactorResearchStageJSONEOF(decoder)
}

func ensureFactorResearchStageJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return ErrInvalidFactorResearchStageRequest
	}
	return nil
}

func validFactorResearchQualityStatus(value string) bool {
	return value == "valid" || value == "degraded" || value == "invalid" || value == "unknown"
}

func validFactorResearchResultStatus(value string) bool {
	return value == "completed" || value == "insufficient_data" || value == "insufficient_sample" ||
		value == "rejected" || value == "failed"
}

func validFactorResearchMetricStatus(value string) bool {
	return value == "completed" || value == "undefined" || value == "insufficient_sample" || value == "insufficient_data"
}
