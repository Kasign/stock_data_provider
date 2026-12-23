package storage

import platformstorage "example.com/stock-analysis-flow/internal/platform/storage"

const MigrationNamespace = "stockqa"

// Migrations 返回 StockQA 自己负责的表结构；会话和消息不复用 Researchflow Run 表。
func Migrations() []platformstorage.Migration {
	return []platformstorage.Migration{
		{
			Version:     1,
			Description: "create final StockQA conversation and message schema",
			Statements: []string{
				"CREATE TABLE stockqa_conversations (conversation_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, owner_subject VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL, title VARCHAR(255) NOT NULL DEFAULT '', created_at DATETIME(6) NOT NULL, updated_at DATETIME(6) NOT NULL, last_message_at DATETIME(6) NULL, PRIMARY KEY (conversation_id), UNIQUE KEY uq_stockqa_conversation_owner (owner_subject, conversation_id), KEY idx_stockqa_conversation_owner_updated (owner_subject, updated_at, conversation_id)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
				"CREATE TABLE stockqa_messages (message_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, conversation_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, owner_subject VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL, sequence_no BIGINT UNSIGNED NOT NULL, role VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, content LONGTEXT NOT NULL, metadata LONGTEXT NOT NULL, created_at DATETIME(6) NOT NULL, PRIMARY KEY (message_id), UNIQUE KEY uq_stockqa_message_sequence (conversation_id, sequence_no), KEY idx_stockqa_message_owner_conversation (owner_subject, conversation_id, sequence_no), CONSTRAINT fk_stockqa_message_conversation FOREIGN KEY (owner_subject, conversation_id) REFERENCES stockqa_conversations (owner_subject, conversation_id) ON DELETE CASCADE, CONSTRAINT chk_stockqa_message_role CHECK (role IN ('user', 'assistant'))) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin",
			},
		},
		{
			Version:     2,
			Description: "persist message completion status",
			Statements: []string{
				"ALTER TABLE stockqa_messages ADD COLUMN status VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT 'complete' AFTER role, ADD CONSTRAINT chk_stockqa_message_status CHECK (status IN ('complete', 'failed'))",
			},
		},
	}
}
