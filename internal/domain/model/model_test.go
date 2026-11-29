package model_test

import (
	"testing"

	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/testutil"
)

func TestUserPriority(t *testing.T) {
	tests := []struct {
		role model.Role
		want int
	}{
		{role: model.Common, want: 0},
		{role: model.Admin, want: 1},
		{role: model.Owner, want: 2},
		{role: model.Role("unknown"), want: 0},
	}

	for _, tt := range tests {
		if got := model.UserPriority[tt.role]; got != tt.want {
			t.Fatalf("priority(%q) = %d, want %d", tt.role, got, tt.want)
		}
	}
}

func TestRoleConstants(t *testing.T) {
	if model.Common != "common" || model.Admin != "admin" || model.Owner != "owner" {
		t.Fatalf("unexpected role constants: %q %q %q", model.Common, model.Admin, model.Owner)
	}
}

func TestChatFilterConstants(t *testing.T) {
	if model.AllChats != "all" || model.PersonalChats != "personal" || model.GroupChats != "group" {
		t.Fatalf("unexpected filter constants: %q %q %q", model.AllChats, model.PersonalChats, model.GroupChats)
	}
}

func TestFixtures(t *testing.T) {
	user := testutil.NewUser(testutil.UserID, testutil.ChatID, model.Admin)
	if user.ID != testutil.UserID || user.ChatID != testutil.ChatID || user.Role != model.Admin {
		t.Fatalf("user fixture = %#v", user)
	}

	chat := testutil.NewChat(testutil.ChatID, "team", true)
	if chat.ID != testutil.ChatID || chat.Name != "team" || !chat.IsGroup || chat.LastMessageAt.IsZero() {
		t.Fatalf("chat fixture = %#v", chat)
	}

	message := testutil.NewMessage(testutil.MessageID, testutil.UserID, testutil.ChatID, "hello")
	if message.ID != testutil.MessageID || message.UserID != testutil.UserID ||
		message.ChatID != testutil.ChatID || message.Text != "hello" || message.CreatedAt.IsZero() {
		t.Fatalf("message fixture = %#v", message)
	}
}
