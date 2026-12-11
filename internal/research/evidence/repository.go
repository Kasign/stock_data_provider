package evidence

import stdctx "context"

// Repository stores immutable Research Evidence records.
type Repository interface {
	Append(stdctx.Context, Evidence) error
	Get(stdctx.Context, string) (Evidence, error)
}
