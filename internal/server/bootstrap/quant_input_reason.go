package bootstrap

import quantcontract "example.com/stock-analysis-flow/internal/quant/contract"

// quantInputInapplicableReasonCode delegates the closed reason-code projection
// to the Quant-owned public contract.
func quantInputInapplicableReasonCode(stagePrefix string, err error) (string, bool) {
	return quantcontract.InputInapplicableReasonCode(stagePrefix, err)
}
