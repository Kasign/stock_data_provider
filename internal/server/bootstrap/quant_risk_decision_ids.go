package bootstrap

import (
	"context"
	"errors"

	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
)

// quantRiskDecisionIDs adapts the Researchflow ID generator to Quant's
// domain-owned Risk Decision identity purpose.
type quantRiskDecisionIDs struct {
	generator researchflowbootstrap.IDGenerator
}

var _ quantcontract.RiskDecisionIDGenerator = quantRiskDecisionIDs{}

func (ids quantRiskDecisionIDs) NewDecisionID(ctx context.Context) (string, error) {
	if ids.generator == nil {
		return "", errors.New("Quant Risk decision identity generator is unavailable")
	}
	return ids.generator.NewRef(ctx, quantbootstrap.QuantRiskDecisionPurpose)
}
