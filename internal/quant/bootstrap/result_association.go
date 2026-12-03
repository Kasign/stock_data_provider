package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// resultAssociationOutputEntries returns the authoritative output contracts
// for Quant result-bearing Stages. The descriptors remain owned by Quant.
func resultAssociationOutputEntries() []stageport.OutputEntry {
	descriptors := []stageport.OutputRegistryDescriptor{
		sma20StageOutputDescriptor(),
		factorStageOutputDescriptor(),
		trendStageOutputDescriptor(),
		riskStageOutputDescriptor(),
	}
	entries := make([]stageport.OutputEntry, 0, len(descriptors))
	for _, descriptor := range descriptors {
		entries = append(entries, descriptor.Entries...)
	}
	return entries
}

// extractResultID parses the domain ResultID from a validated Quant Stage payload.
// Unknown Stage codes are rejected; no generic JSON field probing or fallback exists.
func extractResultID(stageCode string, payload json.RawMessage) (string, error) {
	if len(payload) == 0 {
		return "", errors.New("Quant Stage output payload is empty")
	}
	switch stageCode {
	case quantstagecontract.SMA20StageCode:
		var output quantstagecontract.SMA20Output
		if err := json.Unmarshal(payload, &output); err != nil {
			return "", fmt.Errorf("decode Quant SMA20 output: %w", err)
		}
		return output.ResultID, nil
	case quantstagecontract.FactorStageCode:
		var output quantstagecontract.FactorOutput
		if err := json.Unmarshal(payload, &output); err != nil {
			return "", fmt.Errorf("decode Quant Factor output: %w", err)
		}
		return output.ResultID, nil
	case quantstagecontract.TrendStageCode:
		var output quantstagecontract.TrendOutput
		if err := json.Unmarshal(payload, &output); err != nil {
			return "", fmt.Errorf("decode Quant Trend output: %w", err)
		}
		return output.ResultID, nil
	case quantstagecontract.RiskStageCode:
		var output quantstagecontract.RiskOutput
		if err := json.Unmarshal(payload, &output); err != nil {
			return "", fmt.Errorf("decode Quant Risk output: %w", err)
		}
		return output.ResultID, nil
	default:
		return "", fmt.Errorf("unsupported Quant result-bearing Stage %q", stageCode)
	}
}

// NewResultAssociationVerifier constructs the Quant Application verifier from
// Quant-owned Stage output descriptors and Root-provided Researchflow ports.
func NewResultAssociationVerifier(
	runs quantcontract.RunStageReader,
	outputs quantcontract.StageOutputAssociationReader,
) (quantcontract.ResultAssociationVerifier, error) {
	return quantapplication.NewResultAssociationVerifier(resultAssociationContracts(), runs, outputs)
}

// NewGetResultsForRun constructs the Quant Application result-discovery use case.
// The caller must pass a Run Stage set only after Researchflow Owner authorization.
func NewGetResultsForRun(
	outputs quantcontract.StageOutputAssociationReader,
	results quantcontract.ResultReader,
) (*quantcontract.GetResultsForRun, error) {
	return quantapplication.NewGetResultsForRun(resultAssociationContracts(), outputs, results)
}

func resultAssociationContracts() []quantapplication.ResultOutputContract {
	entries := resultAssociationOutputEntries()
	contracts := make([]quantapplication.ResultOutputContract, 0, len(entries))
	for _, entry := range entries {
		entry := entry
		contracts = append(contracts, quantapplication.ResultOutputContract{
			StageCode: entry.StageCode, OutputType: entry.OutputType, SchemaVersion: entry.SchemaVersion,
			PayloadSchemaRef: entry.PayloadSchemaRef, QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
			PayloadValidator: entry.PayloadValidator, QualitySummaryValidator: entry.QualitySummaryValidator,
			ExtractResultID: func(payload json.RawMessage) (string, error) {
				return extractResultID(entry.StageCode, payload)
			},
		})
	}
	return contracts
}
