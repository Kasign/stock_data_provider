package stockqa

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type questionApplicationRepositoryStub struct {
	conversation Conversation
	messages     []Message
	events       []string
}

func (r *questionApplicationRepositoryStub) CreateConversation(context.Context, Conversation) error {
	return nil
}
func (r *questionApplicationRepositoryStub) ListConversations(context.Context, string, *ConversationCursor, int) ([]Conversation, error) {
	return nil, nil
}
func (r *questionApplicationRepositoryStub) GetConversation(_ context.Context, owner, id string) (Conversation, error) {
	if owner != r.conversation.OwnerSubject || id != r.conversation.ID {
		return Conversation{}, ErrConversationNotFound
	}
	return r.conversation, nil
}
func (r *questionApplicationRepositoryStub) DeleteConversation(context.Context, string, string) error {
	return nil
}
func (r *questionApplicationRepositoryStub) AppendMessage(ctx context.Context, message Message) (Message, error) {
	r.events = append(r.events, "append_message")
	if err := ctx.Err(); err != nil {
		return Message{}, err
	}
	message.Sequence = uint64(len(r.messages) + 1)
	if message.Status == "" {
		message.Status = "complete"
	}
	r.messages = append(r.messages, message)
	return message, nil
}
func (r *questionApplicationRepositoryStub) ListMessages(context.Context, string, string, uint64, int) ([]Message, error) {
	return append([]Message(nil), r.messages...), nil
}
func (r *questionApplicationRepositoryStub) ListRecentMessages(_ context.Context, owner, conversationID string, limit int) ([]Message, error) {
	r.events = append(r.events, "list_recent_messages")
	if owner != r.conversation.OwnerSubject || conversationID != r.conversation.ID {
		return nil, ErrConversationNotFound
	}
	start := len(r.messages) - limit
	if start < 0 {
		start = 0
	}
	return append([]Message(nil), r.messages[start:]...), nil
}

type questionApplicationInterpreterStub struct {
	result QuestionInterpretation
	err    error
	input  *string
}

func (s questionApplicationInterpreterStub) Interpret(_ context.Context, input string) (QuestionInterpretation, error) {
	if s.input != nil {
		*s.input = input
	}
	return s.result, s.err
}

type questionApplicationGeneratorStub struct {
	repository *questionApplicationRepositoryStub
	answer     QuestionAnswer
	err        error
	cancel     context.CancelFunc
	question   *string
}

func (s questionApplicationGeneratorStub) Generate(_ context.Context, question string, _ QuestionDataResult) (QuestionAnswer, error) {
	if s.question != nil {
		*s.question = question
	}
	if s.repository != nil && (len(s.repository.messages) == 0 || s.repository.messages[len(s.repository.messages)-1].Role != "user") {
		return QuestionAnswer{}, errors.New("用户消息必须先于模型调用持久化")
	}
	if s.cancel != nil {
		s.cancel()
	}
	return s.answer, s.err
}

func TestQuestionApplicationCarriesRecentConversationContext(t *testing.T) {
	now := time.Now().UTC()
	repository := &questionApplicationRepositoryStub{
		conversation: Conversation{
			ID: "conv_test", OwnerSubject: "owner", Title: "问股",
			CreatedAt: now, UpdatedAt: now,
		},
		messages: []Message{
			{ID: "old-user", ConversationID: "conv_test", OwnerSubject: "owner", Role: "user", Status: "complete", Content: "分析贵州茅台最近的走势"},
			{ID: "old-assistant", ConversationID: "conv_test", OwnerSubject: "owner", Role: "assistant", Status: "complete", Content: "上一轮讨论了贵州茅台的日线趋势。"},
		},
	}
	var interpreterInput, generatorInput string
	application, err := NewQuestionApplication(
		repository,
		questionApplicationInterpreterStub{
			result: QuestionInterpretation{Status: InterpretationReady, Intent: IntentGeneral},
			input:  &interpreterInput,
		},
		nil, nil, nil, nil,
		questionApplicationGeneratorStub{
			repository: repository, question: &generatorInput,
			answer: QuestionAnswer{Content: "继续分析。"},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = application.Ask(context.Background(), "owner", "conv_test", "那它的估值呢？")
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{interpreterInput, generatorInput} {
		if !strings.Contains(input, "上一轮讨论了贵州茅台的日线趋势。") ||
			!strings.Contains(input, "当前问题：那它的估值呢？") {
			t.Fatalf("追问没有携带最近对话上下文: %q", input)
		}
	}
	if strings.Contains(generatorInput, "evidence_summary") || strings.Contains(generatorInput, "failure_detail") {
		t.Fatalf("旧轮次元数据不应混入当前问题文本: %q", generatorInput)
	}
	if len(repository.events) < 2 || repository.events[0] != "list_recent_messages" ||
		repository.events[1] != "append_message" {
		t.Fatalf("必须先读取本轮开始前的历史快照，再保存当前问题，实际顺序: %v", repository.events)
	}
}

func TestBuildQuestionWithRecentContextSkipsFailedAndIncompleteTurns(t *testing.T) {
	question := buildQuestionWithRecentContext("继续分析", []Message{
		{ID: "valid-user", Role: "user", Status: "complete", Content: "分析贵州茅台"},
		{ID: "valid-assistant", Role: "assistant", Status: "complete", Content: "上一轮讨论了贵州茅台的日线趋势。"},
		{ID: "failed-user", Role: "user", Status: "complete", Content: "分析宁德时代的最新行情"},
		{ID: "failed-assistant", Role: "assistant", Status: "failed", Content: "读取数据失败，请稍后重试。"},
		{ID: "pending-user", Role: "user", Status: "complete", Content: "再分析一下比亚迪"},
	}, "")
	if !strings.Contains(question, "分析贵州茅台") || !strings.Contains(question, "上一轮讨论了贵州茅台") {
		t.Fatalf("成功完成的历史问答没有保留: %q", question)
	}
	if strings.Contains(question, "宁德时代") || strings.Contains(question, "读取数据失败") ||
		strings.Contains(question, "比亚迪") {
		t.Fatalf("失败或未完成轮次不应进入后续追问上下文: %q", question)
	}
}

func TestBuildQuestionWithRecentContextSkipsAmbiguousConcurrentTurns(t *testing.T) {
	question := buildQuestionWithRecentContext("继续分析", []Message{
		{ID: "user-a", Role: "user", Status: "complete", Content: "分析贵州茅台"},
		{ID: "user-b", Role: "user", Status: "complete", Content: "分析宁德时代"},
		{ID: "assistant-a", Role: "assistant", Status: "complete", Content: "贵州茅台的回答"},
		{ID: "user-c", Role: "user", Status: "complete", Content: "分析比亚迪"},
		{ID: "assistant-b", Role: "assistant", Status: "complete", Content: "宁德时代的回答"},
	}, "")
	if strings.Contains(question, "贵州茅台") || strings.Contains(question, "宁德时代") || strings.Contains(question, "比亚迪") {
		t.Fatalf("并发交错后无法确认归属的历史轮次不应进入上下文: %q", question)
	}
}

func TestQuestionApplicationPersistsUserAndAssistantMessages(t *testing.T) {
	repository := &questionApplicationRepositoryStub{conversation: Conversation{
		ID: "conv_test", OwnerSubject: "owner", Title: "问股",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}}
	application, err := NewQuestionApplication(
		repository,
		questionApplicationInterpreterStub{result: QuestionInterpretation{
			Status: InterpretationReady, Intent: IntentGeneral,
		}},
		nil, nil, nil, nil,
		questionApplicationGeneratorStub{repository: repository, answer: QuestionAnswer{
			Content: "这是一般知识解释。", ModelActual: "runtime-model",
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := application.Ask(context.Background(), "owner", "conv_test", "解释市盈率")
	if err != nil {
		t.Fatal(err)
	}
	if len(repository.messages) != 2 ||
		turn.UserMessage.Role != "user" || turn.AssistantMessage.Role != "assistant" ||
		turn.UserMessage.Sequence != 1 || turn.AssistantMessage.Sequence != 2 ||
		turn.AssistantMessage.Status != "complete" {
		t.Fatalf("问股消息没有按顺序持久化: %+v", repository.messages)
	}
	if !strings.Contains(string(turn.AssistantMessage.Metadata), "evidence_summary") ||
		!strings.Contains(string(turn.AssistantMessage.Metadata), "general") {
		t.Fatalf("助手消息没有保存一般知识证据摘要: %s", turn.AssistantMessage.Metadata)
	}
}

func TestQuestionApplicationPersistsFailedAssistantMessageAfterRequestCancellation(t *testing.T) {
	repository := &questionApplicationRepositoryStub{conversation: Conversation{
		ID: "conv_test", OwnerSubject: "owner", Title: "问股",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}}
	ctx, cancel := context.WithCancel(context.Background())
	application, err := NewQuestionApplication(
		repository,
		questionApplicationInterpreterStub{result: QuestionInterpretation{
			Status: InterpretationReady, Intent: IntentGeneral,
		}},
		nil, nil, nil, nil,
		questionApplicationGeneratorStub{
			repository: repository, err: errors.New("request cancelled"), cancel: cancel,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := application.Ask(ctx, "owner", "conv_test", "解释市盈率")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("测试未触发请求取消")
	}
	if len(repository.messages) != 2 || turn.AssistantMessage.Role != "assistant" ||
		turn.AssistantMessage.Status != "failed" {
		t.Fatalf("请求取消后没有保存 failed 助手消息: %+v", repository.messages)
	}
}

func TestQuestionApplicationPersistsFailedAssistantMessage(t *testing.T) {
	repository := &questionApplicationRepositoryStub{conversation: Conversation{
		ID: "conv_test", OwnerSubject: "owner", Title: "问股",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}}
	application, err := NewQuestionApplication(
		repository,
		questionApplicationInterpreterStub{result: QuestionInterpretation{
			Status: InterpretationReady, Intent: IntentGeneral,
		}},
		nil, nil, nil, nil,
		questionApplicationGeneratorStub{repository: repository, err: errors.New("gateway timeout")},
	)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := application.Ask(context.Background(), "owner", "conv_test", "解释市盈率")
	if err != nil {
		t.Fatal(err)
	}
	if len(repository.messages) != 2 || turn.AssistantMessage.Role != "assistant" ||
		turn.AssistantMessage.Status != "failed" {
		t.Fatalf("模型失败后没有保存 failed 助手消息: %+v", repository.messages)
	}
	if string(turn.AssistantMessage.Metadata) == "" {
		t.Fatal("失败助手消息缺少结构化阶段元数据")
	}
}

func TestQuestionApplicationPersistsSanitizedFailureDetail(t *testing.T) {
	repository := &questionApplicationRepositoryStub{conversation: Conversation{
		ID: "conv_test", OwnerSubject: "owner", Title: "问股",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}}
	application, err := NewQuestionApplication(
		repository,
		questionApplicationInterpreterStub{result: QuestionInterpretation{
			Status: InterpretationReady, Intent: IntentGeneral,
		}},
		nil, nil, nil, nil,
		questionApplicationGeneratorStub{
			repository: repository,
			err:        errors.New("Authorization: Bearer top-secret Authorization: Basic basic-secret api_key=super-secret {\"authorization\":\"Bearer json-secret\"} gateway timeout"),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := application.Ask(context.Background(), "owner", "conv_test", "解释市盈率")
	if err != nil {
		t.Fatal(err)
	}
	var metadata map[string]any
	if err := json.Unmarshal(turn.AssistantMessage.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	detail, ok := metadata["failure_detail"].(string)
	if !ok || !strings.Contains(detail, "gateway timeout") {
		t.Fatalf("失败消息没有保存可诊断原因: %s", turn.AssistantMessage.Metadata)
	}
	if strings.Contains(detail, "top-secret") || strings.Contains(detail, "basic-secret") || strings.Contains(detail, "super-secret") || strings.Contains(detail, "json-secret") ||
		!strings.Contains(detail, "[REDACTED]") {
		t.Fatalf("失败诊断信息没有正确脱敏: %q", detail)
	}
	if metadata["failure_phase"] != "answer_generation" {
		t.Fatalf("失败阶段不正确: %v", metadata["failure_phase"])
	}
}

func TestSanitizeQuestionFailureDetailLimitsLength(t *testing.T) {
	detail := sanitizeQuestionFailureDetail(errors.New(strings.Repeat("诊断", 300)))
	if len([]rune(detail)) > 257 {
		t.Fatalf("失败诊断信息超过长度限制: %d", len([]rune(detail)))
	}
}
