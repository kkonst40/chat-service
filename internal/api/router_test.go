package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	apihandler "github.com/kkonst40/chat-service/internal/api/handler"
	chathandler "github.com/kkonst40/chat-service/internal/api/handler/chat"
	messagehandler "github.com/kkonst40/chat-service/internal/api/handler/message"
	userhandler "github.com/kkonst40/chat-service/internal/api/handler/user"
	wshandler "github.com/kkonst40/chat-service/internal/api/handler/ws"
	"github.com/kkonst40/chat-service/internal/api/limit/conntracker"
	"github.com/kkonst40/chat-service/internal/api/limit/ratelimiter"
	"github.com/kkonst40/chat-service/internal/config"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/hub"
	"github.com/kkonst40/chat-service/internal/service/auth"
	"github.com/kkonst40/chat-service/internal/testutil"
)

type routerChatService struct{}

func (routerChatService) GetChat(context.Context, uuid.UUID) (model.Chat, error) {
	return testutil.NewChat(testutil.ChatID, "chat", true), nil
}

func (routerChatService) GetUserChats(context.Context, uuid.UUID, model.ChatFilter) ([]model.Chat, error) {
	return []model.Chat{}, nil
}

func (routerChatService) CreatePersonalChat(context.Context, uuid.UUID, string) (model.Chat, error) {
	return testutil.NewChat(testutil.ChatID, "", false), nil
}

func (routerChatService) CreateGroupChat(context.Context, string, []string, uuid.UUID) (model.Chat, error) {
	return testutil.NewChat(testutil.ChatID, "team", true), nil
}

func (routerChatService) UpdateChatName(context.Context, uuid.UUID, string, uuid.UUID) error {
	return nil
}

func (routerChatService) DeleteChat(context.Context, uuid.UUID, uuid.UUID) error {
	return nil
}

type routerMessageService struct{}

func (routerMessageService) GetChatMessages(context.Context, uuid.UUID, uuid.UUID, int64, uuid.UUID) ([]model.Message, error) {
	return []model.Message{}, nil
}

func (routerMessageService) CreateMessage(context.Context, uuid.UUID, uuid.UUID, string, *uuid.UUID) (*model.Message, error) {
	return &model.Message{ID: testutil.MessageID}, nil
}

func (routerMessageService) ForwardMessage(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (*model.Message, error) {
	return &model.Message{ID: testutil.MessageID}, nil
}

func (routerMessageService) UpdateMessage(context.Context, uuid.UUID, string, uuid.UUID) error {
	return nil
}

func (routerMessageService) DeleteMessage(context.Context, uuid.UUID, uuid.UUID) error {
	return nil
}

type routerUserService struct{}

func (routerUserService) GetChatUsers(context.Context, uuid.UUID, uuid.UUID) ([]model.User, error) {
	return []model.User{}, nil
}

func (routerUserService) AddChatUsers(context.Context, uuid.UUID, []string, uuid.UUID) error {
	return nil
}

func (routerUserService) UpdateUserRole(context.Context, uuid.UUID, uuid.UUID, model.Role, uuid.UUID) error {
	return nil
}

func (routerUserService) DeleteChatUser(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}

const (
	routerSecret   = "router-secret"
	routerIssuer   = "router-issuer"
	routerAudience = "router-audience"
	routerCookie   = "session"
)

func newTestRouter(t *testing.T) (http.Handler, string) {
	t.Helper()

	cfg := &config.Config{
		RequestTimeoutSeconds: 5,
		JWT: config.JWTConfig{
			SecretKey:  routerSecret,
			Issuer:     routerIssuer,
			Audience:   routerAudience,
			CookieName: routerCookie,
		},
		RateLimiter: config.RateLimiterConfig{
			Limit:                  1000,
			MaxBurst:               1000,
			CleanupIntervalSeconds: 3600,
			IPIdleLifetimeSeconds:  3600,
		},
	}

	limiter := ratelimiter.New(cfg)
	t.Cleanup(limiter.Stop)

	validator := apihandler.NewValidator()
	chatHandler := chathandler.New(routerChatService{}, validator)
	messageHandler := messagehandler.New(routerMessageService{}, validator)
	userHandler := userhandler.New(routerUserService{}, validator)
	wsHandler := wshandler.New(hub.NewHub(), conntracker.New(10))

	token := testutil.SignToken(t, testutil.TokenOptions{
		Secret:    routerSecret,
		Issuer:    routerIssuer,
		Audience:  routerAudience,
		UserID:    testutil.UserID,
		SessionID: testutil.SessionID,
		ExpiresAt: time.Now().Add(time.Hour),
	})

	return NewRouter(
		chatHandler,
		userHandler,
		messageHandler,
		wsHandler,
		auth.NewTokenValidator(cfg),
		limiter,
		cfg,
	), token
}

func TestRouter_AuthRequired(t *testing.T) {
	testutil.CaptureLogger(t)
	router, _ := newTestRouter(t)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/chats", nil))

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
}

func TestRouter_Routes(t *testing.T) {
	testutil.CaptureLogger(t)
	router, token := newTestRouter(t)

	tests := []struct {
		name   string
		method string
		target string
		body   string
		want   int
	}{
		{name: "list chats", method: http.MethodGet, target: "/chats", want: http.StatusOK},
		{name: "get chat", method: http.MethodGet, target: "/chats/" + testutil.ChatID.String(), want: http.StatusOK},
		{
			name: "create group", method: http.MethodPost, target: "/chats/group",
			body: `{"name":"team","userNames":["alice"]}`, want: http.StatusCreated,
		},
		{
			name: "create personal", method: http.MethodPost, target: "/chats/personal",
			body: `{"userName":"alice"}`, want: http.StatusCreated,
		},
		{name: "rename chat", method: http.MethodPut, target: "/chats/" + testutil.ChatID.String(), body: `{"name":"new"}`, want: http.StatusNoContent},
		{name: "delete chat", method: http.MethodDelete, target: "/chats/" + testutil.ChatID.String(), want: http.StatusNoContent},
		{name: "get users", method: http.MethodGet, target: "/chatusers/" + testutil.ChatID.String(), want: http.StatusOK},
		{
			name: "add users", method: http.MethodPost, target: "/chatusers/" + testutil.ChatID.String(),
			body: `{"userNames":["alice"]}`, want: http.StatusOK,
		},
		{
			name: "update role", method: http.MethodPut,
			target: "/chatusers/" + testutil.ChatID.String() + "/" + testutil.OtherUserID.String(),
			body:   `{"role":"admin"}`, want: http.StatusOK,
		},
		{
			name: "delete user", method: http.MethodDelete,
			target: "/chatusers/" + testutil.ChatID.String() + "/" + testutil.OtherUserID.String(),
			want:   http.StatusOK,
		},
		{name: "get messages", method: http.MethodGet, target: "/chats/" + testutil.ChatID.String() + "/messages", want: http.StatusOK},
		{
			name: "create message", method: http.MethodPost, target: "/chats/" + testutil.ChatID.String() + "/messages",
			body: `{"text":"hello"}`, want: http.StatusNoContent,
		},
		{
			name: "forward message", method: http.MethodPost, target: "/chats/" + testutil.ChatID.String() + "/messages/forward",
			body: `{"messageId":"` + testutil.MessageID.String() + `"}`, want: http.StatusNoContent,
		},
		{
			name: "update message", method: http.MethodPut, target: "/messages/" + testutil.MessageID.String(),
			body: `{"text":"edited"}`, want: http.StatusNoContent,
		},
		{
			name: "delete message", method: http.MethodDelete, target: "/messages/" + testutil.MessageID.String(),
			want: http.StatusNoContent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := testutil.NewJSONRequest(tt.method, tt.target, tt.body)
			testutil.WithCookie(request, routerCookie, token)
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			if recorder.Code != tt.want {
				t.Fatalf("status = %d, want %d; body=%s", recorder.Code, tt.want, recorder.Body.String())
			}
		})
	}
}

func TestRouter_NotFoundAndMethodNotAllowed(t *testing.T) {
	testutil.CaptureLogger(t)
	router, token := newTestRouter(t)

	t.Run("not found", func(t *testing.T) {
		request := testutil.NewJSONRequest(http.MethodGet, "/unknown", "")
		testutil.WithCookie(request, routerCookie, token)
		recorder := httptest.NewRecorder()

		router.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", recorder.Code)
		}
	})

	t.Run("method not allowed", func(t *testing.T) {
		request := testutil.NewJSONRequest(http.MethodPatch, "/chats", "")
		testutil.WithCookie(request, routerCookie, token)
		recorder := httptest.NewRecorder()

		router.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want 405", recorder.Code)
		}
	})
}

func TestRouter_RequestID(t *testing.T) {
	testutil.CaptureLogger(t)
	router, token := newTestRouter(t)
	requestID := "018f95a6-8d28-7000-8000-000000000008"

	request := testutil.NewJSONRequest(http.MethodGet, "/chats", "")
	testutil.WithCookie(request, routerCookie, token)
	request.Header.Set("X-Request-ID", requestID)
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if got := recorder.Header().Get("X-Request-ID"); got != requestID {
		t.Fatalf("X-Request-ID = %q, want %q", got, requestID)
	}
}

func TestRouter_AuthFailureHasRequestID(t *testing.T) {
	testutil.CaptureLogger(t)
	router, _ := newTestRouter(t)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/chats", nil))

	if got := recorder.Header().Get("X-Request-ID"); got == "" {
		t.Fatal("X-Request-ID is missing on auth failure")
	}
}
