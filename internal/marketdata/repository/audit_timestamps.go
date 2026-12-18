package repository

import "time"

// ensureSystemObservedAt 保留来源版本首次被系统观察到的时间。
// 未提供独立观察时刻时，以成功采集时间作为最早可验证的观察时间；
// 数据库 recorded_at 仍单独记录，不互相覆盖。
func ensureSystemObservedAt(observedAt **time.Time, fetchedAt time.Time) {
	if observedAt == nil || *observedAt != nil || fetchedAt.IsZero() {
		return
	}
	value := fetchedAt.UTC()
	*observedAt = &value
}
