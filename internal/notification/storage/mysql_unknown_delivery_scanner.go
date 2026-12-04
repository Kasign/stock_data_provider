package storage

import (
	"context"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
)

// ListUnknownDeliveryIDs 使用稳定主键游标扫描 Unknown Delivery。
// 游标由调用方持有；单次查询严格受 limit 限制，避免全表加载。
func (r *MySQLDeliveryRepository) ListUnknownDeliveryIDs(
	ctx context.Context,
	afterDeliveryID string,
	limit int,
) ([]string, error) {
	if r == nil || r.db == nil || ctx == nil || limit < 1 || limit > 1000 ||
		afterDeliveryID != "" && len(afterDeliveryID) > 128 {
		return nil, errors.New("notification storage: invalid unknown delivery scan")
	}
	rows, err := r.db.QueryContext(ctx, `SELECT delivery_id
		FROM notification_deliveries
		WHERE status = ? AND BINARY delivery_id > BINARY ?
		ORDER BY BINARY delivery_id ASC
		LIMIT ?`, string(domain.DeliveryUnknown), afterDeliveryID, limit)
	if err != nil {
		return nil, fmt.Errorf("notification storage: scan unknown delivery IDs: %w", err)
	}
	defer rows.Close()

	ids := make([]string, 0, limit)
	previous := afterDeliveryID
	for rows.Next() {
		var deliveryID string
		if err := rows.Scan(&deliveryID); err != nil {
			return nil, fmt.Errorf("notification storage: read unknown delivery ID: %w", err)
		}
		if deliveryID == "" || deliveryID <= previous || len(deliveryID) > 128 {
			return nil, errors.New("notification storage: unknown delivery scan returned invalid ID order")
		}
		ids = append(ids, deliveryID)
		previous = deliveryID
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("notification storage: iterate unknown delivery IDs: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("notification storage: close unknown delivery scan: %w", err)
	}
	return ids, nil
}

var _ application.UnknownDeliveryScanner = (*MySQLDeliveryRepository)(nil)
