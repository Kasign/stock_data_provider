package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	evidencecontract "example.com/stock-analysis-flow/internal/news/contract/evidence"
)

var (
	ErrEvidenceAssociationNotFound    = evidencecontract.ErrEvidenceAssociationNotFound
	ErrEvidenceAssociationUnavailable = evidencecontract.ErrEvidenceAssociationUnavailable
	ErrEvidenceAssociationIntegrity   = evidencecontract.ErrEvidenceAssociationIntegrity
)

type (
	RunEvidenceAssociationVerifier    = evidencecontract.RunEvidenceAssociationVerifier
	RunEvidenceStage                  = evidencecontract.RunEvidenceStage
	RunEvidenceStageReader            = evidencecontract.RunEvidenceStageReader
	EvidenceOutputExpectation         = evidencecontract.EvidenceOutputExpectation
	EvidenceOutputResource            = evidencecontract.EvidenceOutputResource
	EvidenceOutputReader               = evidencecontract.EvidenceOutputReader
	EvidenceAssociationOutputContract = evidencecontract.EvidenceAssociationOutputContract
)

type runEvidenceAssociationVerifier struct {
	runs      RunEvidenceStageReader
	outputs   EvidenceOutputReader
	contracts map[string]EvidenceAssociationOutputContract
	ordered   []EvidenceAssociationOutputContract
}

func NewRunEvidenceAssociationVerifier(
	contracts []EvidenceAssociationOutputContract,
	runs RunEvidenceStageReader,
	outputs EvidenceOutputReader,
) (RunEvidenceAssociationVerifier, error) {
	if runs == nil || outputs == nil || len(contracts) == 0 {
		return nil, ErrEvidenceAssociationUnavailable
	}
	verifier := &runEvidenceAssociationVerifier{
		runs: runs, outputs: outputs,
		contracts: make(map[string]EvidenceAssociationOutputContract, len(contracts)),
		ordered:   append([]EvidenceAssociationOutputContract(nil), contracts...),
	}
	for _, contract := range contracts {
		if !validEvidenceAssociationRef(contract.StageCode) ||
			!validEvidenceAssociationRef(contract.OutputType) ||
			!validEvidenceAssociationRef(contract.SchemaVersion) ||
			!validEvidenceAssociationRef(contract.PayloadSchemaRef) ||
			!validEvidenceAssociationRef(contract.QualitySummarySchemaRef) ||
			contract.PayloadValidator == nil || contract.QualitySummaryValidator == nil ||
			contract.ExtractEvidenceIDs == nil {
			return nil, ErrEvidenceAssociationUnavailable
		}
		if _, exists := verifier.contracts[contract.StageCode]; exists {
			return nil, fmt.Errorf("%w: duplicate Stage contract %q", ErrEvidenceAssociationUnavailable, contract.StageCode)
		}
		verifier.contracts[contract.StageCode] = contract
	}
	return verifier, nil
}

func (verifier *runEvidenceAssociationVerifier) VerifyEvidenceAssociation(
	ctx context.Context,
	runRef string,
	request GetEvidenceRequest,
) error {
	if verifier == nil || verifier.runs == nil || verifier.outputs == nil || ctx == nil ||
		!validEvidenceAssociationRef(runRef) || !validEvidenceAssociationRef(request.NewsID) {
		return ErrEvidenceAssociationUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	stages, err := verifier.runs.GetRunEvidenceStages(ctx, runRef)
	if err != nil {
		return fmt.Errorf("read Run Stage set for News Evidence association: %w", err)
	}
	observed := make(map[string]RunEvidenceStage, len(verifier.contracts))
	for _, stage := range stages {
		if _, supported := verifier.contracts[stage.Code]; !supported {
			continue
		}
		if _, duplicate := observed[stage.Code]; duplicate ||
			stage.RunRef != runRef || !validEvidenceAssociationRef(stage.Ref) {
			return ErrEvidenceAssociationIntegrity
		}
		observed[stage.Code] = stage
	}
	matched := false
	for _, contract := range verifier.ordered {
		stage, exists := observed[contract.StageCode]
		if !exists || (stage.Status != "succeeded" && stage.Status != "degraded") {
			continue
		}
		if stage.OutputRef == nil || stage.QualitySummaryRef == nil ||
			!validEvidenceAssociationRef(*stage.OutputRef) ||
			!validEvidenceAssociationRef(*stage.QualitySummaryRef) {
			return ErrEvidenceAssociationIntegrity
		}
		resource, readErr := verifier.outputs.ReadEvidenceOutput(ctx, runRef, EvidenceOutputExpectation{
			StageCode: contract.StageCode, OutputType: contract.OutputType,
			SchemaVersion: contract.SchemaVersion, PayloadSchemaRef: contract.PayloadSchemaRef,
			QualitySummarySchemaRef: contract.QualitySummarySchemaRef,
			ExpectedStageRef:        stage.Ref, ExpectedOutputRef: *stage.OutputRef,
			ExpectedQualitySummaryRef: *stage.QualitySummaryRef,
			PayloadValidator:          contract.PayloadValidator,
			QualitySummaryValidator:   contract.QualitySummaryValidator,
		})
		if readErr != nil {
			return fmt.Errorf("read %s Stage Output association: %w", contract.StageCode, readErr)
		}
		ids, decodeErr := contract.ExtractEvidenceIDs(json.RawMessage(resource.Content))
		if decodeErr != nil {
			return fmt.Errorf("decode validated %s Stage Output: %w", contract.StageCode, decodeErr)
		}
		for _, id := range ids {
			if id == request.NewsID {
				matched = true
			}
		}
	}
	if !matched {
		return ErrEvidenceAssociationNotFound
	}
	return nil
}

func validEvidenceAssociationRef(value string) bool {
	return value != "" && strings.TrimSpace(value) == value
}
