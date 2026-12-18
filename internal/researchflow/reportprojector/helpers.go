package reportprojector

import (
	"encoding/json"
	"sort"

	"example.com/stock-analysis-flow/internal/researchflow/resultvalidation"
)

func marshalRunResultPayload(payload resultvalidation.RunResultPayload) ([]byte, error) {
	return json.Marshal(payload)
}

func sortStrings(values []string) {
	sort.Strings(values)
}
