package application

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// UnknownReconciliationPageReport 是一次有界扫描页的结果，不包含 Delivery 内容或渠道证据。
type UnknownReconciliationPageReport struct {
	Scanned      int
	Reconciled   int
	Failed       int
	NextCursor   string
	PageComplete bool
}

// ReconcilePage 对 Unknown Delivery 做稳定游标分页对账。
// 单页最多处理 limit 条；单条失败不会阻止同页后续记录，但会通过返回错误暴露给 Worker 诊断。
func (s *UnknownDeliveryReconciliationService) ReconcilePage(
	ctx context.Context,
	scanner UnknownDeliveryScanner,
	afterDeliveryID string,
	now time.Time,
	limit int,
	randomUnit func() (float64, error),
) (UnknownReconciliationPageReport, error) {
	var report UnknownReconciliationPageReport
	if s == nil || scanner == nil || ctx == nil || !isRecoveryUTC(now) ||
		limit < 1 || limit > 1000 || randomUnit == nil ||
		len(afterDeliveryID) > 128 {
		return report, ErrUnknownDeliverySnapshotUnavailable
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	ids, err := scanner.ListUnknownDeliveryIDs(ctx, afterDeliveryID, limit)
	if err != nil {
		return report, fmt.Errorf("notification: list unknown deliveries: %w", err)
	}
	if len(ids) > limit {
		return report, fmt.Errorf("%w: unknown scanner exceeded requested limit", ErrUnknownReconciliationConflict)
	}
	previous := afterDeliveryID
	for _, deliveryID := range ids {
		if deliveryID == "" || deliveryID <= previous || len(deliveryID) > 128 {
			return report, fmt.Errorf("%w: unknown scanner returned invalid cursor order", ErrUnknownReconciliationConflict)
		}
		previous = deliveryID
	}
	report.Scanned = len(ids)
	report.NextCursor = afterDeliveryID
	var failures []error
	for index, deliveryID := range ids {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		unit, entropyErr := randomUnit()
		if entropyErr != nil {
			failures = append(failures, fmt.Errorf("notification: unknown reconciliation entropy: %w", entropyErr))
			break
		}
		_, _, reconcileErr := s.Reconcile(ctx, deliveryID, now, unit)
		report.NextCursor = deliveryID
		if reconcileErr != nil {
			if errors.Is(reconcileErr, ErrUnknownReconciliationNotApplicable) ||
				errors.Is(reconcileErr, ErrUnknownDeliverySnapshotNotConsistent) {
				continue
			}
			report.Failed++
			failures = append(failures, fmt.Errorf("notification: reconcile unknown delivery %s: %w", deliveryID, reconcileErr))
			continue
		}
		report.Reconciled++
		if index+1 < len(ids) {
			if err := ctx.Err(); err != nil {
				failures = append(failures, err)
				break
			}
		}
	}
	report.PageComplete = len(ids) < limit && report.NextCursor == lastUnknownID(ids, report.NextCursor)
	return report, errors.Join(failures...)
}

func lastUnknownID(ids []string, fallback string) string {
	if len(ids) == 0 {
		return fallback
	}
	return ids[len(ids)-1]
}
