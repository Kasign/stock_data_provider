package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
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
		factorResearchStageOutputDescriptor(),
		factorResearchSeriesStageOutputDescriptor(),
	}
	entries := make([]stageport.OutputEntry, 0, len(descriptors))
	for _, descriptor := range descriptors {
		entries = append(entries, descriptor.Entries...)
	}
	return entries
}

// extractResultID parses the domain ResultID from a validated Quant Stage payload.
// Unknown Stage codes are rejected; no generic JSON field probing or fallback exists.
func extractResultIDs(stageCode string, payload json.RawMessage) ([]string, error) {
	if len(payload) == 0 {
		return nil, errors.New("Quant Stage output payload is empty")
	}
	switch stageCode {
	case quantstage.SMA20StageCode:
		var output quantstage.SMA20Output
		if err := json.Unmarshal(payload, &output); err != nil {
			return nil, fmt.Errorf("decode Quant SMA20 output: %w", err)
		}
		return []string{output.ResultID}, nil
	case quantstage.FactorStageCode:
		var output quantstage.FactorBatchOutput
		if err := json.Unmarshal(payload, &output); err != nil {
			return nil, fmt.Errorf("decode Quant Factor batch output: %w", err)
		}
		ids := make([]string, 0, len(output.Results))
		for _, item := range output.Results {
			ids = append(ids, item.ResultID)
		}
		return ids, nil
	case quantstage.TrendStageCode:
		var output quantstage.TrendOutput
		if err := json.Unmarshal(payload, &output); err != nil {
			return nil, fmt.Errorf("decode Quant Trend output: %w", err)
		}
		return []string{output.ResultID}, nil
	case quantstage.RiskStageCode:
		var output quantstage.RiskOutput
		if err := json.Unmarshal(payload, &output); err != nil {
			return nil, fmt.Errorf("decode Quant Risk output: %w", err)
		}
		return []string{output.ResultID}, nil
	case quantstage.FactorResearchStageCode:
		var output quantstage.FactorResearchStageOutput
		if err := json.Unmarshal(payload, &output); err != nil {
			return nil, fmt.Errorf("decode Quant Factor Research output: %w", err)
		}
		return []string{output.ResultID}, nil
	case quantstage.FactorResearchSeriesStageCode:
		var output quantstage.FactorResearchSeriesStageOutput
		if err := json.Unmarshal(payload, &output); err != nil {
			return nil, fmt.Errorf("decode Quant Factor Research Series output: %w", err)
		}
		return []string{output.ResultID}, nil
	default:
		return nil, fmt.Errorf("unsupported Quant result-bearing Stage %q", stageCode)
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
// Run/Stage snapshots are read internally from Researchflow persistence, never accepted from HTTP input.
func NewGetResultsForRun(
	runs quantcontract.RunStageReader,
	outputs quantcontract.StageOutputAssociationReader,
	results quantcontract.ResultReader,
) (quantcontract.GetResultsForRun, error) {
	return quantapplication.NewGetResultsForRun(resultAssociationContracts(), runs, outputs, results)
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
			ExtractResultIDs: func(payload json.RawMessage) ([]string, error) {
				return extractResultIDs(entry.StageCode, payload)
			},
		})
	}
	return contracts
}
