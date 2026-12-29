package bootstrap

// 本组测试验证问股历史 HTTP 接口只使用认证后的 Owner 身份，并能恢复服务端保存的会话与消息。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/platform/security"
	"example.com/stock-analysis-flow/internal/stockqa"
)

type stockQAHTTPTestAuthenticator struct {
	principal security.Principal
}

func (auth stockQAHTTPTestAuthenticator) Authenticate(request *http.Request) (*http.Request, *http.Cookie, error) {
	ctx, err := security.WithPrincipal(request.Context(), auth.principal)
	if err != nil {
		return nil, nil, err
	}
	return request.WithContext(ctx), nil, nil
}

type stockQAHTTPTestRepository struct {
	conversations map[string]stockqa.Conversation
	messages      map[string][]stockqa.Message
}

func newStockQAHTTPTestRepository() *stockQAHTTPTestRepository {
	return &stockQAHTTPTestRepository{
		conversations: make(map[string]stockqa.Conversation),
		messages:      make(map[string][]stockqa.Message),
	}
}

func (repository *stockQAHTTPTestRepository) CreateConversation(_ context.Context, value stockqa.Conversation) error {
	if _, exists := repository.conversations[value.ID]; exists {
		return errors.New("duplicate conversation")
	}
	repository.conversations[value.ID] = value
	return nil
}

func (repository *stockQAHTTPTestRepository) ListConversations(_ context.Context, owner string, cursor *stockqa.ConversationCursor, limit int) ([]stockqa.Conversation, error) {
	values := make([]stockqa.Conversation, 0)
	for _, value := range repository.conversations {
		if value.OwnerSubject != owner {
			continue
		}
		if cursor != nil && !(value.CreatedAt.Before(cursor.CreatedAt) ||
			(value.CreatedAt.Equal(cursor.CreatedAt) && value.ID < cursor.ID)) {
			continue
		}
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool {
		if values[i].CreatedAt.Equal(values[j].CreatedAt) {
			return values[i].ID > values[j].ID
		}
		return values[i].CreatedAt.After(values[j].CreatedAt)
	})
	if len(values) > limit {
		values = values[:limit]
	}
	return values, nil
}

func (repository *stockQAHTTPTestRepository) GetConversation(_ context.Context, owner, id string) (stockqa.Conversation, error) {
	value, exists := repository.conversations[id]
	if !exists || value.OwnerSubject != owner {
		return stockqa.Conversation{}, stockqa.ErrConversationNotFound
	}
	return value, nil
}

func (repository *stockQAHTTPTestRepository) DeleteConversation(_ context.Context, owner, id string) error {
	value, exists := repository.conversations[id]
	if !exists || value.OwnerSubject != owner {
		return stockqa.ErrConversationNotFound
	}
	delete(repository.conversations, id)
	delete(repository.messages, id)
	return nil
}

func (repository *stockQAHTTPTestRepository) AppendMessage(_ context.Context, value stockqa.Message) (stockqa.Message, error) {
	conversation, exists := repository.conversations[value.ConversationID]
	if !exists || conversation.OwnerSubject != value.OwnerSubject {
		return stockqa.Message{}, stockqa.ErrConversationNotFound
	}
	value.Sequence = uint64(len(repository.messages[value.ConversationID]) + 1)
	if value.Status == "" {
		value.Status = "complete"
	}
	if value.CreatedAt.IsZero() {
		value.CreatedAt = time.Now().UTC()
	}
	repository.messages[value.ConversationID] = append(repository.messages[value.ConversationID], value)
	return value, nil
}

func (repository *stockQAHTTPTestRepository) ListMessages(_ context.Context, owner, id string, after uint64, limit int) ([]stockqa.Message, error) {
	conversation, exists := repository.conversations[id]
	if !exists || conversation.OwnerSubject != owner {
		return nil, stockqa.ErrConversationNotFound
	}
	values := make([]stockqa.Message, 0)
	for _, message := range repository.messages[id] {
		if message.Sequence > after && len(values) < limit {
			values = append(values, message)
		}
	}
	return values, nil
}

// ListRecentMessages 模拟数据库按最新序号读取，并按对话顺序返回最近消息。
func (repository *stockQAHTTPTestRepository) ListRecentMessages(_ context.Context, owner, id string, limit int) ([]stockqa.Message, error) {
	conversation, exists := repository.conversations[id]
	if !exists || conversation.OwnerSubject != owner {
		return nil, stockqa.ErrConversationNotFound
	}
	messages := repository.messages[id]
	start := len(messages) - limit
	if start < 0 {
		start = 0
	}
	return append([]stockqa.Message(nil), messages[start:]...), nil
}

func newStockQAConversationApplicationForTest(t *testing.T, repository stockqa.ConversationRepository) *stockqa.ConversationApplication {
	t.Helper()
	application, err := stockqa.NewConversationApplication(repository)
	if err != nil {
		t.Fatal(err)
	}
	return application
}

func newStockQAConversationTestHandler(t *testing.T, repository stockqa.ConversationRepository) http.Handler {
	t.Helper()
	conversationApplication, err := stockqa.NewConversationApplication(repository)
	if err != nil {
		t.Fatal(err)
	}
	owner := &ownerSessionComposition{
		authenticator: stockQAHTTPTestAuthenticator{principal: security.Principal{
			Kind: security.IdentityOwner, AuthMethod: security.AuthMethodOwnerSession, Subject: "owner",
		}},
		cookie:                  security.SessionCookieConfig{Name: "owner_session"},
		conversationApplication: conversationApplication,
	}
	handler, err := newStockQAConversationHTTPHandler(owner)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func TestStockQAConversationHTTPCreateListAndReadMessages(t *testing.T) {
	repository := newStockQAHTTPTestRepository()
	handler := newStockQAConversationTestHandler(t, repository)

	createRequest := httptest.NewRequest(http.MethodPost, "/api/v1/stockqa/conversations",
		strings.NewReader(`{"schema_version":"1.0.0","title":"问股测试"}`))
	createRequest.Header.Set("Content-Type", "application/json")
	createResponse := httptest.NewRecorder()
	handler.ServeHTTP(createResponse, createRequest)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", createResponse.Code, createResponse.Body.String())
	}
	var created struct {
		Conversation stockQAConversationItem `json:"conversation"`
	}
	if err := json.Unmarshal(createResponse.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.Conversation.ID, "conv_") || created.Conversation.Title != "问股测试" {
		t.Fatalf("unexpected created conversation: %+v", created.Conversation)
	}
	stored := repository.conversations[created.Conversation.ID]
	if stored.OwnerSubject != "owner" {
		t.Fatalf("conversation owner = %q, want authenticated owner", stored.OwnerSubject)
	}

	message, err := repository.AppendMessage(context.Background(), stockqa.Message{
		ID: "message_1", ConversationID: created.Conversation.ID, OwnerSubject: "owner",
		Role: "user", Content: "查询贵州茅台最近的日线",
	})
	if err != nil {
		t.Fatal(err)
	}
	if message.Sequence != 1 {
		t.Fatalf("message sequence = %d, want 1", message.Sequence)
	}

	listResponse := httptest.NewRecorder()
	handler.ServeHTTP(listResponse, httptest.NewRequest(http.MethodGet, "/api/v1/stockqa/conversations", nil))
	if listResponse.Code != http.StatusOK || !strings.Contains(listResponse.Body.String(), created.Conversation.ID) {
		t.Fatalf("list status = %d, body = %s", listResponse.Code, listResponse.Body.String())
	}

	messagesResponse := httptest.NewRecorder()
	handler.ServeHTTP(messagesResponse, httptest.NewRequest(http.MethodGet,
		"/api/v1/stockqa/conversations/"+created.Conversation.ID+"/messages", nil))
	if messagesResponse.Code != http.StatusOK || !strings.Contains(messagesResponse.Body.String(), "查询贵州茅台最近的日线") {
		t.Fatalf("messages status = %d, body = %s", messagesResponse.Code, messagesResponse.Body.String())
	}
}

func TestStockQAConversationHTTPListsAllPages(t *testing.T) {
	repository := newStockQAHTTPTestRepository()
	base := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	for index := 0; index < 3; index++ {
		id := []string{"conv_page_0", "conv_page_1", "conv_page_2"}[index]
		value := stockqa.Conversation{
			ID: id, OwnerSubject: "owner", Title: "分页",
			// 三条会话使用相同创建时间，验证游标会继续按会话 ID 稳定排序。
			CreatedAt: base,
			UpdatedAt: base,
		}
		if err := repository.CreateConversation(context.Background(), value); err != nil {
			t.Fatal(err)
		}
	}
	handler := newStockQAConversationTestHandler(t, repository)
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/api/v1/stockqa/conversations?limit=2", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("first page status = %d, body = %s", first.Code, first.Body.String())
	}
	var page struct {
		Items      []stockQAConversationItem `json:"items"`
		NextCursor string                    `json:"next_cursor"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.NextCursor == "" ||
		page.Items[0].ID != "conv_page_2" || page.Items[1].ID != "conv_page_1" {
		t.Fatalf("first page order = %+v", page)
	}
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, httptest.NewRequest(http.MethodGet,
		"/api/v1/stockqa/conversations?limit=2&cursor="+page.NextCursor, nil))
	if second.Code != http.StatusOK {
		t.Fatalf("second page status = %d, body = %s", second.Code, second.Body.String())
	}
	var last struct {
		Items      []stockQAConversationItem `json:"items"`
		NextCursor string                    `json:"next_cursor"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &last); err != nil {
		t.Fatal(err)
	}
	if len(last.Items) != 1 || last.NextCursor != "" ||
		last.Items[0].ID != "conv_page_0" {
		t.Fatalf("second page = %+v", last)
	}
}

func TestStockQAConversationHTTPRejectsBearerAndHidesMissingOwnerConversation(t *testing.T) {
	repository := newStockQAHTTPTestRepository()
	handler := newStockQAConversationTestHandler(t, repository)

	bearerRequest := httptest.NewRequest(http.MethodGet, "/api/v1/stockqa/conversations", nil)
	bearerRequest.Header.Set("Authorization", "Bearer some-token")
	bearerResponse := httptest.NewRecorder()
	handler.ServeHTTP(bearerResponse, bearerRequest)
	if bearerResponse.Code != http.StatusUnauthorized {
		t.Fatalf("Bearer status = %d, want unauthorized", bearerResponse.Code)
	}

	missingResponse := httptest.NewRecorder()
	handler.ServeHTTP(missingResponse, httptest.NewRequest(http.MethodGet,
		"/api/v1/stockqa/conversations/conv_missing", nil))
	if missingResponse.Code != http.StatusNotFound {
		t.Fatalf("missing conversation status = %d, want not found", missingResponse.Code)
	}
}

func TestStockQAConversationHTTPRejectsInvalidTitleAndDeletesHistory(t *testing.T) {
	repository := newStockQAHTTPTestRepository()
	handler := newStockQAConversationTestHandler(t, repository)

	// 空请求体必须返回参数错误，不能因 MaxBytesReader 包装 nil Body 而触发 panic。
	emptyRequest := httptest.NewRequest(http.MethodPost, "/api/v1/stockqa/conversations", nil)
	emptyRequest.Header.Set("Content-Type", "application/json")
	emptyResponse := httptest.NewRecorder()
	handler.ServeHTTP(emptyResponse, emptyRequest)
	if emptyResponse.Code != http.StatusBadRequest {
		t.Fatalf("empty body status = %d, want bad request", emptyResponse.Code)
	}

	invalidRequest := httptest.NewRequest(http.MethodPost, "/api/v1/stockqa/conversations",
		strings.NewReader(`{"schema_version":"1.0.0","title":"`+strings.Repeat("中", 256)+`"}`))
	invalidRequest.Header.Set("Content-Type", "application/json")
	invalidResponse := httptest.NewRecorder()
	handler.ServeHTTP(invalidResponse, invalidRequest)
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("invalid title status = %d, want bad request", invalidResponse.Code)
	}

	conversation := stockqa.Conversation{
		ID: "conv_delete", OwnerSubject: "owner", Title: "待删除",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := repository.CreateConversation(context.Background(), conversation); err != nil {
		t.Fatal(err)
	}
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, httptest.NewRequest(http.MethodDelete,
		"/api/v1/stockqa/conversations/conv_delete", nil))
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, body = %s", deleteResponse.Code, deleteResponse.Body.String())
	}
	if _, exists := repository.conversations["conv_delete"]; exists {
		t.Fatal("conversation still exists after delete")
	}
}

func TestStockQAConversationHTTPRequiresOwnerSessionPrincipal(t *testing.T) {
	repository := newStockQAHTTPTestRepository()
	owner := &ownerSessionComposition{
		authenticator: stockQAHTTPTestAuthenticator{principal: security.Principal{
			Kind: security.IdentityService, AuthMethod: security.AuthMethodServiceBearer,
			Subject: "worker", Scopes: []string{security.ScopeResearchRead},
		}},
		cookie:                  security.SessionCookieConfig{Name: "owner_session"},
		conversationApplication: newStockQAConversationApplicationForTest(t, repository),
	}
	handler, err := newStockQAConversationHTTPHandler(owner)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/stockqa/conversations", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("service principal status = %d, want forbidden", response.Code)
	}
}

type stockQAHTTPAnswerGeneratorStub struct{}

func (stockQAHTTPAnswerGeneratorStub) Generate(context.Context, string, stockqa.QuestionDataResult) (stockqa.QuestionAnswer, error) {
	return stockqa.QuestionAnswer{Content: "这是一般知识解释。", ModelActual: "test-model"}, nil
}

func TestStockQAConversationHTTPSubmitsQuestionAndPersistsBothMessages(t *testing.T) {
	repository := newStockQAHTTPTestRepository()
	conversation := stockqa.Conversation{
		ID: "conv_ask", OwnerSubject: "owner", Title: "问股",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := repository.CreateConversation(context.Background(), conversation); err != nil {
		t.Fatal(err)
	}
	application, err := stockqa.NewQuestionApplication(
		repository,
		stockQAQuestionInterpreterStub{result: stockqa.QuestionInterpretation{
			Status: stockqa.InterpretationReady, Intent: stockqa.IntentGeneral,
		}},
		nil, nil, nil, nil, stockQAHTTPAnswerGeneratorStub{},
	)
	if err != nil {
		t.Fatal(err)
	}
	owner := &ownerSessionComposition{
		authenticator: stockQAHTTPTestAuthenticator{principal: security.Principal{
			Kind: security.IdentityOwner, AuthMethod: security.AuthMethodOwnerSession, Subject: "owner",
		}},
		cookie:                  security.SessionCookieConfig{Name: "owner_session"},
		conversationApplication: newStockQAConversationApplicationForTest(t, repository),
		questionApplication:     application,
	}
	handler, err := newStockQAConversationHTTPHandler(owner)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/stockqa/conversations/conv_ask/messages",
		strings.NewReader(`{"schema_version":"1.0.0","question":"解释市盈率"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("ask status = %d, body = %s", response.Code, response.Body.String())
	}
	if len(repository.messages["conv_ask"]) != 2 ||
		repository.messages["conv_ask"][0].Role != "user" ||
		repository.messages["conv_ask"][1].Role != "assistant" ||
		repository.messages["conv_ask"][1].Status != "complete" {
		t.Fatalf("问股提交没有持久化完整轮次: %+v", repository.messages["conv_ask"])
	}
}
