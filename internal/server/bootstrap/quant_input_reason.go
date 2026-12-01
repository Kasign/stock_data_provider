package bootstrap

import "example.com/stock-analysis-flow/internal/researchflow/execution"

// quantInputInapplicableReasonCode delegates the closed reason-code projection
// to the Researchflow-owned Quant execution adapter.
func quantInputInapplicableReasonCode(stagePrefix string, err error) (string, bool) {
	return researchflowexecution.QuantInputInapplicableReasonCode(stagePrefix, err)
}
