package message

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	apihandler "github.com/kkonst40/chat-service/internal/api/handler"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/service/auth"
	"github.com/kkonst40/chat-service/internal/testutil"
)

type fakeMessageService struct {
	messages    []model.Message
	messagesErr error
	lastChatID  uuid.UUID
	lastFrom    uuid.UUID
	lastCount   int64
	lastUserID  uuid.UUID

	createErr  error
	updateErr  error
	deleteErr  error
	forwardErr error
	lastText   string

	lastReplyToMessageID *uuid.UUID
	lastSourceMessageID  uuid.UUID
}

func (s *fakeMessageService) GetChatMessages(
	_ context.Context,
	chatID uuid.UUID,
	from uuid.UUID,
	count int64,
	requesterID uuid.UUID,
) ([]model.Message, error) {
	s.lastChatID = chatID
	s.lastFrom = from
	s.lastCount = count
	s.lastUserID = requesterID
	return s.messages, s.messagesErr
}

func (s *fakeMessageService) CreateMessage(_ context.Context, userID, _ uuid.UUID, text string, replyToMessageID *uuid.UUID) (*model.Message, error) {
	s.lastUserID = userID
	s.lastText = text
	s.lastReplyToMessageID = replyToMessageID
	return &model.Message{}, s.createErr
}

func (s *fakeMessageService) ForwardMessage(_ context.Context, requesterID, targetChatID, sourceMessageID uuid.UUID) (*model.Message, error) {
	s.lastUserID = requesterID
	s.lastChatID = targetChatID
	s.lastSourceMessageID = sourceMessageID
	return &model.Message{}, s.forwardErr
}

func (s *fakeMessageService) UpdateMessage(_ context.Context, _ uuid.UUID, text string, _ uuid.UUID) error {
	s.lastText = text
	return s.updateErr
}

func (s *fakeMessageService) DeleteMessage(context.Context, uuid.UUID, uuid.UUID) error {
	return s.deleteErr
}

func newMessageRequest(method, target, body string) *http.Request {
	request := testutil.NewJSONRequest(method, target, body)
	return testutil.WithContext(request, auth.ContextWithUserID(request.Context(), testutil.UserID))
}

func TestGetChatMessages(t *testing.T) {
	service := &fakeMessageService{messages: []model.Message{
		testutil.NewMessage(testutil.MessageID, testutil.UserID, testutil.ChatID, "hello"),
	}}
	handler := New(service, apihandler.NewValidator())
	request := newMessageRequest(
		http.MethodGet,
		"/chats/"+testutil.ChatID.String()+"/messages?count=5",
		"",
	)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.GetChatMessages(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if service.lastChatID != testutil.ChatID || service.lastCount != 5 || service.lastUserID != testutil.UserID {
		t.Fatalf("service args = chat=%s count=%d user=%s", service.lastChatID, service.lastCount, service.lastUserID)
	}

	var response struct {
		Messages []struct {
			ID   uuid.UUID `json:"id"`
			Text string    `json:"text"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Messages) != 1 || response.Messages[0].Text != "hello" {
		t.Fatalf("response = %#v", response)
	}
}

func TestGetChatMessages_InvalidUUID(t *testing.T) {
	handler := New(&fakeMessageService{}, apihandler.NewValidator())
	request := newMessageRequest(http.MethodGet, "/chats/bad/messages", "")
	request.SetPathValue("chatId", "bad")
	recorder := httptest.NewRecorder()

	handler.GetChatMessages(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestGetChatMessages_FromAndDefaultCount(t *testing.T) {
	service := &fakeMessageService{}
	handler := New(service, apihandler.NewValidator())
	request := newMessageRequest(
		http.MethodGet,
		"/chats/"+testutil.ChatID.String()+"/messages?from="+testutil.MessageID.String(),
		"",
	)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.GetChatMessages(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if service.lastFrom != testutil.MessageID {
		t.Fatalf("from = %s, want %s", service.lastFrom, testutil.MessageID)
	}
	if service.lastCount != defaultCount {
		t.Fatalf("count = %d, want %d", service.lastCount, defaultCount)
	}
}

func TestGetChatMessages_ServiceError(t *testing.T) {
	handler := New(&fakeMessageService{messagesErr: errs.ErrChatNotFound}, apihandler.NewValidator())
	request := newMessageRequest(http.MethodGet, "/chats/"+testutil.ChatID.String()+"/messages", "")
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.GetChatMessages(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestCreateMessage(t *testing.T) {
	service := &fakeMessageService{}
	handler := New(service, apihandler.NewValidator())
	request := newMessageRequest(http.MethodPost, "/chats/"+testutil.ChatID.String()+"/messages", `{"text":"hello"}`)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.CreateMessage(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if service.lastText != "hello" || service.lastUserID != testutil.UserID {
		t.Fatalf("service args = text=%q user=%s", service.lastText, service.lastUserID)
	}
}

func TestGetChatMessages_ReplyTo(t *testing.T) {
	message := testutil.NewMessage(testutil.MessageID, testutil.UserID, testutil.ChatID, "reply")
	message.ReplyTo = &model.MessagePreview{
		ID:       testutil.MessageID,
		UserID:   testutil.OtherUserID,
		UserName: "bob",
		Text:     "original",
	}
	service := &fakeMessageService{messages: []model.Message{message}}
	handler := New(service, apihandler.NewValidator())
	request := newMessageRequest(http.MethodGet, "/chats/"+testutil.ChatID.String()+"/messages", "")
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.GetChatMessages(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var response struct {
		Messages []struct {
			ReplyTo *struct {
				ID       uuid.UUID `json:"id"`
				UserID   uuid.UUID `json:"userId"`
				UserName string    `json:"userName"`
				Text     string    `json:"text"`
			} `json:"replyTo"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Messages) != 1 || response.Messages[0].ReplyTo == nil {
		t.Fatalf("response = %#v", response)
	}
	if response.Messages[0].ReplyTo.UserID != testutil.OtherUserID ||
		response.Messages[0].ReplyTo.UserName != "bob" ||
		response.Messages[0].ReplyTo.Text != "original" {
		t.Fatalf("replyTo = %+v", response.Messages[0].ReplyTo)
	}
}

func TestCreateMessageWithReply(t *testing.T) {
	service := &fakeMessageService{}
	handler := New(service, apihandler.NewValidator())
	body := `{"text":"hello","replyToMessageId":"` + testutil.MessageID.String() + `"}`
	request := newMessageRequest(http.MethodPost, "/chats/"+testutil.ChatID.String()+"/messages", body)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.CreateMessage(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if service.lastReplyToMessageID == nil || *service.lastReplyToMessageID != testutil.MessageID {
		t.Fatalf("replyToMessageId = %v, want %v", service.lastReplyToMessageID, testutil.MessageID)
	}
}

func TestCreateMessage_Validation(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: `{`},
		{name: "unknown field", body: `{"text":"hello","extra":1}`},
		{name: "missing text", body: `{}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := New(&fakeMessageService{}, apihandler.NewValidator())
			request := newMessageRequest(http.MethodPost, "/chats/"+testutil.ChatID.String()+"/messages", tt.body)
			request.SetPathValue("chatId", testutil.ChatID.String())
			recorder := httptest.NewRecorder()

			handler.CreateMessage(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", recorder.Code)
			}
		})
	}
}

func TestCreateMessage_InvalidUUID(t *testing.T) {
	handler := New(&fakeMessageService{}, apihandler.NewValidator())
	request := newMessageRequest(http.MethodPost, "/chats/bad/messages", `{"text":"hello"}`)
	request.SetPathValue("chatId", "bad")
	recorder := httptest.NewRecorder()

	handler.CreateMessage(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestCreateMessage_ServiceError(t *testing.T) {
	handler := New(&fakeMessageService{createErr: errs.ErrForbidden}, apihandler.NewValidator())
	request := newMessageRequest(http.MethodPost, "/chats/"+testutil.ChatID.String()+"/messages", `{"text":"hello"}`)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.CreateMessage(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
}

func TestGetChatMessages_ForwardedFrom(t *testing.T) {
	message := testutil.NewMessage(testutil.MessageID, testutil.UserID, testutil.ChatID, "forwarded")
	message.ForwardedFrom = &model.ForwardedFrom{UserID: testutil.OtherUserID, UserName: "bob"}
	service := &fakeMessageService{messages: []model.Message{message}}
	handler := New(service, apihandler.NewValidator())
	request := newMessageRequest(http.MethodGet, "/chats/"+testutil.ChatID.String()+"/messages", "")
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.GetChatMessages(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var response struct {
		Messages []struct {
			ForwardedFrom *struct {
				UserID   uuid.UUID `json:"userId"`
				UserName string    `json:"userName"`
			} `json:"forwardedFrom"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Messages) != 1 || response.Messages[0].ForwardedFrom == nil {
		t.Fatalf("response = %#v", response)
	}
	if response.Messages[0].ForwardedFrom.UserID != testutil.OtherUserID ||
		response.Messages[0].ForwardedFrom.UserName != "bob" {
		t.Fatalf("forwardedFrom = %+v", response.Messages[0].ForwardedFrom)
	}
}

func TestForwardMessage(t *testing.T) {
	service := &fakeMessageService{}
	handler := New(service, apihandler.NewValidator())
	body := `{"messageId":"` + testutil.MessageID.String() + `"}`
	request := newMessageRequest(http.MethodPost, "/chats/"+testutil.ChatID.String()+"/messages/forward", body)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.ForwardMessage(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if service.lastUserID != testutil.UserID ||
		service.lastChatID != testutil.ChatID ||
		service.lastSourceMessageID != testutil.MessageID {
		t.Fatalf(
			"service args = user=%s chat=%s source=%s",
			service.lastUserID,
			service.lastChatID,
			service.lastSourceMessageID,
		)
	}
}

func TestForwardMessage_Validation(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: `{`},
		{name: "missing message ID", body: `{}`},
		{name: "unknown field", body: `{"messageId":"` + testutil.MessageID.String() + `","extra":1}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := New(&fakeMessageService{}, apihandler.NewValidator())
			request := newMessageRequest(http.MethodPost, "/chats/"+testutil.ChatID.String()+"/messages/forward", tt.body)
			request.SetPathValue("chatId", testutil.ChatID.String())
			recorder := httptest.NewRecorder()

			handler.ForwardMessage(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", recorder.Code)
			}
		})
	}
}

func TestForwardMessage_ServiceError(t *testing.T) {
	handler := New(&fakeMessageService{forwardErr: errs.ErrMsgNotFound}, apihandler.NewValidator())
	body := `{"messageId":"` + testutil.MessageID.String() + `"}`
	request := newMessageRequest(http.MethodPost, "/chats/"+testutil.ChatID.String()+"/messages/forward", body)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.ForwardMessage(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestUpdateMessage(t *testing.T) {
	service := &fakeMessageService{}
	handler := New(service, apihandler.NewValidator())
	request := newMessageRequest(http.MethodPut, "/messages/"+testutil.MessageID.String(), `{"text":"edited"}`)
	request.SetPathValue("msgId", testutil.MessageID.String())
	recorder := httptest.NewRecorder()

	handler.UpdateMessage(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if service.lastText != "edited" {
		t.Fatalf("text = %q, want edited", service.lastText)
	}
}

func TestUpdateMessage_InvalidUUID(t *testing.T) {
	handler := New(&fakeMessageService{}, apihandler.NewValidator())
	request := newMessageRequest(http.MethodPut, "/messages/bad", `{"text":"edited"}`)
	request.SetPathValue("msgId", "bad")
	recorder := httptest.NewRecorder()

	handler.UpdateMessage(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestDeleteMessage(t *testing.T) {
	handler := New(&fakeMessageService{}, apihandler.NewValidator())
	request := newMessageRequest(http.MethodDelete, "/messages/"+testutil.MessageID.String(), "")
	request.SetPathValue("msgId", testutil.MessageID.String())
	recorder := httptest.NewRecorder()

	handler.DeleteMessage(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
}

func TestDeleteMessage_InvalidUUID(t *testing.T) {
	handler := New(&fakeMessageService{}, apihandler.NewValidator())
	request := newMessageRequest(http.MethodDelete, "/messages/bad", "")
	request.SetPathValue("msgId", "bad")
	recorder := httptest.NewRecorder()

	handler.DeleteMessage(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}
