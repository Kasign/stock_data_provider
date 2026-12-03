package bootstrap

import (
	"context"
	"encoding/json"
	"strings"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type quantStageAssociationSpec struct {
	StageCode               string
	OutputType              string
	SchemaVersion           string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
	PayloadValidator        func(json.RawMessage) error
	QualitySummaryValidator func(json.RawMessage) error
}

func quantStageAssociationSpecs() []quantStageAssociationSpec {
	descriptors := []stageport.OutputRegistryDescriptor{
		quantbootstrap.SMA20StageOutputDescriptor(),
		quantbootstrap.FactorStageOutputDescriptor(),
		quantbootstrap.TrendStageOutputDescriptor(),
		quantbootstrap.RiskStageOutputDescriptor(),
	}
	var specs []quantStageAssociationSpec
	for _, descriptor := range descriptors {
		for _, entry := range descriptor.Entries {
			specs = append(specs, quantStageAssociationSpec{
				StageCode: entry.StageCode, OutputType: entry.OutputType, SchemaVersion: entry.SchemaVersion,
				PayloadSchemaRef: entry.PayloadSchemaRef, QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
				PayloadValidator: entry.PayloadValidator, QualitySummaryValidator: entry.QualitySummaryValidator,
			})
		}
	}
	return specs
}

func quantResultIDFromPayload(raw json.RawMessage) (string, error) {
	var payload struct {
		ResultID string `json:"result_id"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", err
	}
	return payload.ResultID, nil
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

// The Server test wrapper delegates every association rule to Quant Application.
type quantResultAssociationVerifier struct {
	runs    quantRunStageReader
	outputs quantStageOutputReader
}

var _ quantcontract.ResultAssociationVerifier = quantResultAssociationVerifier{}

func (verifier quantResultAssociationVerifier) VerifyResultAssociation(ctx context.Context, runRef, resultID string) error {
	if verifier.runs == nil || verifier.outputs == nil {
		return quantapplication.ErrAuthorizationUnavailable
	}
	delegate, err := quantbootstrap.NewResultAssociationVerifier(
		quantRunStageReaderAdapter{runs: verifier.runs},
		quantStageOutputAssociationReader{reader: verifier.outputs},
	)
	if err != nil {
		return err
	}
	return delegate.VerifyResultAssociation(ctx, runRef, resultID)
}

func validQuantAssociationRef(value string) bool {
	return value != "" && strings.TrimSpace(value) == value
}
