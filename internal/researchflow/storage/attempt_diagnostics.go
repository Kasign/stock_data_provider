package storage

import (
	"encoding/json"
	"fmt"
	"strings"
)

func decodeAttemptDiagnostics(reasonJSON, diagnosticJSON []byte) ([]string, []string, error) {
	decode := func(raw []byte, label string) ([]string, error) {
		if len(raw) == 0 {
			raw = []byte("[]")
		}
		var values []string
		if err := json.Unmarshal(raw, &values); err != nil {
			return nil, fmt.Errorf("decode Researchflow Attempt %s: %w", label, err)
		}
		if values == nil {
			values = []string{}
		}
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				return nil, fmt.Errorf("decode Researchflow Attempt %s: empty value", label)
			}
		}
		return values, nil
	}
	reasons, err := decode(reasonJSON, "reason_codes")
	if err != nil {
		return nil, nil, err
	}
	diagnostics, err := decode(diagnosticJSON, "diagnostic_refs")
	if err != nil {
		return nil, nil, err
	}
	return reasons, diagnostics, nil
}
