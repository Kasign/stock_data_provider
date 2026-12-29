package stockqa

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// ConversationApplication 封装问股会话的创建、查询和删除用例。
// Server 只负责 HTTP 身份认证与响应投影，不直接调用 ConversationRepository。
type ConversationApplication struct {
	repository ConversationRepository
	now        func() time.Time
	newID      func() (string, error)
}

// NewConversationApplication 创建会话应用；Repository 仍由 StockQA Bootstrap 装配。
func NewConversationApplication(repository ConversationRepository) (*ConversationApplication, error) {
	if repository == nil {
		return nil, errors.New("问股会话应用缺少 Repository")
	}
	return &ConversationApplication{
		repository: repository,
		now:        func() time.Time { return time.Now().UTC() },
		newID:      newConversationID,
	}, nil
}

// CreateConversation 使用可信 Owner 身份创建会话；ID 和时间由 StockQA 生成。
func (a *ConversationApplication) CreateConversation(
	ctx context.Context,
	ownerSubject, title string,
) (Conversation, error) {
	if err := a.validateRequest(ctx, ownerSubject); err != nil {
		return Conversation{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "新建问股"
	}
	if utf8.RuneCountInString(title) > 255 {
		return Conversation{}, ErrInvalidConversation
	}
	id, err := a.newID()
	if err != nil {
		return Conversation{}, err
	}
	now := a.now().UTC()
	if now.IsZero() {
		return Conversation{}, ErrInvalidConversation
	}
	value := Conversation{
		ID: id, OwnerSubject: strings.TrimSpace(ownerSubject), Title: title,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := ValidateConversation(value); err != nil {
		return Conversation{}, err
	}
	if err := a.repository.CreateConversation(ctx, value); err != nil {
		return Conversation{}, err
	}
	return value, nil
}

// ListConversations 按 StockQA Repository 的稳定复合游标分页读取当前 Owner 的会话。
func (a *ConversationApplication) ListConversations(
	ctx context.Context,
	ownerSubject string,
	cursor *ConversationCursor,
	limit int,
) ([]Conversation, error) {
	if err := a.validateRequest(ctx, ownerSubject); err != nil {
		return nil, err
	}
	// HTTP 默认取 50 条并额外读取一条判断是否还有下一页；Repository 上限为 101。
	if limit < 1 || limit > 101 {
		return nil, ErrInvalidConversation
	}
	if cursor != nil && (cursor.CreatedAt.IsZero() || strings.TrimSpace(cursor.ID) == "") {
		return nil, ErrInvalidConversation
	}
	return a.repository.ListConversations(ctx, strings.TrimSpace(ownerSubject), cursor, limit)
}

// GetConversation 读取当前 Owner 的会话，不允许只凭会话 ID 查询。
func (a *ConversationApplication) GetConversation(
	ctx context.Context,
	ownerSubject, conversationID string,
) (Conversation, error) {
	if err := a.validateRequest(ctx, ownerSubject); err != nil {
		return Conversation{}, err
	}
	if strings.TrimSpace(conversationID) == "" || len(conversationID) > 64 {
		return Conversation{}, ErrInvalidConversation
	}
	return a.repository.GetConversation(ctx, strings.TrimSpace(ownerSubject), strings.TrimSpace(conversationID))
}

// DeleteConversation 删除当前 Owner 的会话及其消息。
func (a *ConversationApplication) DeleteConversation(
	ctx context.Context,
	ownerSubject, conversationID string,
) error {
	if err := a.validateRequest(ctx, ownerSubject); err != nil {
		return err
	}
	if strings.TrimSpace(conversationID) == "" || len(conversationID) > 64 {
		return ErrInvalidConversation
	}
	return a.repository.DeleteConversation(ctx, strings.TrimSpace(ownerSubject), strings.TrimSpace(conversationID))
}

// ListMessages 按消息序号增量读取；Repository 同时负责复核会话归属。
func (a *ConversationApplication) ListMessages(
	ctx context.Context,
	ownerSubject, conversationID string,
	afterSequence uint64,
	limit int,
) ([]Message, error) {
	if err := a.validateRequest(ctx, ownerSubject); err != nil {
		return nil, err
	}
	if strings.TrimSpace(conversationID) == "" || len(conversationID) > 64 || limit < 1 || limit > 500 {
		return nil, ErrInvalidConversation
	}
	return a.repository.ListMessages(ctx, strings.TrimSpace(ownerSubject), strings.TrimSpace(conversationID), afterSequence, limit)
}

func (a *ConversationApplication) validateRequest(ctx context.Context, ownerSubject string) error {
	if a == nil || a.repository == nil {
		return errors.New("问股会话应用未装配")
	}
	if ctx == nil {
		return errors.New("问股会话请求 context 不能为空")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(ownerSubject) == "" || utf8.RuneCountInString(ownerSubject) > 128 {
		return ErrInvalidConversation
	}
	return nil
}

// newConversationID 使用随机 ID，避免依赖浏览器、设备或时间戳生成会话身份。
func newConversationID() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return "conv_" + hex.EncodeToString(random[:]), nil
}
