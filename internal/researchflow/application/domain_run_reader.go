package application

import (
	"context"

	"example.com/stock-analysis-flow/internal/researchflow/domain"
)

// DomainRunAggregate is an internal Application port result for use cases that
// must apply Domain state-machine rules. It is never returned to Server/HTTP.
type DomainRunAggregate struct {
	Run    domain.Run
	Stages []domain.Stage
}

// DomainRunReader is restricted to Researchflow-owned Application use cases
// that need Domain entities to execute domain policies or state transitions.
type DomainRunReader interface {
	GetRunDomain(context.Context, string) (DomainRunAggregate, error)
}
