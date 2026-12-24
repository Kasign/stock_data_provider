package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/quant/result"
)

const (
	ResultAssociationStageSucceeded = "succeeded"
	ResultAssociationStageDegraded  = "degraded"
)

var ErrInvalidResultAssociationRead = errors.New("invalid Quant result association read")

// RunStageSnapshot is the minimal Researchflow Stage state required by Quant.
// Server maps an already-authorized Researchflow Run aggregate to this DTO.
type RunStageSnapshot struct {
	RunRef            string
	Ref               string
	Code              string
	Status            string
	OutputRef         *string
	QualitySummaryRef *string
}

type RunStageSet struct {
	RunRef    string
	RunStatus string
	// SystemAsOf 是 Researchflow Run 创建时冻结的 PIT 截止时点。
	SystemAsOf time.Time
	Stages     []RunStageSnapshot
}

// RunStageReader is the cross-module port used to verify persisted Run/Stage association.
type RunStageReader interface {
	GetRunStages(context.Context, string) (RunStageSet, error)
}

// StageOutputExpectation pins the exact Quant output contract and persisted resource references.
type StageOutputExpectation struct {
	StageCode               string
	OutputType              string
	SchemaVersion           string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
	ExpectedStageRef        string
	ExpectedOutputRef       string
	ExpectedQualityRef      string
	PayloadValidator        func(json.RawMessage) error
	QualitySummaryValidator func(json.RawMessage) error
}

type StageOutputResource struct {
	Ref        string
	RunRef     string
	StageRef   string
	AttemptRef string
	Kind       string
	Content    []byte
}

// StageOutputAssociationReader is implemented by the Server adapter over Researchflow's read port.
type StageOutputAssociationReader interface {
	Read(context.Context, string, StageOutputExpectation) (StageOutputResource, error)
}

// ResultOutputContract is declared by Quant Bootstrap from the authoritative Stage output descriptors.
type ResultOutputContract struct {
	StageCode               string
	OutputType              string
	SchemaVersion           string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
	PayloadValidator        func(json.RawMessage) error
	QualitySummaryValidator func(json.RawMessage) error
	ExtractResultIDs        func(json.RawMessage) ([]string, error)
}

// ResultReader is the trusted in-process Quant result read port.
type ResultReader interface {
	Read(context.Context, string, string) (result.Envelope, error)
}

type resultOutputCatalog struct {
	byStage map[string]ResultOutputContract
	ordered []ResultOutputContract
}

func newResultOutputCatalog(contracts []ResultOutputContract) (*resultOutputCatalog, error) {
	if len(contracts) == 0 {
		return nil, ErrInvalidResultAssociationRead
	}
	catalog := &resultOutputCatalog{
		byStage: make(map[string]ResultOutputContract, len(contracts)),
		ordered: append([]ResultOutputContract(nil), contracts...),
	}
	for _, contract := range contracts {
		if !validText(contract.StageCode) || !validText(contract.OutputType) ||
			!validText(contract.SchemaVersion) || !validText(contract.PayloadSchemaRef) ||
			!validText(contract.QualitySummarySchemaRef) || contract.PayloadValidator == nil ||
			contract.QualitySummaryValidator == nil || contract.ExtractResultIDs == nil {
			return nil, ErrInvalidResultAssociationRead
		}
		if _, exists := catalog.byStage[contract.StageCode]; exists {
			return nil, fmt.Errorf("%w: duplicate Quant Stage output contract %q", ErrInvalidResultAssociationRead, contract.StageCode)
		}
		catalog.byStage[contract.StageCode] = contract
	}
	return catalog, nil
}

func (contract ResultOutputContract) expectation(stage RunStageSnapshot) StageOutputExpectation {
	return StageOutputExpectation{
		StageCode: contract.StageCode, OutputType: contract.OutputType,
		SchemaVersion: contract.SchemaVersion, PayloadSchemaRef: contract.PayloadSchemaRef,
		QualitySummarySchemaRef: contract.QualitySummarySchemaRef,
		ExpectedStageRef:        stage.Ref, ExpectedOutputRef: *stage.OutputRef, ExpectedQualityRef: *stage.QualitySummaryRef,
		PayloadValidator: contract.PayloadValidator, QualitySummaryValidator: contract.QualitySummaryValidator,
	}
}

// ResultAssociationVerifier is the Quant Application implementation of the
// Researchflow Run/Stage association proof required by GetResult.
type resultAssociationVerifier struct {
	runs    RunStageReader
	outputs StageOutputAssociationReader
	catalog *resultOutputCatalog
}

var _ ResultAssociationVerifier = (*resultAssociationVerifier)(nil)

func NewResultAssociationVerifier(
	contracts []ResultOutputContract,
	runs RunStageReader,
	outputs StageOutputAssociationReader,
) (ResultAssociationVerifier, error) {
	if runs == nil || outputs == nil {
		return nil, ErrInvalidResultAssociationRead
	}
	catalog, err := newResultOutputCatalog(contracts)
	if err != nil {
		return nil, err
	}
	return &resultAssociationVerifier{runs: runs, outputs: outputs, catalog: catalog}, nil
}

func (verifier *resultAssociationVerifier) VerifyResultAssociation(ctx context.Context, runRef, resultID string) error {
	if verifier == nil || verifier.runs == nil || verifier.outputs == nil || verifier.catalog == nil ||
		ctx == nil || !validText(runRef) || !validText(resultID) {
		return ErrAuthorizationUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	set, err := verifier.runs.GetRunStages(ctx, runRef)
	if err != nil {
		return fmt.Errorf("read Researchflow Run/Stage association: %w", err)
	}
	if set.RunRef != runRef || len(set.Stages) == 0 {
		return ErrInvalidStoredRecord
	}
	ids, err := discoverAssociatedResultIDs(ctx, runRef, set.Stages, verifier.catalog, verifier.outputs)
	if err != nil {
		return err
	}
	for _, associatedID := range ids {
		if associatedID == resultID {
			return nil
		}
	}
	return ErrResultAssociationNotFound
}

// GetResultsForRun discovers only Quant Results explicitly referenced by the
// persisted Researchflow Stage set, then delegates each read to Quant GetResult.
type GetResultsForRun struct {
	catalog *resultOutputCatalog
	runs    RunStageReader
	outputs StageOutputAssociationReader
	results ResultReader
}

// NewGetResultsForRun 创建 Run 级结果读取用例。
// Stage 必须由用例自己从 Researchflow 持久化读取，不能由调用方提交一份可伪造的 Stage 列表。
func NewGetResultsForRun(
	contracts []ResultOutputContract,
	runs RunStageReader,
	outputs StageOutputAssociationReader,
	results ResultReader,
) (*GetResultsForRun, error) {
	if runs == nil || outputs == nil || results == nil {
		return nil, ErrInvalidResultAssociationRead
	}
	catalog, err := newResultOutputCatalog(contracts)
	if err != nil {
		return nil, err
	}
	return &GetResultsForRun{catalog: catalog, runs: runs, outputs: outputs, results: results}, nil
}

// Execute 只接收 RunRef，不接收外部 Stage 快照。
// 它先读取数据库中的真实 Run/Stage 集合，再校验 Output 关联并通过可信 ResultReader 读取结果。
// ResultReader 负责验证内部 Worker 身份；本用例仅供可信 Worker 使用，不能替代 Owner-facing GetRun 授权读取。
func (reader *GetResultsForRun) Execute(
	ctx context.Context,
	runRef string,
) ([]result.Envelope, error) {
	if reader == nil || reader.catalog == nil || reader.runs == nil || reader.outputs == nil || reader.results == nil ||
		ctx == nil || !validText(runRef) {
		return nil, ErrInvalidResultAssociationRead
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	set, err := reader.runs.GetRunStages(ctx, runRef)
	if err != nil {
		return nil, fmt.Errorf("read persisted Researchflow Run/Stage set: %w", err)
	}
	if set.RunRef != runRef || len(set.Stages) == 0 {
		return nil, ErrInvalidStoredRecord
	}
	ids, err := discoverAssociatedResultIDs(ctx, runRef, set.Stages, reader.catalog, reader.outputs)
	if err != nil {
		return nil, err
	}
	envelopes := make([]result.Envelope, 0, len(ids))
	for _, resultID := range ids {
		envelope, readErr := reader.results.Read(ctx, runRef, resultID)
		if readErr != nil {
			return nil, fmt.Errorf("authorized read Quant Result %s: %w", resultID, readErr)
		}
		envelopes = append(envelopes, envelope)
	}
	return envelopes, nil
}

func discoverAssociatedResultIDs(
	ctx context.Context,
	runRef string,
	stages []RunStageSnapshot,
	catalog *resultOutputCatalog,
	outputs StageOutputAssociationReader,
) ([]string, error) {
	if ctx == nil || !validText(runRef) || catalog == nil || outputs == nil {
		return nil, ErrInvalidResultAssociationRead
	}

	// Validate the complete persisted Stage set before reading any immutable output.
	// A malformed aggregate must not cause partial resource reads.
	type associatedStage struct {
		stage    RunStageSnapshot
		contract ResultOutputContract
	}
	seenStages := make(map[string]struct{}, len(catalog.byStage))
	eligible := make([]associatedStage, 0, len(catalog.ordered))
	for _, stage := range stages {
		contract, supported := catalog.byStage[stage.Code]
		if !supported {
			continue
		}
		if _, duplicate := seenStages[stage.Code]; duplicate {
			return nil, ErrInvalidStoredRecord
		}
		seenStages[stage.Code] = struct{}{}
		if stage.RunRef != runRef || !validText(stage.Ref) {
			return nil, ErrInvalidStoredRecord
		}
		if stage.Status != ResultAssociationStageSucceeded && stage.Status != ResultAssociationStageDegraded {
			continue
		}
		if stage.OutputRef == nil || !validText(*stage.OutputRef) ||
			stage.QualitySummaryRef == nil || !validText(*stage.QualitySummaryRef) {
			return nil, ErrInvalidStoredRecord
		}
		eligible = append(eligible, associatedStage{stage: stage, contract: contract})
	}

	resultIDs := make([]string, 0, len(eligible))
	seenResultIDs := make(map[string]struct{})
	for _, item := range eligible {
		resource, err := outputs.Read(ctx, runRef, item.contract.expectation(item.stage))
		if err != nil {
			return nil, fmt.Errorf("read %s Stage Output for Result association: %w", item.stage.Code, err)
		}
		if resource.Ref != *item.stage.OutputRef || resource.RunRef != runRef ||
			resource.StageRef != item.stage.Ref || resource.Kind != "payload" ||
			!validText(resource.AttemptRef) || len(resource.Content) == 0 {
			return nil, ErrInvalidStoredRecord
		}
		// 一个 Stage 可以在同一份正式 Output 中关联多个 Quant Result。
		// 例如批量 Factor Stage 会一次发布多个指标，但每个 Result 仍有独立 ResultID。
		stageResultIDs, err := item.contract.ExtractResultIDs(json.RawMessage(resource.Content))
		if err != nil {
			return nil, fmt.Errorf("extract %s Stage Output ResultIDs: %w", item.stage.Code, err)
		}
		if len(stageResultIDs) == 0 {
			return nil, ErrInvalidStoredRecord
		}
		for _, resultID := range stageResultIDs {
			if !validText(resultID) {
				return nil, ErrInvalidStoredRecord
			}
			if _, duplicate := seenResultIDs[resultID]; duplicate {
				return nil, ErrInvalidStoredRecord
			}
			seenResultIDs[resultID] = struct{}{}
			resultIDs = append(resultIDs, resultID)
		}
	}
	return resultIDs, nil
}
