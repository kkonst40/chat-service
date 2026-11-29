package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kkonst40/chat-service/internal/config"
	"github.com/kkonst40/chat-service/internal/service/auth"
	"github.com/kkonst40/chat-service/internal/testutil"
)

func TestAuth_RejectsMissingCookie(t *testing.T) {
	validator := auth.NewTokenValidator(&config.Config{JWT: config.JWTConfig{
		SecretKey: "secret", Issuer: "issuer", Audience: "audience",
	}})

	handler := Auth(validator, "session")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/test", nil))

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestAuth_RejectsInvalidToken(t *testing.T) {
	validator := auth.NewTokenValidator(&config.Config{JWT: config.JWTConfig{
		SecretKey: "secret", Issuer: "issuer", Audience: "audience",
	}})

	handler := Auth(validator, "session")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	request := httptest.NewRequest(http.MethodGet, "/test", nil)
	testutil.WithCookie(request, "session", "not-a-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestAuth_RejectsExpiredToken(t *testing.T) {
	const secret = "secret"
	validator := auth.NewTokenValidator(&config.Config{JWT: config.JWTConfig{
		SecretKey: secret, Issuer: "issuer", Audience: "audience",
	}})

	token := testutil.SignToken(t, testutil.TokenOptions{
		Secret: secret, Issuer: "issuer", Audience: "audience",
		UserID: testutil.UserID, SessionID: testutil.SessionID,
		ExpiresAt: time.Now().Add(-time.Minute),
	})

	handler := Auth(validator, "session")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	request := httptest.NewRequest(http.MethodGet, "/test", nil)
	testutil.WithCookie(request, "session", token)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestAuth_AcceptsValidToken(t *testing.T) {
	const secret = "secret"
	validator := auth.NewTokenValidator(&config.Config{JWT: config.JWTConfig{
		SecretKey: secret, Issuer: "issuer", Audience: "audience",
	}})

	token := testutil.SignToken(t, testutil.TokenOptions{
		Secret: secret, Issuer: "issuer", Audience: "audience",
		UserID: testutil.UserID, SessionID: testutil.SessionID,
		ExpiresAt: time.Now().Add(time.Hour),
	})

	var gotUserID string
	handler := Auth(validator, "session")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserID = auth.GetUserID(r.Context()).String()
		w.WriteHeader(http.StatusNoContent)
	}))

	request := httptest.NewRequest(http.MethodGet, "/test", nil)
	testutil.WithCookie(request, "session", token)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
	if gotUserID != testutil.UserID.String() {
		t.Fatalf("user ID = %q, want %s", gotUserID, testutil.UserID)
	}
}

func TestRecovery_ReturnsInternalServerError(t *testing.T) {
	handler := Recovery(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/test", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestTimeout_ReturnsServiceUnavailable(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() {
		close(release)
	})

	handler := Timeout(10 * time.Millisecond)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/test", nil))

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
