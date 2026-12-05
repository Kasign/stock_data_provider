package bootstrap

import (
	"context"
	"time"
)

// RunEvidenceLedger records which Research Evidence each Run materialized for
// one News identity. It is the idempotency boundary between "the Run produced
// this News item" and "Research holds exactly one Evidence row for it".
type RunEvidenceLedger interface {
	GetRunEvidenceRef(context.Context, string, string) (string, bool, error)
	RecordRunEvidenceRef(context.Context, string, string, string, time.Time) (string, error)
}

// RunEvidenceLedger exposes the Run Evidence ledger to the composition root.
func (p *Persistence) RunEvidenceLedger() RunEvidenceLedger {
	if p == nil || p.runs == nil {
		return nil
	}
	ledger, _ := p.runs.(RunEvidenceLedger)
	return ledger
}
