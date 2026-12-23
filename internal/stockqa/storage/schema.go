package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ValidateSchema 检查 StockQA Migration 创建的关键列，避免代码与实际表结构脱节。
func ValidateSchema(ctx context.Context, db *sql.DB) error {
	if ctx == nil || db == nil {
		return errors.New("StockQA schema validation requires context and database")
	}
	required := map[string][]string{
		"stockqa_conversations": {"conversation_id", "owner_subject", "title", "created_at", "updated_at", "last_message_at"},
		"stockqa_messages":      {"message_id", "conversation_id", "owner_subject", "sequence_no", "role", "status", "content", "metadata", "created_at"},
	}
	for table, columns := range required {
		for _, column := range columns {
			var count int
			if err := db.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=? AND COLUMN_NAME=?",
				table, column).Scan(&count); err != nil {
				return fmt.Errorf("检查 StockQA 表 %s 列 %s 失败: %w", table, column, err)
			}
			if count != 1 {
				return fmt.Errorf("StockQA 表 %s 缺少必要列 %s", table, column)
			}
		}
	}
	return nil
}
