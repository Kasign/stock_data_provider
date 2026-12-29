package stockqa

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type conversationApplicationRepository struct {
	created  Conversation
	listed   []Conversation
	got      Conversation
	deleted  bool
	messages []Message
}

func (r *conversationApplicationRepository) CreateConversation(_ context.Context, value Conversation) error {
	r.created = value
	return nil
}
func (r *conversationApplicationRepository) ListConversations(_ context.Context, _ string, _ *ConversationCursor, _ int) ([]Conversation, error) {
	return r.listed, nil
}
func (r *conversationApplicationRepository) GetConversation(_ context.Context, _, _ string) (Conversation, error) {
	return r.got, nil
}
func (r *conversationApplicationRepository) DeleteConversation(_ context.Context, _, _ string) error {
	r.deleted = true
	return nil
}
func (r *conversationApplicationRepository) AppendMessage(_ context.Context, value Message) (Message, error) {
	return value, nil
}
func (r *conversationApplicationRepository) ListMessages(_ context.Context, _, _ string, _ uint64, _ int) ([]Message, error) {
	return r.messages, nil
}
func (r *conversationApplicationRepository) ListRecentMessages(_ context.Context, _, _ string, _ int) ([]Message, error) {
	return r.messages, nil
}

func TestConversationApplicationCreatesOwnedConversation(t *testing.T) {
	repository := &conversationApplicationRepository{}
	application, err := NewConversationApplication(repository)
	if err != nil {
		t.Fatal(err)
	}
	value, err := application.CreateConversation(context.Background(), " owner ", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if value.ID == "" || value.OwnerSubject != "owner" || value.Title != "新建问股" ||
		value.CreatedAt.IsZero() || !value.CreatedAt.Equal(value.UpdatedAt) {
		t.Fatalf("unexpected created conversation: %+v", value)
	}
	if repository.created != value {
		t.Fatalf("repository received %+v, want %+v", repository.created, value)
	}
}

func TestConversationApplicationRejectsInvalidRequests(t *testing.T) {
	if _, err := NewConversationApplication(nil); err == nil {
		t.Fatal("nil repository was accepted")
	}
	application, err := NewConversationApplication(&conversationApplicationRepository{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.CreateConversation(context.Background(), "owner", string(make([]byte, 0))); err != nil {
		t.Fatalf("empty title should use the default: %v", err)
	}
	if _, err := application.CreateConversation(context.Background(), "owner", strings.Repeat("股", 256)); !errors.Is(err, ErrInvalidConversation) {
		t.Fatalf("overlong title error = %v, want ErrInvalidConversation", err)
	}
	if _, err := application.ListConversations(context.Background(), "owner", nil, 102); !errors.Is(err, ErrInvalidConversation) {
		t.Fatalf("invalid page size error = %v, want ErrInvalidConversation", err)
	}
	if _, err := application.GetConversation(context.Background(), " ", "conversation"); !errors.Is(err, ErrInvalidConversation) {
		t.Fatalf("empty owner error = %v, want ErrInvalidConversation", err)
	}
	if _, err := application.ListMessages(context.Background(), "owner", "conversation", 0, 501); !errors.Is(err, ErrInvalidConversation) {
		t.Fatalf("invalid message limit error = %v, want ErrInvalidConversation", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := application.ListConversations(ctx, "owner", nil, 10); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context error = %v, want context.Canceled", err)
	}
}

func TestConversationApplicationDelegatesOwnerScopedOperations(t *testing.T) {
	repository := &conversationApplicationRepository{
		listed:   []Conversation{{ID: "conversation-1"}},
		got:      Conversation{ID: "conversation-1"}},
		messages: []Message{{ID: "message-1"}},
	}
	application, err := NewConversationApplication(repository)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cursor := &ConversationCursor{CreatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), ID: "cursor"}
	items, err := application.ListConversations(ctx, "owner", cursor, 51)
	if err != nil || len(items) != 1 {
		t.Fatalf("ListConversations = %v, %v", items, err)
	}
	got, err := application.GetConversation(ctx, "owner", "conversation-1")
	if err != nil || got.ID != "conversation-1" {
		t.Fatalf("GetConversation = %+v, %v", got, err)
	}
	messages, err := application.ListMessages(ctx, "owner", "conversation-1", 2, 100)
	if err != nil || len(messages) != 1 {
		t.Fatalf("ListMessages = %v, %v", messages, err)
	}
	if err := application.DeleteConversation(ctx, "owner", "conversation-1"); err != nil {
		t.Fatal(err)
	}
	if !repository.deleted {
		t.Fatal("DeleteConversation did not reach the Repository")
	}
}
