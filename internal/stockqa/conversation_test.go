package stockqa

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestValidateMessageRequiresValidRoleAndJSONMetadata(t *testing.T) {
	now := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	value := Message{
		ID: "message-1", ConversationID: "conversation-1", OwnerSubject: "owner",
		Role: "user", Content: "浦发银行今天怎么样？", Metadata: json.RawMessage("{}"),
	}
	if err := ValidateMessage(value); err != nil {
		t.Fatalf("valid message rejected: %v", err)
	}
	value.CreatedAt = now
	value.Role = "system"
	if err := ValidateMessage(value); err == nil {
		t.Fatal("unsupported message role was accepted")
	}
	value.Role = "assistant"
	value.Status = "failed"
	if err := ValidateMessage(value); err != nil {
		t.Fatalf("failed assistant message was rejected: %v", err)
	}
	value.Role = "user"
	if err := ValidateMessage(value); err == nil {
		t.Fatal("failed user message was accepted")
	}
	value.Role = "assistant"
	value.Metadata = json.RawMessage("{")
	if err := ValidateMessage(value); err == nil {
		t.Fatal("invalid message metadata was accepted")
	}
}

func TestValidateConversationCountsChineseTitleByCharacters(t *testing.T) {
	now := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	value := Conversation{
		ID: "conversation-1", OwnerSubject: "owner",
		Title: strings.Repeat("股", 255), CreatedAt: now, UpdatedAt: now,
	}
	if err := ValidateConversation(value); err != nil {
		t.Fatalf("255-character Chinese title was rejected: %v", err)
	}
	value.Title = strings.Repeat("股", 256)
	if err := ValidateConversation(value); err == nil {
		t.Fatal("256-character title exceeded the database column limit but was accepted")
	}
}
