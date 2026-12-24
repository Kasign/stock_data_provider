package stockqa

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type questionApplicationRepositoryStub struct {
	conversation Conversation
	messages     []Message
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

type questionApplicationInterpreterStub struct {
	result QuestionInterpretation
	err    error
}

func (s questionApplicationInterpreterStub) Interpret(context.Context, string) (QuestionInterpretation, error) {
	return s.result, s.err
}

type questionApplicationGeneratorStub struct {
	repository *questionApplicationRepositoryStub
	answer     QuestionAnswer
	err        error
	cancel     context.CancelFunc
}

func (s questionApplicationGeneratorStub) Generate(context.Context, string, QuestionDataResult) (QuestionAnswer, error) {
	if s.repository != nil && len(s.repository.messages) != 1 {
		return QuestionAnswer{}, errors.New("用户消息必须先于模型调用持久化")
	}
	if s.cancel != nil {
		s.cancel()
	}
	return s.answer, s.err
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
