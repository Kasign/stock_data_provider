package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/stockqa"
)

var ErrInvalidRepository = errors.New("StockQA Repository 无效")

type Clock func() time.Time

type Repository struct {
	db  *sql.DB
	now Clock
}

var _ stockqa.ConversationRepository = (*Repository)(nil)

// NewRepository 使用 Root Server 已打开的 MariaDB，不创建或关闭数据库连接池。
func NewRepository(db *sql.DB, clock Clock) (*Repository, error) {
	if db == nil {
		return nil, ErrInvalidRepository
	}
	if clock == nil {
		clock = time.Now
	}
	return &Repository{db: db, now: clock}, nil
}

// CreateConversation 创建会话；OwnerSubject 和 ID 一起构成后续访问边界。
func (r *Repository) CreateConversation(ctx context.Context, value stockqa.Conversation) error {
	if r == nil || r.db == nil {
		return ErrInvalidRepository
	}
	if ctx == nil {
		return errors.New("context 不能为空")
	}
	if err := stockqa.ValidateConversation(value); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO stockqa_conversations (conversation_id, owner_subject, title, created_at, updated_at, last_message_at) VALUES (?, ?, ?, ?, ?, ?)",
		value.ID, value.OwnerSubject, value.Title, value.CreatedAt.UTC(), value.UpdatedAt.UTC(), nullableTime(value.LastMessageAt))
	if err != nil {
		return fmt.Errorf("创建问股会话失败: %w", err)
	}
	return nil
}

// ListConversations 按创建时间和会话 ID 倒序分页，只返回当前 Owner 的会话。
// 创建时间不会因新消息变化，因此翻页过程中会话活跃度变化也不会让记录跨页或漏读。
func (r *Repository) ListConversations(ctx context.Context, ownerSubject string, cursor *stockqa.ConversationCursor, limit int) ([]stockqa.Conversation, error) {
	if r == nil || r.db == nil {
		return nil, ErrInvalidRepository
	}
	if ctx == nil || ownerSubject == "" || limit < 1 || limit > 101 {
		return nil, errors.New("会话列表查询参数无效")
	}
	query := "SELECT conversation_id, owner_subject, title, created_at, updated_at, last_message_at FROM stockqa_conversations WHERE owner_subject=?"
	args := []any{ownerSubject}
	if cursor != nil {
		if cursor.CreatedAt.IsZero() || cursor.ID == "" {
			return nil, errors.New("会话列表游标无效")
		}
		query += " AND (created_at < ? OR (created_at = ? AND conversation_id < ?))"
		args = append(args, cursor.CreatedAt.UTC(), cursor.CreatedAt.UTC(), cursor.ID)
	}
	query += " ORDER BY created_at DESC, conversation_id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询问股会话列表失败: %w", err)
	}
	defer rows.Close()
	values := make([]stockqa.Conversation, 0)
	for rows.Next() {
		value, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取问股会话列表失败: %w", err)
	}
	return values, nil
}

// GetConversation 同时按 Owner 和会话 ID 查询，避免猜中其他人的 ID 后越权读取。
func (r *Repository) GetConversation(ctx context.Context, ownerSubject, conversationID string) (stockqa.Conversation, error) {
	if r == nil || r.db == nil {
		return stockqa.Conversation{}, ErrInvalidRepository
	}
	if ctx == nil || ownerSubject == "" || conversationID == "" {
		return stockqa.Conversation{}, errors.New("会话读取参数无效")
	}
	row := r.db.QueryRowContext(ctx,
		"SELECT conversation_id, owner_subject, title, created_at, updated_at, last_message_at FROM stockqa_conversations WHERE owner_subject=? AND conversation_id=?",
		ownerSubject, conversationID)
	value, err := scanConversation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return stockqa.Conversation{}, stockqa.ErrConversationNotFound
	}
	return value, err
}

// DeleteConversation 删除会话及其消息；外键级联只影响该会话。
func (r *Repository) DeleteConversation(ctx context.Context, ownerSubject, conversationID string) error {
	if r == nil || r.db == nil {
		return ErrInvalidRepository
	}
	if ctx == nil || ownerSubject == "" || conversationID == "" {
		return errors.New("会话删除参数无效")
	}
	result, err := r.db.ExecContext(ctx,
		"DELETE FROM stockqa_conversations WHERE owner_subject=? AND conversation_id=?",
		ownerSubject, conversationID)
	if err != nil {
		return fmt.Errorf("删除问股会话失败: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("确认问股会话删除结果失败: %w", err)
	}
	if affected == 0 {
		return stockqa.ErrConversationNotFound
	}
	return nil
}

// AppendMessage 在锁定会话行的事务内分配连续序号并追加消息。
// 这样即使同一会话的两条消息并发写入，也不会得到重复序号。
func (r *Repository) AppendMessage(ctx context.Context, value stockqa.Message) (stockqa.Message, error) {
	if r == nil || r.db == nil {
		return stockqa.Message{}, ErrInvalidRepository
	}
	if ctx == nil {
		return stockqa.Message{}, errors.New("context 不能为空")
	}
	if value.Status == "" {
		value.Status = "complete"
	}
	if err := stockqa.ValidateMessage(value); err != nil {
		return stockqa.Message{}, err
	}
	if len(value.Metadata) == 0 {
		value.Metadata = json.RawMessage("{}")
	}
	createdAt := value.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = r.now().UTC()
	}
	if createdAt.IsZero() {
		return stockqa.Message{}, errors.New("消息创建时间无效")
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return stockqa.Message{}, fmt.Errorf("开始问股消息事务失败: %w", err)
	}
	defer tx.Rollback()

	// 先锁定会话行，既确认 Owner 归属，也让同一会话的并发消息按序写入。
	var conversationID string
	if err := tx.QueryRowContext(ctx,
		"SELECT conversation_id FROM stockqa_conversations WHERE owner_subject=? AND conversation_id=? FOR UPDATE",
		value.OwnerSubject, value.ConversationID).Scan(&conversationID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return stockqa.Message{}, stockqa.ErrConversationNotFound
		}
		return stockqa.Message{}, fmt.Errorf("锁定问股会话失败: %w", err)
	}

	var lastSequence uint64
	sequenceErr := tx.QueryRowContext(ctx,
		"SELECT sequence_no FROM stockqa_messages WHERE owner_subject=? AND conversation_id=? ORDER BY sequence_no DESC LIMIT 1 FOR UPDATE",
		value.OwnerSubject, value.ConversationID).Scan(&lastSequence)
	if sequenceErr != nil && !errors.Is(sequenceErr, sql.ErrNoRows) {
		return stockqa.Message{}, fmt.Errorf("读取问股消息顺序失败: %w", sequenceErr)
	}
	value.Sequence = lastSequence + 1
	_, err = tx.ExecContext(ctx,
		"INSERT INTO stockqa_messages (message_id, conversation_id, owner_subject, sequence_no, role, status, content, metadata, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		value.ID, value.ConversationID, value.OwnerSubject, value.Sequence, value.Role, value.Status, value.Content, string(value.Metadata), createdAt)
	if err != nil {
		return stockqa.Message{}, fmt.Errorf("保存问股消息失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE stockqa_conversations SET updated_at=?, last_message_at=? WHERE owner_subject=? AND conversation_id=?",
		createdAt, createdAt, value.OwnerSubject, value.ConversationID); err != nil {
		return stockqa.Message{}, fmt.Errorf("更新问股会话时间失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return stockqa.Message{}, fmt.Errorf("提交问股消息事务失败: %w", err)
	}
	value.CreatedAt = createdAt
	return value, nil
}

// ListMessages 按序号读取指定会话的消息；afterSequence 用于后续增量加载。
// ListRecentMessages 只读取会话最近几条消息，避免长会话为了追问上下文而全量扫描历史。
func (r *Repository) ListRecentMessages(ctx context.Context, ownerSubject, conversationID string, limit int) ([]stockqa.Message, error) {
	if r == nil || r.db == nil {
		return nil, ErrInvalidRepository
	}
	if ctx == nil || ownerSubject == "" || conversationID == "" || limit < 1 || limit > 20 {
		return nil, errors.New("最近问股消息查询参数无效")
	}
	var exists int
	if err := r.db.QueryRowContext(ctx,
		"SELECT 1 FROM stockqa_conversations WHERE owner_subject=? AND conversation_id=?",
		ownerSubject, conversationID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, stockqa.ErrConversationNotFound
		}
		return nil, fmt.Errorf("确认问股会话归属失败: %w", err)
	}
	rows, err := r.db.QueryContext(ctx,
		"SELECT message_id, conversation_id, owner_subject, sequence_no, role, status, content, metadata, created_at FROM stockqa_messages WHERE owner_subject=? AND conversation_id=? ORDER BY sequence_no DESC LIMIT ?",
		ownerSubject, conversationID, limit)
	if err != nil {
		return nil, fmt.Errorf("查询最近问股消息失败: %w", err)
	}
	defer rows.Close()
	values := make([]stockqa.Message, 0, limit)
	for rows.Next() {
		var value stockqa.Message
		var metadata string
		if err := rows.Scan(&value.ID, &value.ConversationID, &value.OwnerSubject, &value.Sequence,
			&value.Role, &value.Status, &value.Content, &metadata, &value.CreatedAt); err != nil {
			return nil, fmt.Errorf("读取最近问股消息失败: %w", err)
		}
		value.Metadata = json.RawMessage(metadata)
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取最近问股消息列表失败: %w", err)
	}
	// SQL 为了高效取最新记录使用倒序；交给上层前恢复成正常对话顺序。
	for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
		values[left], values[right] = values[right], values[left]
	}
	return values, nil
}

func (r *Repository) ListMessages(ctx context.Context, ownerSubject, conversationID string, afterSequence uint64, limit int) ([]stockqa.Message, error) {
	if r == nil || r.db == nil {
		return nil, ErrInvalidRepository
	}
	if ctx == nil || ownerSubject == "" || conversationID == "" || limit < 1 || limit > 500 {
		return nil, errors.New("消息列表查询参数无效")
	}
	// 先确认会话归属，避免空消息列表掩盖越权或不存在的会话。
	var exists int
	if err := r.db.QueryRowContext(ctx,
		"SELECT 1 FROM stockqa_conversations WHERE owner_subject=? AND conversation_id=?",
		ownerSubject, conversationID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, stockqa.ErrConversationNotFound
		}
		return nil, fmt.Errorf("确认问股会话归属失败: %w", err)
	}
	rows, err := r.db.QueryContext(ctx,
		"SELECT message_id, conversation_id, owner_subject, sequence_no, role, status, content, metadata, created_at FROM stockqa_messages WHERE owner_subject=? AND conversation_id=? AND sequence_no>? ORDER BY sequence_no ASC LIMIT ?",
		ownerSubject, conversationID, afterSequence, limit)
	if err != nil {
		return nil, fmt.Errorf("查询问股消息失败: %w", err)
	}
	defer rows.Close()
	values := make([]stockqa.Message, 0)
	for rows.Next() {
		var value stockqa.Message
		var metadata string
		if err := rows.Scan(&value.ID, &value.ConversationID, &value.OwnerSubject, &value.Sequence,
			&value.Role, &value.Status, &value.Content, &metadata, &value.CreatedAt); err != nil {
			return nil, fmt.Errorf("读取问股消息失败: %w", err)
		}
		value.Metadata = json.RawMessage(metadata)
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取问股消息列表失败: %w", err)
	}
	return values, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanConversation(row scanner) (stockqa.Conversation, error) {
	var value stockqa.Conversation
	var lastMessageAt sql.NullTime
	if err := row.Scan(&value.ID, &value.OwnerSubject, &value.Title, &value.CreatedAt, &value.UpdatedAt, &lastMessageAt); err != nil {
		return stockqa.Conversation{}, err
	}
	if lastMessageAt.Valid {
		last := lastMessageAt.Time
		value.LastMessageAt = &last
	}
	return value, nil
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC()
}
