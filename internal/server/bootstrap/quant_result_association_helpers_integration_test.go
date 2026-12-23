package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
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

type quantStageAssociationCapabilityPorts struct {
	quantcontract.DailyBarsCloseSeriesSnapshotCreator
	quantcontract.CloseSeriesSnapshotReader
	quantcontract.TradingFactsSnapshotCreator
	quantcontract.TradingFactsReader
	quantcontract.OrderBookSnapshotCreator
	quantcontract.OrderBookFactsReader
	quantcontract.LimitPoolSnapshotCreator
	quantcontract.LimitPoolFactsReader
	quantcontract.RiskDecisionIDGenerator
}

func (*quantStageAssociationCapabilityPorts) PrepareTradingFacts(context.Context, string, string) error {
	return nil
}

func quantStageAssociationSpecs() []quantStageAssociationSpec {
	ports := &quantStageAssociationCapabilityPorts{}
	capabilities, err := quantbootstrap.NewResearchflowCapabilities(quantbootstrap.ResearchflowDependencies{
		DailyBarsSnapshotCreator: ports, CloseSeriesSnapshotReader: ports,
		TradingFactsSnapshotCreator: ports, TradingFactsReader: ports, TradingFactsPreparer: ports,
		OrderBookSnapshotCreator: ports, OrderBookFactsReader: ports,
		LimitPoolSnapshotCreator: ports, LimitPoolFactsReader: ports,
		RiskDecisionIDs: ports, DB: &sql.DB{},
		Now:                    func() time.Time { return time.Unix(1, 0).UTC() },
		DailyBarsProviderCodes: []string{"eastmoney"},
	})
	if err != nil {
		panic(err)
	}
	if capabilities == nil {
		return nil
	}
	declaration := capabilities.Declaration()
	var specs []quantStageAssociationSpec
	for _, descriptor := range declaration.OutputRegistries {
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
		Results  []struct {
			ResultID string `json:"result_id"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", err
	}
	if payload.ResultID != "" {
		return payload.ResultID, nil
	}
	if len(payload.Results) == 0 {
		return "", errors.New("Quant Stage payload has no result_id")
	}
	return payload.Results[0].ResultID, nil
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
	runs    researchflowbootstrap.RunStageReader
	outputs researchflowbootstrap.StageOutputAssociationReader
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
