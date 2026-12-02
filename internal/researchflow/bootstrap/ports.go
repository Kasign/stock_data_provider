package bootstrap

import (
	"context"
	"time"
)

// RequestIdentity is the trusted caller-context contract consumed by Owner use cases.
type RequestIdentity interface {
	AuthenticatedCallerRef(context.Context) (string, error)
	OriginatingRequestID(context.Context) *string
	CorrelationID(context.Context) string
}

// DatabaseClock is the database-authoritative UTC clock contract.
type DatabaseClock interface {
	NowUTC(context.Context) (time.Time, error)
}

// IDGenerator creates opaque Researchflow resource references.
type IDGenerator interface {
	NewRef(context.Context, string) (string, error)
}

// RunReader exposes only the stable Application read result required by Root adapters.
type RunReader interface {
	GetRun(context.Context, string) (CreateRunResult, error)
}
