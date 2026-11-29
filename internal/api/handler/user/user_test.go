package user

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/kkonst40/chat-service/internal/api/handler"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/service/auth"
)

type fakeUserService struct {
	getChatUsersErr error
	addChatUsersErr error
	updateRoleErr   error
	deleteChatErr   error
}

func (s *fakeUserService) GetChatUsers(context.Context, uuid.UUID, uuid.UUID) ([]model.User, error) {
	return nil, s.getChatUsersErr
}

func (s *fakeUserService) AddChatUsers(context.Context, uuid.UUID, []string, uuid.UUID) error {
	return s.addChatUsersErr
}

func (s *fakeUserService) UpdateUserRole(context.Context, uuid.UUID, uuid.UUID, model.Role, uuid.UUID) error {
	return s.updateRoleErr
}

func (s *fakeUserService) DeleteChatUser(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return s.deleteChatErr
}

func TestHandlerSuccessStatusCodes(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000410")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000411")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000412")

	tests := []struct {
		name         string
		body         string
		call         func(*Handler, http.ResponseWriter, *http.Request)
		wantStatus   int
		wantJSONBody bool
	}{
		{
			name: "get users",
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.GetChatUsers(w, r)
			},
			wantStatus:   http.StatusOK,
			wantJSONBody: true,
		},
		{
			name: "add users",
			body: `{"userNames":["alice"]}`,
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.AddChatUsers(w, r)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "update role",
			body: `{"role":"admin"}`,
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.UpdateChatUserRole(w, r)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "delete user",
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.DeleteChatUser(w, r)
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(
				http.MethodPost,
				"/chatusers/"+chatID.String()+"/"+targetID.String(),
				strings.NewReader(tt.body),
			)
			request.SetPathValue("chatId", chatID.String())
			request.SetPathValue("userId", targetID.String())
			request = request.WithContext(auth.ContextWithUserID(request.Context(), requesterID))

			userHandler := New(&fakeUserService{}, handler.NewValidator())
			recorder := httptest.NewRecorder()
			tt.call(userHandler, recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, tt.wantStatus)
			}
			if tt.wantJSONBody && !strings.Contains(recorder.Body.String(), `"users"`) {
				t.Fatalf("response body = %q, want users field", recorder.Body.String())
			}
		})
	}
}

func TestHandlerErrorStatusCodes(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000400")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000401")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000402")

	tests := []struct {
		name       string
		body       string
		service    *fakeUserService
		call       func(*Handler, http.ResponseWriter, *http.Request)
		wantStatus int
	}{
		{
			name:    "add users validation error",
			body:    `{}`,
			service: &fakeUserService{},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.AddChatUsers(w, r)
			},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:    "add users forbidden",
			body:    `{"userNames":["user"]}`,
			service: &fakeUserService{addChatUsersErr: errs.ErrForbidden},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.AddChatUsers(w, r)
			},
			wantStatus: http.StatusForbidden,
		},
		{
			name:    "add users chat not found",
			body:    `{"userNames":["user"]}`,
			service: &fakeUserService{addChatUsersErr: errs.ErrChatNotFound},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.AddChatUsers(w, r)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:    "add users conflict",
			body:    `{"userNames":["user"]}`,
			service: &fakeUserService{addChatUsersErr: errs.ErrConflict},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.AddChatUsers(w, r)
			},
			wantStatus: http.StatusConflict,
		},
		{
			name:    "update role invalid role",
			body:    `{"role":"superadmin"}`,
			service: &fakeUserService{},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.UpdateChatUserRole(w, r)
			},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:    "update role forbidden",
			body:    `{"role":"admin"}`,
			service: &fakeUserService{updateRoleErr: errs.ErrForbidden},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.UpdateChatUserRole(w, r)
			},
			wantStatus: http.StatusForbidden,
		},
		{
			name:    "delete user not found",
			service: &fakeUserService{deleteChatErr: errs.ErrChatNotFound},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.DeleteChatUser(w, r)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:    "delete user conflict",
			service: &fakeUserService{deleteChatErr: errs.ErrConflict},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.DeleteChatUser(w, r)
			},
			wantStatus: http.StatusConflict,
		},
		{
			name:    "get users not found",
			service: &fakeUserService{getChatUsersErr: errs.ErrChatNotFound},
			call: func(h *Handler, w http.ResponseWriter, r *http.Request) {
				h.GetChatUsers(w, r)
			},
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := http.MethodPost
			if tt.body == "" {
				method = http.MethodDelete
			}
			request := httptest.NewRequest(method, "/chatusers/"+chatID.String()+"/"+targetID.String(), strings.NewReader(tt.body))
			request.SetPathValue("chatId", chatID.String())
			request.SetPathValue("userId", targetID.String())
			request = request.WithContext(auth.ContextWithUserID(request.Context(), requesterID))

			userHandler := New(tt.service, handler.NewValidator())
			recorder := httptest.NewRecorder()
			tt.call(userHandler, recorder, request)

			if recorder.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, tt.wantStatus)
			}
		})
	}
}
