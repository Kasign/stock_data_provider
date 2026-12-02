package bootstrap

import (
	"example.com/stock-analysis-flow/internal/quant/bootstrap"
)

// quantInputInapplicableReasonCode delegates the closed reason-code projection
// to the Quant-owned Researchflow Stage adapter.
func quantInputInapplicableReasonCode(stagePrefix string, err error) (string, bool) {
	return bootstrap.QuantInputInapplicableReasonCode(stagePrefix, err)
}
