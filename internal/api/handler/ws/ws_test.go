package ws

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kkonst40/chat-service/internal/api/limit/conntracker"
	"github.com/kkonst40/chat-service/internal/hub"
	"github.com/kkonst40/chat-service/internal/service/auth"
	"github.com/kkonst40/chat-service/internal/testutil"
)

func TestHandleConnection_RejectsConnectionAboveLimit(t *testing.T) {
	handler := New(hub.NewHub(), conntracker.New(0))
	request := httptest.NewRequest(http.MethodGet, "/connect", nil)
	request = request.WithContext(auth.ContextWithUserID(request.Context(), testutil.UserID))
	recorder := httptest.NewRecorder()

	handler.HandleConnection(recorder, request)

	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", recorder.Code)
	}
}

func TestHandleConnection_RejectsForeignOrigin(t *testing.T) {
	handler := New(hub.NewHub(), conntracker.New(10))
	request := httptest.NewRequest(http.MethodGet, "/connect", nil)
	request = request.WithContext(auth.ContextWithUserID(request.Context(), testutil.UserID))
	request.Header.Set("Origin", "https://evil.example")
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	recorder := httptest.NewRecorder()

	handler.HandleConnection(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", recorder.Code)
	}
}
