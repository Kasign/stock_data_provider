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

// SchemaStatements 返回当前模块的完整数据库结构。
// 建表语句允许重复执行，服务重启时不会因表已存在而失败。
func SchemaStatements() []string {
	return []string{
		"CREATE TABLE IF NOT EXISTS stockqa_conversations (conversation_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, owner_subject VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL, title VARCHAR(255) NOT NULL DEFAULT '', created_at DATETIME(6) NOT NULL, updated_at DATETIME(6) NOT NULL, last_message_at DATETIME(6) NULL, PRIMARY KEY (conversation_id), UNIQUE KEY uq_stockqa_conversation_owner (owner_subject, conversation_id), KEY idx_stockqa_conversation_owner_updated (owner_subject, updated_at, conversation_id)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
		"CREATE TABLE IF NOT EXISTS stockqa_messages (message_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, conversation_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, owner_subject VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL, sequence_no BIGINT UNSIGNED NOT NULL, role VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, status VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'complete', content LONGTEXT NOT NULL, metadata LONGTEXT NOT NULL, created_at DATETIME(6) NOT NULL, PRIMARY KEY (message_id), UNIQUE KEY uq_stockqa_message_sequence (conversation_id, sequence_no), KEY idx_stockqa_message_owner_conversation (owner_subject, conversation_id, sequence_no), CONSTRAINT fk_stockqa_message_conversation FOREIGN KEY (owner_subject, conversation_id) REFERENCES stockqa_conversations (owner_subject, conversation_id) ON DELETE CASCADE, CONSTRAINT chk_stockqa_message_role CHECK (role IN ('user', 'assistant')), CONSTRAINT chk_stockqa_message_status CHECK (status IN ('complete', 'failed'))) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
	}
}
