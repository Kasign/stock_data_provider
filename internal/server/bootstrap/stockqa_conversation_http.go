package bootstrap

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/stock-analysis-flow/internal/platform/security"
	"example.com/stock-analysis-flow/internal/stockqa"
)

// stockQAConversationHTTPHandler 只负责问股历史记录的 HTTP 映射。
// 会话和消息通过 StockQA Application 读写，Owner 身份只从认证上下文读取。
type stockQAConversationHTTPHandler struct {
	authenticator ownerSessionRequestAuthenticator
	cookieName    string
	conversations *stockqa.ConversationApplication
	application   *stockqa.QuestionApplication
}

// stockQACreateConversationRequest 是浏览器创建空会话时允许提交的字段；Owner 身份由服务端注入。
type stockQACreateConversationRequest struct {
	SchemaVersion string `json:"schema_version"`
	Title         string `json:"title"`
}

// stockQAAskQuestionRequest 是问股提交接口唯一接受的输入；不接受角色、状态、Owner 或模型字段。
type stockQAAskQuestionRequest struct {
	SchemaVersion string `json:"schema_version"`
	Question      string `json:"question"`
}

// stockQAConversationItem 是会话列表和详情使用的稳定 HTTP 投影，不暴露 OwnerSubject。
type stockQAConversationItem struct {
	ID            string     `json:"conversation_id"`
	Title         string     `json:"title"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	LastMessageAt *time.Time `json:"last_message_at,omitempty"`
}

// stockQAMessageItem 只返回恢复对话所需的消息字段和结构化轮次元数据。
type stockQAMessageItem struct {
	ID        string          `json:"message_id"`
	Sequence  uint64          `json:"sequence"`
	Role      string          `json:"role"`
	Status    string          `json:"status"`
	Content   string          `json:"content"`
	Metadata  json.RawMessage `json:"metadata"`
	CreatedAt time.Time       `json:"created_at"`
}

func newStockQAConversationHTTPHandler(owner *ownerSessionComposition) (http.Handler, error) {
	if owner == nil || owner.authenticator == nil || owner.conversationApplication == nil || owner.cookie.Name == "" {
		return nil, errors.New("Owner Session and StockQA conversation application are required")
	}

	handler := &stockQAConversationHTTPHandler{
		authenticator: owner.authenticator,
		cookieName:    owner.cookie.Name,
		conversations: owner.conversationApplication,
		application:   owner.questionApplication,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/stockqa/conversations", handler.list)
	mux.HandleFunc("POST /api/v1/stockqa/conversations", handler.create)
	mux.HandleFunc("GET /api/v1/stockqa/conversations/{conversation_id}", handler.get)
	mux.HandleFunc("DELETE /api/v1/stockqa/conversations/{conversation_id}", handler.delete)
	mux.HandleFunc("GET /api/v1/stockqa/conversations/{conversation_id}/messages", handler.listMessages)
	mux.HandleFunc("POST /api/v1/stockqa/conversations/{conversation_id}/messages", handler.ask)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Owner Session 认证同时执行 Host/Origin 与 CSRF 检查；不接受 Bearer 代替浏览器会话。
		authenticated, ok := authenticateOwnerSessionRequest(
			w, r, handler.authenticator, handler.cookieName,
			"StockQA conversation", "server.stockqa_owner_session_required",
		)
		if !ok {
			return
		}
		mux.ServeHTTP(w, authenticated)
	}), nil
}

// ownerSubject 从已经认证的请求上下文读取主体，绝不接受浏览器提交的 OwnerSubject。
func (h *stockQAConversationHTTPHandler) ownerSubject(r *http.Request) (string, bool) {
	principal, ok := security.PrincipalFromContextValue(r.Context())
	if !ok || principal.Kind != security.IdentityOwner ||
		principal.AuthMethod != security.AuthMethodOwnerSession || principal.Subject != "owner" {
		return "", false
	}
	return principal.Subject, true
}

// stockQAConversationCursor 是服务端分页游标的载荷；浏览器只保存并回传编码后的游标。
type stockQAConversationCursor struct {
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"conversation_id"`
}

func encodeStockQAConversationCursor(value stockqa.Conversation) (string, error) {
	payload, err := json.Marshal(stockQAConversationCursor{CreatedAt: value.CreatedAt.UTC(), ID: value.ID})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func decodeStockQAConversationCursor(raw string) (*stockqa.ConversationCursor, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 2048 {
		return nil, errors.New("会话列表游标无效")
	}
	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, errors.New("会话列表游标无效")
	}
	var value stockQAConversationCursor
	if err := json.Unmarshal(payload, &value); err != nil || value.CreatedAt.IsZero() || value.ID == "" || len(value.ID) > 64 {
		return nil, errors.New("会话列表游标无效")
	}
	return &stockqa.ConversationCursor{CreatedAt: value.CreatedAt.UTC(), ID: value.ID}, nil
}

// list 返回当前登录 Owner 的一页会话摘要；浏览器使用 next_cursor 继续读取，不会静默截断历史。
func (h *stockQAConversationHTTPHandler) list(w http.ResponseWriter, r *http.Request) {
	ownerSubject, ok := h.ownerSubject(r)
	if !ok {
		h.writeInternalError(w, r)
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			writePublicError(w, r, http.StatusBadRequest, publicError{
				Class: "validation", Code: "stockqa.invalid_conversation_limit",
				Message: "conversation limit must be between 1 and 100",
			})
			return
		}
		limit = value
	}
	cursor, err := decodeStockQAConversationCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_conversation_cursor",
			Message: "conversation cursor is invalid",
		})
		return
	}
	items, err := h.conversations.ListConversations(r.Context(), ownerSubject, cursor, limit+1)
	if err != nil {
		h.writeConversationError(w, r, err)
		return
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	response := struct {
		SchemaVersion string                    `json:"schema_version"`
		Items         []stockQAConversationItem `json:"items"`
		NextCursor    string                    `json:"next_cursor,omitempty"`
	}{
		SchemaVersion: "1.0.0",
		Items:         make([]stockQAConversationItem, 0, len(items)),
	}
	for _, item := range items {
		response.Items = append(response.Items, projectStockQAConversation(item))
	}
	if hasMore && len(items) > 0 {
		response.NextCursor, err = encodeStockQAConversationCursor(items[len(items)-1])
		if err != nil {
			h.writeInternalError(w, r)
			return
		}
	}
	h.writeJSON(w, http.StatusOK, response)
}

// create 将经过 HTTP 校验的标题交给 StockQA 应用，由模块生成会话 ID 和创建时间。
func (h *stockQAConversationHTTPHandler) create(w http.ResponseWriter, r *http.Request) {
	ownerSubject, ok := h.ownerSubject(r)
	if !ok {
		h.writeInternalError(w, r)
		return
	}
	if r.Body == nil {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_conversation_request",
			Message: "conversation request is invalid",
		})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var input stockQACreateConversationRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_conversation_request",
			Message: "conversation request is invalid",
		})
		return
	}
	if input.SchemaVersion != "1.0.0" {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_conversation_request",
			Message: "conversation request is invalid",
		})
		return
	}
	title := strings.TrimSpace(input.Title)
	if utf8.RuneCountInString(title) > 255 {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_conversation_title",
			Message: "conversation title must not exceed 255 characters",
		})
		return
	}
	conversation, err := h.conversations.CreateConversation(r.Context(), ownerSubject, title)
	if err != nil {
		h.writeConversationError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusCreated, struct {
		SchemaVersion string                  `json:"schema_version"`
		Conversation  stockQAConversationItem `json:"conversation"`
	}{SchemaVersion: "1.0.0", Conversation: projectStockQAConversation(conversation)})
}

// get 读取单个会话；StockQA 应用和 Repository 都按 OwnerSubject 过滤，避免 ID 猜测越权。
func (h *stockQAConversationHTTPHandler) get(w http.ResponseWriter, r *http.Request) {
	ownerSubject, ok := h.ownerSubject(r)
	if !ok {
		h.writeInternalError(w, r)
		return
	}
	conversationID := r.PathValue("conversation_id")
	if conversationID == "" || len(conversationID) > 64 {
		h.writeInvalidConversationID(w, r)
		return
	}
	conversation, err := h.conversations.GetConversation(r.Context(), ownerSubject, conversationID)
	if err != nil {
		h.writeConversationError(w, r, err)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		SchemaVersion string                  `json:"schema_version"`
		Conversation  stockQAConversationItem `json:"conversation"`
	}{SchemaVersion: "1.0.0", Conversation: projectStockQAConversation(conversation)})
}

// listMessages 按消息序号增量读取，便于浏览器恢复历史或继续加载较早消息。
func (h *stockQAConversationHTTPHandler) listMessages(w http.ResponseWriter, r *http.Request) {
	ownerSubject, ok := h.ownerSubject(r)
	if !ok {
		h.writeInternalError(w, r)
		return
	}
	conversationID := r.PathValue("conversation_id")
	if conversationID == "" || len(conversationID) > 64 {
		h.writeInvalidConversationID(w, r)
		return
	}
	afterSequence := uint64(0)
	if raw := r.URL.Query().Get("after_sequence"); raw != "" {
		value, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			writePublicError(w, r, http.StatusBadRequest, publicError{
				Class: "validation", Code: "stockqa.invalid_message_cursor",
				Message: "after_sequence must be a non-negative integer",
			})
			return
		}
		afterSequence = value
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 500 {
			writePublicError(w, r, http.StatusBadRequest, publicError{
				Class: "validation", Code: "stockqa.invalid_message_limit",
				Message: "message limit must be between 1 and 500",
			})
			return
		}
		limit = value
	}
	messages, err := h.conversations.ListMessages(r.Context(), ownerSubject, conversationID, afterSequence, limit)
	if err != nil {
		h.writeConversationError(w, r, err)
		return
	}
	response := struct {
		SchemaVersion     string               `json:"schema_version"`
		ConversationID    string               `json:"conversation_id"`
		Items             []stockQAMessageItem `json:"items"`
		NextAfterSequence *uint64              `json:"next_after_sequence,omitempty"`
	}{
		SchemaVersion: "1.0.0", ConversationID: conversationID,
		Items: make([]stockQAMessageItem, 0, len(messages)),
	}
	for _, message := range messages {
		response.Items = append(response.Items, stockQAMessageItem{
			ID: message.ID, Sequence: message.Sequence, Role: message.Role,
			Status: message.Status, Content: message.Content,
			Metadata:  append(json.RawMessage(nil), message.Metadata...),
			CreatedAt: message.CreatedAt.UTC(),
		})
	}
	if len(messages) == limit {
		next := messages[len(messages)-1].Sequence
		response.NextAfterSequence = &next
	}
	h.writeJSON(w, http.StatusOK, response)
}

// ask 接收用户问题并执行完整问股用例；浏览器不能直接写入 assistant 消息。
func (h *stockQAConversationHTTPHandler) ask(w http.ResponseWriter, r *http.Request) {
	if h.application == nil {
		h.writeInternalError(w, r)
		return
	}
	ownerSubject, ok := h.ownerSubject(r)
	if !ok {
		h.writeInternalError(w, r)
		return
	}
	conversationID := r.PathValue("conversation_id")
	if conversationID == "" || len(conversationID) > 64 {
		h.writeInvalidConversationID(w, r)
		return
	}
	if r.Body == nil {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_question_request",
			Message: "question request is invalid",
		})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input stockQAAskQuestionRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_question_request",
			Message: "question request is invalid",
		})
		return
	}
	if input.SchemaVersion != "1.0.0" {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_question_request",
			Message: "question request is invalid",
		})
		return
	}
	if err := stockqa.ValidateQuestion(stockqa.Question{Text: input.Question}); err != nil {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_question",
			Message: "question must not be empty or exceed 4000 characters",
		})
		return
	}
	turn, err := h.application.Ask(r.Context(), ownerSubject, conversationID, input.Question)
	if err != nil {
		if errors.Is(err, stockqa.ErrConversationNotFound) {
			writePublicError(w, r, http.StatusNotFound, publicError{
				Class: "not_found", Code: "stockqa.conversation_not_found",
				Message: "StockQA conversation was not found",
			})
			return
		}
		if errors.Is(err, stockqa.ErrInvalidConversation) {
			writePublicError(w, r, http.StatusBadRequest, publicError{
				Class: "validation", Code: "stockqa.invalid_conversation",
				Message: "StockQA conversation data is invalid",
			})
			return
		}
		h.writeInternalError(w, r)
		return
	}
	h.writeJSON(w, http.StatusOK, struct {
		SchemaVersion    string             `json:"schema_version"`
		ConversationID   string             `json:"conversation_id"`
		UserMessage      stockQAMessageItem `json:"user_message"`
		AssistantMessage stockQAMessageItem `json:"assistant_message"`
	}{
		SchemaVersion: "1.0.0", ConversationID: conversationID,
		UserMessage:      projectStockQAMessage(turn.UserMessage),
		AssistantMessage: projectStockQAMessage(turn.AssistantMessage),
	})
}

func projectStockQAMessage(message stockqa.Message) stockQAMessageItem {
	return stockQAMessageItem{
		ID: message.ID, Sequence: message.Sequence, Role: message.Role,
		Status: message.Status, Content: message.Content,
		Metadata:  append(json.RawMessage(nil), message.Metadata...),
		CreatedAt: message.CreatedAt.UTC(),
	}
}

// delete 删除当前 Owner 的会话；消息由数据库外键级联删除。
func (h *stockQAConversationHTTPHandler) delete(w http.ResponseWriter, r *http.Request) {
	ownerSubject, ok := h.ownerSubject(r)
	if !ok {
		h.writeInternalError(w, r)
		return
	}
	conversationID := r.PathValue("conversation_id")
	if conversationID == "" || len(conversationID) > 64 {
		h.writeInvalidConversationID(w, r)
		return
	}
	if err := h.conversations.DeleteConversation(r.Context(), ownerSubject, conversationID); err != nil {
		h.writeConversationError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeConversationError 将领域不存在/校验错误映射为公开 HTTP 错误，不泄露数据库细节。
func (h *stockQAConversationHTTPHandler) writeConversationError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, stockqa.ErrConversationNotFound) {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "stockqa.conversation_not_found",
			Message: "StockQA conversation was not found",
		})
		return
	}
	if errors.Is(err, stockqa.ErrInvalidConversation) {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "stockqa.invalid_conversation",
			Message: "StockQA conversation data is invalid",
		})
		return
	}
	h.writeInternalError(w, r)
}

func (h *stockQAConversationHTTPHandler) writeInvalidConversationID(w http.ResponseWriter, r *http.Request) {
	writePublicError(w, r, http.StatusBadRequest, publicError{
		Class: "validation", Code: "stockqa.invalid_conversation_id",
		Message: "conversation_id is invalid",
	})
}

func (h *stockQAConversationHTTPHandler) writeInternalError(w http.ResponseWriter, r *http.Request) {
	writePublicError(w, r, http.StatusInternalServerError, publicError{
		Class: "internal", Code: "server.stockqa_conversation_request_failed",
		Message: "StockQA conversation request failed",
	})
}

// writeJSON 统一关闭浏览器缓存，避免问股历史在共享设备缓存中残留。
func (h *stockQAConversationHTTPHandler) writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// projectStockQAConversation 只投影浏览器需要的字段，隐藏内部 OwnerSubject。
func projectStockQAConversation(value stockqa.Conversation) stockQAConversationItem {
	item := stockQAConversationItem{
		ID: value.ID, Title: value.Title,
		CreatedAt: value.CreatedAt.UTC(), UpdatedAt: value.UpdatedAt.UTC(),
	}
	if value.LastMessageAt != nil {
		last := value.LastMessageAt.UTC()
		item.LastMessageAt = &last
	}
	return item
}

