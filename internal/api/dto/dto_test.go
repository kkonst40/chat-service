package dto_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kkonst40/chat-service/internal/api/dto"
	"github.com/kkonst40/chat-service/internal/api/handler"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/testutil"
)

func TestChatResponseJSONTags(t *testing.T) {
	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	data, err := json.Marshal(dto.GetChatResponse{
		ID:            testutil.ChatID,
		Name:          "team",
		IsGroup:       true,
		LastMessageAt: createdAt,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"id", "name", "isGroup", "lastMessageAt"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("missing JSON field %q: %s", key, data)
		}
	}
}

func TestChatsResponseEmptySliceIsArray(t *testing.T) {
	data, err := json.Marshal(dto.GetChatsResponse{Chats: []dto.GetChatResponse{}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(data) != `{"chats":[]}` {
		t.Fatalf("JSON = %s, want empty chats array", data)
	}
}

func TestMessageResponseJSONTags(t *testing.T) {
	data, err := json.Marshal(dto.GetMessageResponse{
		ID:        testutil.MessageID,
		UserID:    testutil.UserID,
		UserName:  "alice",
		ChatID:    testutil.ChatID,
		Text:      "hello",
		CreatedAt: testutil.FixtureTime,
		ReplyTo: &dto.ReplyToMessageResponse{
			ID:       testutil.MessageID,
			UserID:   testutil.OtherUserID,
			UserName: "bob",
			Text:     "original",
		},
		ForwardedFrom: &dto.ForwardedFromResponse{
			UserID:   testutil.OtherUserID,
			UserName: "bob",
		},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"id", "userId", "userName", "chatId", "text", "createdAt", "replyTo", "forwardedFrom"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("missing JSON field %q: %s", key, data)
		}
	}
}

func TestCreateMessageRequestReplyTo(t *testing.T) {
	raw := `{"text":"hello","replyToMessageId":"` + testutil.MessageID.String() + `"}`

	var req dto.CreateMessageRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if req.ReplyToMessageID == nil || *req.ReplyToMessageID != testutil.MessageID {
		t.Fatalf("replyToMessageId = %v, want %v", req.ReplyToMessageID, testutil.MessageID)
	}
}

func TestForwardMessageRequest(t *testing.T) {
	raw := `{"messageId":"` + testutil.MessageID.String() + `"}`

	var req dto.ForwardMessageRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if req.MessageID == nil || *req.MessageID != testutil.MessageID {
		t.Fatalf("messageId = %v, want %v", req.MessageID, testutil.MessageID)
	}
}

func TestRequestValidation(t *testing.T) {
	validate := handler.NewValidator()

	tests := []struct {
		name    string
		value   any
		wantErr bool
	}{
		{
			name:  "valid group chat",
			value: dto.CreateGroupChatRequest{Name: "team", UserNames: []string{"alice"}},
		},
		{
			name:    "group chat without name",
			value:   dto.CreateGroupChatRequest{UserNames: []string{"alice"}},
			wantErr: true,
		},
		{
			name:    "group chat without users",
			value:   dto.CreateGroupChatRequest{Name: "team"},
			wantErr: true,
		},
		{
			name:  "valid personal chat",
			value: dto.CreatePersonalChatRequest{UserName: "alice"},
		},
		{
			name:    "personal chat without user",
			value:   dto.CreatePersonalChatRequest{},
			wantErr: true,
		},
		{
			name:  "valid message",
			value: dto.CreateMessageRequest{Text: "hello"},
		},
		{
			name:    "empty message",
			value:   dto.CreateMessageRequest{},
			wantErr: true,
		},
		{
			name:  "valid role",
			value: dto.UpdateChatUserRoleRequest{Role: model.Admin},
		},
		{
			name:    "empty role",
			value:   dto.UpdateChatUserRoleRequest{},
			wantErr: true,
		},
		{
			name:  "valid add users",
			value: dto.AddChatUsersRequest{UserNames: []string{"alice"}},
		},
		{
			name:    "add users without names",
			value:   dto.AddChatUsersRequest{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validate.Struct(tt.value)
			if tt.wantErr && err == nil {
				t.Fatal("expected validation error")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

func TestUserResponseJSONTags(t *testing.T) {
	data, err := json.Marshal(dto.GetUserResponse{
		ID:     testutil.UserID,
		ChatID: testutil.ChatID,
		Role:   string(model.Owner),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got["role"] != "owner" {
		t.Fatalf("role = %v, want owner", got["role"])
	}
	if got["chatId"] != testutil.ChatID.String() {
		t.Fatalf("chatId = %v, want %s", got["chatId"], testutil.ChatID)
	}
}
