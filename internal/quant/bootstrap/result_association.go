package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"

	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// ResultAssociationOutputEntries returns the authoritative output contracts
// for Quant result-bearing Stages. The descriptors remain owned by Quant.
func ResultAssociationOutputEntries() []stageport.OutputEntry {
	descriptors := []stageport.OutputRegistryDescriptor{
		SMA20StageOutputDescriptor(),
		FactorStageOutputDescriptor(),
		TrendStageOutputDescriptor(),
		RiskStageOutputDescriptor(),
	}
	entries := make([]stageport.OutputEntry, 0, len(descriptors))
	for _, descriptor := range descriptors {
		entries = append(entries, descriptor.Entries...)
	}
	return entries
}

// ExtractResultID parses the domain ResultID from a validated Quant Stage payload.
// Unknown Stage codes are rejected; no generic JSON field probing or fallback exists.
func ExtractResultID(stageCode string, payload json.RawMessage) (string, error) {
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
