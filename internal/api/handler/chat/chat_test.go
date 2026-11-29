package chat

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

type fakeChatService struct {
	getChat    model.Chat
	getChatErr error

	userChats    []model.Chat
	userChatsErr error
	lastFilter   model.ChatFilter

	createdChat     model.Chat
	createErr       error
	lastName        string
	lastUsers       []string
	lastRequesterID uuid.UUID
	updateNameErr   error
	deleteChatErr   error
}

func (s *fakeChatService) GetChat(context.Context, uuid.UUID) (model.Chat, error) {
	return s.getChat, s.getChatErr
}

func (s *fakeChatService) GetUserChats(_ context.Context, _ uuid.UUID, filter model.ChatFilter) ([]model.Chat, error) {
	s.lastFilter = filter
	return s.userChats, s.userChatsErr
}

func (s *fakeChatService) CreatePersonalChat(_ context.Context, _ uuid.UUID, userName string) (model.Chat, error) {
	s.lastName = userName
	return s.createdChat, s.createErr
}

func (s *fakeChatService) CreateGroupChat(_ context.Context, name string, userNames []string, requesterID uuid.UUID) (model.Chat, error) {
	s.lastName = name
	s.lastUsers = append([]string(nil), userNames...)
	s.lastRequesterID = requesterID
	return s.createdChat, s.createErr
}

func (s *fakeChatService) UpdateChatName(context.Context, uuid.UUID, string, uuid.UUID) error {
	return s.updateNameErr
}

func (s *fakeChatService) DeleteChat(context.Context, uuid.UUID, uuid.UUID) error {
	return s.deleteChatErr
}

func newRequestWithUser(method, target, body string) *http.Request {
	request := testutil.NewJSONRequest(method, target, body)
	request = testutil.WithContext(request, auth.ContextWithUserID(request.Context(), testutil.UserID))

	return request
}

func TestGetChat(t *testing.T) {
	service := &fakeChatService{getChat: testutil.NewChat(testutil.ChatID, "team", true)}
	handler := New(service, apihandler.NewValidator())

	request := newRequestWithUser(http.MethodGet, "/chats/"+testutil.ChatID.String(), "")
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()
	handler.GetChat(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var response struct {
		ID      uuid.UUID `json:"id"`
		Name    string    `json:"name"`
		IsGroup bool      `json:"isGroup"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.ID != testutil.ChatID || response.Name != "team" || !response.IsGroup {
		t.Fatalf("response = %#v", response)
	}
}

func TestGetChat_InvalidUUID(t *testing.T) {
	handler := New(&fakeChatService{}, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodGet, "/chats/not-a-uuid", "")
	request.SetPathValue("chatId", "not-a-uuid")
	recorder := httptest.NewRecorder()

	handler.GetChat(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestGetChats_Filters(t *testing.T) {
	tests := []struct {
		query      string
		wantFilter model.ChatFilter
	}{
		{query: "", wantFilter: model.AllChats},
		{query: "?filter=personal", wantFilter: model.PersonalChats},
		{query: "?filter=group", wantFilter: model.GroupChats},
	}

	for _, tt := range tests {
		service := &fakeChatService{userChats: []model.Chat{testutil.NewChat(testutil.ChatID, "chat", false)}}
		handler := New(service, apihandler.NewValidator())
		request := newRequestWithUser(http.MethodGet, "/chats"+tt.query, "")
		recorder := httptest.NewRecorder()

		handler.GetChats(recorder, request)

		if recorder.Code != http.StatusOK {
			t.Fatalf("query %q status = %d", tt.query, recorder.Code)
		}
		if service.lastFilter != tt.wantFilter {
			t.Fatalf("query %q filter = %q, want %q", tt.query, service.lastFilter, tt.wantFilter)
		}
	}
}

func TestCreateGroupChat(t *testing.T) {
	service := &fakeChatService{createdChat: testutil.NewChat(testutil.ChatID, "team", true)}
	handler := New(service, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodPost, "/chats/group", `{"name":"team","userNames":["alice"]}`)
	recorder := httptest.NewRecorder()

	handler.CreateGroupChat(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", recorder.Code)
	}
	if location := recorder.Header().Get("Location"); location != "/chats/"+testutil.ChatID.String() {
		t.Fatalf("Location = %q", location)
	}
	if service.lastName != "team" || len(service.lastUsers) != 1 || service.lastUsers[0] != "alice" {
		t.Fatalf("service args = name=%q users=%v", service.lastName, service.lastUsers)
	}
	if service.lastRequesterID != testutil.UserID {
		t.Fatalf("requester = %s, want %s", service.lastRequesterID, testutil.UserID)
	}
}

func TestCreateGroupChat_Validation(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: `{`},
		{name: "unknown field", body: `{"name":"team","userNames":["alice"],"extra":true}`},
		{name: "missing name", body: `{"userNames":["alice"]}`},
		{name: "missing users", body: `{"name":"team"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := New(&fakeChatService{}, apihandler.NewValidator())
			request := newRequestWithUser(http.MethodPost, "/chats/group", tt.body)
			recorder := httptest.NewRecorder()

			handler.CreateGroupChat(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", recorder.Code)
			}
		})
	}
}

func TestCreatePersonalChat(t *testing.T) {
	service := &fakeChatService{createdChat: testutil.NewChat(testutil.ChatID, "", false)}
	handler := New(service, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodPost, "/chats/personal", `{"userName":"alice"}`)
	recorder := httptest.NewRecorder()

	handler.CreatePersonalChat(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", recorder.Code)
	}
	if service.lastName != "alice" {
		t.Fatalf("userName = %q, want alice", service.lastName)
	}
}

func TestCreatePersonalChat_Validation(t *testing.T) {
	handler := New(&fakeChatService{}, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodPost, "/chats/personal", `{}`)
	recorder := httptest.NewRecorder()

	handler.CreatePersonalChat(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestUpdateChatName(t *testing.T) {
	handler := New(&fakeChatService{}, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodPut, "/chats/"+testutil.ChatID.String(), `{"name":"new name"}`)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.UpdateChatName(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
}

func TestUpdateChatName_InvalidUUID(t *testing.T) {
	handler := New(&fakeChatService{}, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodPut, "/chats/bad", `{"name":"new name"}`)
	request.SetPathValue("chatId", "bad")
	recorder := httptest.NewRecorder()

	handler.UpdateChatName(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestUpdateChatName_Validation(t *testing.T) {
	handler := New(&fakeChatService{}, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodPut, "/chats/"+testutil.ChatID.String(), `{}`)
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.UpdateChatName(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestDeleteChat(t *testing.T) {
	handler := New(&fakeChatService{}, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodDelete, "/chats/"+testutil.ChatID.String(), "")
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.DeleteChat(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
}

func TestDeleteChat_InvalidUUID(t *testing.T) {
	handler := New(&fakeChatService{}, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodDelete, "/chats/bad", "")
	request.SetPathValue("chatId", "bad")
	recorder := httptest.NewRecorder()

	handler.DeleteChat(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}

func TestGetChat_ServiceError(t *testing.T) {
	handler := New(&fakeChatService{getChatErr: errs.ErrChatNotFound}, apihandler.NewValidator())
	request := newRequestWithUser(http.MethodGet, "/chats/"+testutil.ChatID.String(), "")
	request.SetPathValue("chatId", testutil.ChatID.String())
	recorder := httptest.NewRecorder()

	handler.GetChat(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}
