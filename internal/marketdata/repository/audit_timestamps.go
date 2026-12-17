package repository

import "time"

// ensureSystemObservedAt preserves the first observation time. When no explicit
// observation was supplied, the successful fetch time is the earliest verifiable
// moment the system had this exact source version; DB recorded_at remains separate.
func ensureSystemObservedAt(observedAt **time.Time, fetchedAt time.Time) {
	if observedAt == nil || *observedAt != nil || fetchedAt.IsZero() {
		return
	}
	value := fetchedAt.UTC()
	*observedAt = &value
}
