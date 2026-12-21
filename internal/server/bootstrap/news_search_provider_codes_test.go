package bootstrap

import (
	"fmt"

	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

func newsSearchProviderCodesFromCapabilities(capabilities *newsmodulebootstrap.ResearchflowCapabilities) ([]string, error) {
	if capabilities == nil {
		return nil, fmt.Errorf("News Researchflow capabilities are not configured")
	}
	declaration := capabilities.Declaration()
	for _, inventory := range declaration.ResourceInventories {
		if inventory.PolicyRef == stageport.NewsSearchConfiguredProvidersRef &&
			inventory.Kind == stageport.ResourceInventoryProviderCodes {
			return append([]string(nil), inventory.Values...), nil
		}
	}
	return nil, fmt.Errorf("News Search Provider inventory is not declared")
}
