package event_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/testutil"
)

func TestEventTypeContract(t *testing.T) {
	expected := map[event.EventType]string{
		event.CreateMsg:      "CREATE_MESSAGE",
		event.UpdateMsg:      "UPDATE_MESSAGE",
		event.DeleteMsg:      "DELETE_MESSAGE",
		event.CreateChat:     "CREATE_CHAT",
		event.UpdateChat:     "UPDATE_CHAT",
		event.DeleteChat:     "DELETE_CHAT",
		event.CreateChatUser: "CREATE_CHATUSER",
		event.UpdateChatUser: "UPDATE_CHATUSER",
		event.DeleteChatUser: "DELETE_CHATUSER",
	}

	for eventType, value := range expected {
		if string(eventType) != value {
			t.Fatalf("event type %q = %q, want %q", eventType, eventType, value)
		}
	}
}

func TestEventPayloadJSONContract(t *testing.T) {
	userID := testutil.UserID
	otherID := testutil.OtherUserID

	tests := []struct {
		name    string
		payload any
		want    map[string]any
	}{
		{
			name: "create message",
			payload: event.CreateMsgEvent{
				MsgID: testutil.MessageID, UserID: userID, UserName: "alice", Text: "hello",
			},
			want: map[string]any{
				"msgId": testutil.MessageID.String(), "userId": userID.String(), "userName": "alice", "text": "hello",
			},
		},
		{
			name: "create message with reply",
			payload: event.CreateMsgEvent{
				MsgID: testutil.MessageID, UserID: userID, UserName: "alice", Text: "hello",
				ReplyTo: &event.ReplyToMsgEvent{
					MsgID: testutil.MessageID, UserID: otherID, UserName: "bob", Text: "original",
				},
			},
			want: map[string]any{
				"msgId": testutil.MessageID.String(), "userId": userID.String(), "userName": "alice", "text": "hello",
				"replyTo": map[string]any{
					"msgId": testutil.MessageID.String(), "userId": otherID.String(),
					"userName": "bob", "text": "original",
				},
			},
		},
		{
			name: "create forwarded message",
			payload: event.CreateMsgEvent{
				MsgID: testutil.MessageID, UserID: userID, UserName: "alice", Text: "hello",
				ForwardedFrom: &event.ForwardedFromMsgEvent{UserID: otherID, UserName: "bob"},
			},
			want: map[string]any{
				"msgId": testutil.MessageID.String(), "userId": userID.String(), "userName": "alice", "text": "hello",
				"forwardedFrom": map[string]any{
					"userId": otherID.String(), "userName": "bob",
				},
			},
		},
		{
			name:    "update message",
			payload: event.UpdateMsgEvent{MsgID: testutil.MessageID, Text: "edited"},
			want:    map[string]any{"msgId": testutil.MessageID.String(), "text": "edited"},
		},
		{
			name:    "delete message",
			payload: event.DeleteMsgEvent{MsgID: testutil.MessageID},
			want:    map[string]any{"msgId": testutil.MessageID.String()},
		},
		{
			name: "create user",
			payload: event.CreateUserEvent{
				UserID: userID, UserName: "alice", NewUserID: otherID, NewUserName: "bob",
			},
			want: map[string]any{
				"userId": userID.String(), "userName": "alice",
				"newUserId": otherID.String(), "newUserName": "bob",
			},
		},
		{
			name: "delete user",
			payload: event.DeleteUserEvent{
				UserID: userID, UserName: "alice", DeletedUserID: otherID, DeletedUserName: "bob",
			},
			want: map[string]any{
				"userId": userID.String(), "userName": "alice",
				"deletedUserId": otherID.String(), "deletedUserName": "bob",
			},
		},
		{
			name:    "create chat",
			payload: event.CreateChatEvent{Name: "team"},
			want:    map[string]any{"name": "team"},
		},
		{
			name:    "update chat",
			payload: event.UpdateChatEvent{Name: "renamed"},
			want:    map[string]any{"name": "renamed"},
		},
		{
			name:    "delete chat",
			payload: event.DeleteChatEvent{UserID: userID, UserName: "alice"},
			want:    map[string]any{"userId": userID.String(), "userName": "alice"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.payload)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}

			var got map[string]any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("payload = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestEventWrapperJSONContract(t *testing.T) {
	chatID := testutil.ChatID
	payload := event.DeleteMsgEvent{MsgID: testutil.MessageID}
	e := testutil.NewEvent(event.DeleteMsg, chatID, payload)

	data, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if got["type"] != string(event.DeleteMsg) {
		t.Fatalf("type = %v, want %s", got["type"], event.DeleteMsg)
	}
	if got["chatId"] != chatID.String() {
		t.Fatalf("chatId = %v, want %s", got["chatId"], chatID)
	}
	payloadMap, ok := got["payload"].(map[string]any)
	if !ok {
		t.Fatalf("payload = %T, want object", got["payload"])
	}
	if payloadMap["msgId"] != testutil.MessageID.String() {
		t.Fatalf("payload.msgId = %v, want %s", payloadMap["msgId"], testutil.MessageID)
	}
}

func TestEventUnmarshalKeepsOpaquePayload(t *testing.T) {
	raw := `{"type":"UPDATE_MESSAGE","chatId":"` + testutil.ChatID.String() + `","payload":{"msgId":"` + testutil.MessageID.String() + `"}}`

	var e event.Event
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if e.Type != event.UpdateMsg || e.ChatID != testutil.ChatID {
		t.Fatalf("event = %#v", e)
	}
	if _, ok := e.Payload.(map[string]any); !ok {
		t.Fatalf("payload = %T, want map", e.Payload)
	}
}
