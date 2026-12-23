package stockqa

import (
	"encoding/json"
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
	value.Metadata = json.RawMessage("{")
	if err := ValidateMessage(value); err == nil {
		t.Fatal("invalid message metadata was accepted")
	}
}
