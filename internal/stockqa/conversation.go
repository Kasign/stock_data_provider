package stockqa

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrConversationNotFound = errors.New("问股会话不存在")
	ErrInvalidConversation  = errors.New("问股会话数据无效")
)

// Conversation 保存一段可跨浏览器恢复的问股会话。
// OwnerSubject 来自服务端认证主体，不允许使用浏览器或设备标识代替。
type Conversation struct {
	ID            string
	OwnerSubject  string
	Title         string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	LastMessageAt *time.Time
}

// Message 保存一条用户或助手消息。
// Status 区分正常回答与失败回答，确保模型失败也能作为历史记录恢复。
// Metadata 只保存结构化的分析时点、证据引用和模型结果摘要，不保存完整 Prompt。
type Message struct {
	ID             string
	ConversationID string
	OwnerSubject   string
	Sequence       uint64
	Role           string
	Status         string
	Content        string
	Metadata       json.RawMessage
	CreatedAt      time.Time
}

// ConversationCursor 使用不可变创建时间和会话 ID 定位下一页，避免消息更新时会话跨页移动。
type ConversationCursor struct {
	CreatedAt time.Time
	ID        string
}

// ConversationRepository 是 StockQA 会话和消息的持久化边界。
// 每个方法都要求 OwnerSubject，避免只凭会话 ID 读取或修改其他主体的数据。
type ConversationRepository interface {
	CreateConversation(ctx context.Context, value Conversation) error
	ListConversations(ctx context.Context, ownerSubject string, cursor *ConversationCursor, limit int) ([]Conversation, error)
	GetConversation(ctx context.Context, ownerSubject, conversationID string) (Conversation, error)
	DeleteConversation(ctx context.Context, ownerSubject, conversationID string) error
	AppendMessage(ctx context.Context, value Message) (Message, error)
	ListMessages(ctx context.Context, ownerSubject, conversationID string, afterSequence uint64, limit int) ([]Message, error)
	// ListRecentMessages 返回最近消息，按从旧到新的顺序排列，供多轮问股理解上下文。
	ListRecentMessages(ctx context.Context, ownerSubject, conversationID string, limit int) ([]Message, error)
}

// ValidateConversation 校验会话的必要身份和时间字段。
func ValidateConversation(value Conversation) error {
	if strings.TrimSpace(value.ID) == "" || len(value.ID) > 64 ||
		strings.TrimSpace(value.OwnerSubject) == "" || utf8.RuneCountInString(value.OwnerSubject) > 128 ||
		utf8.RuneCountInString(value.Title) > 255 || value.CreatedAt.IsZero() || value.UpdatedAt.IsZero() ||
		value.UpdatedAt.Before(value.CreatedAt) {
		return ErrInvalidConversation
	}
	if value.LastMessageAt != nil && value.LastMessageAt.Before(value.CreatedAt) {
		return ErrInvalidConversation
	}
	return nil
}

// ValidateMessage 校验消息正文和身份；消息顺序与缺省创建时间由 Repository 负责。
func ValidateMessage(value Message) error {
	if strings.TrimSpace(value.ID) == "" || len(value.ID) > 64 ||
		strings.TrimSpace(value.ConversationID) == "" || len(value.ConversationID) > 64 ||
		strings.TrimSpace(value.OwnerSubject) == "" || utf8.RuneCountInString(value.OwnerSubject) > 128 ||
		(value.Role != "user" && value.Role != "assistant") ||
		(value.Status != "" && value.Status != "complete" && value.Status != "failed") ||
		(value.Role == "user" && value.Status == "failed") ||
		strings.TrimSpace(value.Content) == "" || value.Sequence != 0 {
		return ErrInvalidConversation
	}
	if len(value.Metadata) > 0 && !json.Valid(value.Metadata) {
		return ErrInvalidConversation
	}
	return nil
}
