package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type quantStageOutputReader interface {
	Read(context.Context, string, researchflowbootstrap.StageOutputExpectation) (researchflowbootstrap.StageOutputResource, error)
}

// quantRunStageReader 读取 Run 的 Stage 清单。关联校验必须先知道 Run 实际包含哪些 Stage。
type quantRunStageReader interface {
	GetRun(context.Context, string) (researchflowbootstrap.CreateRunResult, error)
}

type quantStageAssociationSpec struct {
	StageCode               string
	OutputType              string
	SchemaVersion           string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
	PayloadValidator        func(json.RawMessage) error
	QualitySummaryValidator func(json.RawMessage) error
	ResultID                func(json.RawMessage) (string, error)
}

// quantStageAssociationSpecs 只投影 Quant 自己声明的 Output Registry 契约；
// Server 不再维护 Quant Stage 清单、Schema/Validator 或领域输出解码规则。
func quantStageAssociationSpecs() []quantStageAssociationSpec {
	entries := quantbootstrap.ResultAssociationOutputEntries()
	specs := make([]quantStageAssociationSpec, 0, len(entries))
	for _, entry := range entries {
		entry := entry
		specs = append(specs, quantStageAssociationSpec{
			StageCode: entry.StageCode, OutputType: entry.OutputType, SchemaVersion: entry.SchemaVersion,
			PayloadSchemaRef: entry.PayloadSchemaRef, QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
			PayloadValidator: entry.PayloadValidator, QualitySummaryValidator: entry.QualitySummaryValidator,
			ResultID: func(raw json.RawMessage) (string, error) {
				return quantbootstrap.ExtractResultID(entry.StageCode, raw)
			},
		})
	}
	return specs
}

func quantStageAssociationSpecFor(stageCode string) (quantStageAssociationSpec, bool) {
	for _, spec := range quantStageAssociationSpecs() {
		if spec.StageCode == stageCode {
			return spec, true
		}
	}
	return quantStageAssociationSpec{}, false
}

func (spec quantStageAssociationSpec) expectation() researchflowbootstrap.StageOutputExpectation {
	return researchflowbootstrap.StageOutputExpectation{
		StageCode: spec.StageCode, OutputType: spec.OutputType, SchemaVersion: spec.SchemaVersion,
		SchemaRef: spec.PayloadSchemaRef, QualitySummarySchemaRef: spec.QualitySummarySchemaRef,
		PayloadValidator: spec.PayloadValidator, QualitySummaryValidator: spec.QualitySummaryValidator,
	}
}

// quantResultAssociationVerifier 只负责 Researchflow Run/Stage 关联证明和读取编排。
// Run Owner 授权仍由 Quant GetResult Application 在调用本 verifier 前执行。
type quantResultAssociationVerifier struct {
	runs    quantRunStageReader
	outputs quantStageOutputReader
}

var _ quantcontract.ResultAssociationVerifier = quantResultAssociationVerifier{}

func (verifier quantResultAssociationVerifier) VerifyResultAssociation(
	ctx context.Context,
	runRef, resultID string,
) error {
	if verifier.runs == nil || verifier.outputs == nil || ctx == nil ||
		!validQuantAssociationRef(runRef) || !validQuantAssociationRef(resultID) {
		return quantcontract.ErrAuthorizationUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	run, err := verifier.runs.GetRun(ctx, runRef)
	if err != nil {
		return fmt.Errorf("read Researchflow Run for Quant result association: %w", err)
	}
	if run.Run.Ref != runRef || len(run.Stages) == 0 {
		return researchflowbootstrap.ErrStageOutputIntegrity
	}
	matched, err := verifier.matchSupportedStages(ctx, runRef, resultID, run.Stages)
	if err != nil {
		return err
	}
	if !matched {
		return quantcontract.ErrResultAssociationNotFound
	}
	return nil
}

// matchSupportedStages 只读取 Quant 自己声明且已成功产出的 Stage；
// 未成功 Stage 表示正常无关联，成功却缺少 Output Ref 必须 fail-closed。
func (verifier quantResultAssociationVerifier) matchSupportedStages(
	ctx context.Context,
	runRef, resultID string,
	stages []researchflowbootstrap.Stage,
) (bool, error) {
	specs := quantStageAssociationSpecs()
	specsByStage := make(map[string]quantStageAssociationSpec, len(specs))
	observed := make(map[string]*researchflowbootstrap.Stage, len(specs))
	for _, spec := range specs {
		if _, duplicate := specsByStage[spec.StageCode]; duplicate {
			return false, researchflowbootstrap.ErrStageOutputIntegrity
		}
		specsByStage[spec.StageCode] = spec
	}
	for index := range stages {
		stage := &stages[index]
		if _, supported := specsByStage[stage.Code]; !supported {
			continue
		}
		if _, duplicate := observed[stage.Code]; duplicate {
			return false, researchflowbootstrap.ErrStageOutputIntegrity
		}
		if stage.RunRef != runRef || !validQuantAssociationRef(stage.Ref) {
			return false, researchflowbootstrap.ErrStageOutputIntegrity
		}
		observed[stage.Code] = stage
	}
	matched := false
	for _, spec := range specs {
		stage, present := observed[spec.StageCode]
		if !present {
			continue
		}
		if stage.Status != researchflowbootstrap.StageSucceeded && stage.Status != researchflowbootstrap.StageDegraded {
			continue
		}
		if stage.OutputRef == nil || stage.QualitySummaryRef == nil {
			return false, researchflowbootstrap.ErrStageOutputIntegrity
		}
		resource, readErr := verifier.outputs.Read(ctx, runRef, spec.expectation())
		if readErr != nil {
			return false, fmt.Errorf("read %s Stage Output association: %w", spec.StageCode, readErr)
		}
		observedID, decodeErr := spec.ResultID(resource.Content)
		if decodeErr != nil {
			return false, fmt.Errorf("decode validated %s Stage Output: %w", spec.StageCode, decodeErr)
		}
		if observedID == resultID {
			matched = true
		}
	}
	return matched, nil
}

func validQuantAssociationRef(value string) bool {
	return value != "" && strings.TrimSpace(value) == value
}
