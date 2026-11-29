package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	apihandler "github.com/kkonst40/chat-service/internal/api/handler"
	"github.com/kkonst40/chat-service/internal/api/limit/ratelimiter"
	"github.com/kkonst40/chat-service/internal/api/requestinfo"
	"github.com/kkonst40/chat-service/internal/config"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/service/auth"
	"github.com/kkonst40/chat-service/internal/service/logger"
)

func captureDefaultLogger(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	log, err := logger.New("prod", &buf)
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}

	previous := slog.Default()
	slog.SetDefault(log)
	t.Cleanup(func() {
		slog.SetDefault(previous)
	})

	return &buf
}

func decodeLogEntries(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	entries := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}

		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not valid JSON: %v (%q)", err, line)
		}
		entries = append(entries, entry)
	}

	return entries
}

func accessLogEntries(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()

	result := make([]map[string]any, 0)
	for _, entry := range decodeLogEntries(t, buf) {
		if entry["msg"] == "http_request" {
			result = append(result, entry)
		}
	}

	return result
}

func intField(t *testing.T, entry map[string]any, key string) int {
	t.Helper()

	value, ok := entry[key].(float64)
	if !ok {
		t.Fatalf("%s = %v, want a number", key, entry[key])
	}

	return int(value)
}

func TestLoggerAccessLogLevelsAndFields(t *testing.T) {
	userID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000501")

	tests := []struct {
		name      string
		write     func(context.Context, http.ResponseWriter)
		wantLevel string
		wantKind  string
		wantBytes int
	}{
		{
			name: "created",
			write: func(_ context.Context, w http.ResponseWriter) {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte("hello"))
			},
			wantLevel: "INFO",
			wantBytes: 5,
		},
		{
			name: "bad request",
			write: func(ctx context.Context, w http.ResponseWriter) {
				apihandler.WriteError(ctx, w, errs.ErrInvalidRequest)
			},
			wantLevel: "INFO",
			wantKind:  "invalid_request",
		},
		{
			name: "not found",
			write: func(ctx context.Context, w http.ResponseWriter) {
				apihandler.WriteError(ctx, w, errs.ErrChatNotFound)
			},
			wantLevel: "INFO",
			wantKind:  "chat_not_found",
		},
		{
			name: "conflict",
			write: func(ctx context.Context, w http.ResponseWriter) {
				apihandler.WriteError(ctx, w, errs.ErrConflict)
			},
			wantLevel: "INFO",
			wantKind:  "conflict",
		},
		{
			name: "unauthorized",
			write: func(ctx context.Context, w http.ResponseWriter) {
				apihandler.WriteError(ctx, w, errs.ErrUnauthorized)
			},
			wantLevel: "WARN",
			wantKind:  "unauthorized",
		},
		{
			name: "forbidden",
			write: func(ctx context.Context, w http.ResponseWriter) {
				apihandler.WriteError(ctx, w, errs.ErrForbidden)
			},
			wantLevel: "WARN",
			wantKind:  "forbidden",
		},
		{
			name: "internal",
			write: func(ctx context.Context, w http.ResponseWriter) {
				apihandler.WriteError(ctx, w, errs.ErrInternal)
			},
			wantLevel: "ERROR",
			wantKind:  "internal",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := captureDefaultLogger(t)

			handler := Logger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if info := requestinfo.FromContext(r.Context()); info != nil {
					info.SetUserID(userID)
				}
				tt.write(r.Context(), w)
			}))

			request := httptest.NewRequest(http.MethodGet, "/test?secret=query", nil)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if allEntries := decodeLogEntries(t, buf); len(allEntries) != 1 {
				t.Fatalf("got %d log entries, want only one completion log", len(allEntries))
			}

			entries := accessLogEntries(t, buf)
			if len(entries) != 1 {
				t.Fatalf("got %d access log entries, want 1", len(entries))
			}

			entry := entries[0]
			if entry["level"] != tt.wantLevel {
				t.Fatalf("level = %v, want %s", entry["level"], tt.wantLevel)
			}
			if entry["path"] != "/test" {
				t.Fatalf("path = %v, want /test", entry["path"])
			}
			if strings.Contains(buf.String(), "secret=query") {
				t.Fatal("access log contains query string")
			}
			requestID, ok := entry["request_id"].(string)
			if !ok || requestID == "" {
				t.Fatal("request_id is missing")
			}
			if entry["user_id"] != userID.String() {
				t.Fatalf("user_id = %v, want %s", entry["user_id"], userID)
			}
			if tt.wantBytes > 0 {
				if got := intField(t, entry, "bytes"); got != tt.wantBytes {
					t.Fatalf("bytes = %d, want %d", got, tt.wantBytes)
				}
			}
			if tt.wantKind != "" && entry["error_kind"] != tt.wantKind {
				t.Fatalf("error_kind = %v, want %s", entry["error_kind"], tt.wantKind)
			}
			if tt.wantLevel == "ERROR" {
				if entry["error"] != nil {
					t.Fatalf("raw error attribute is present: %v", entry["error"])
				}
				if errorType, ok := entry["error_type"].(string); !ok || errorType == "" {
					t.Fatal("error_type is missing for 5xx")
				}
			}
		})
	}
}

func TestAuthAddsUserIDToAccessLogWithoutSeparateLog(t *testing.T) {
	buf := captureDefaultLogger(t)

	const (
		secret     = "test-secret"
		issuer     = "test-issuer"
		audience   = "test-audience"
		cookieName = "session"
	)
	userID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000504")

	cfg := &config.Config{
		JWT: config.JWTConfig{
			SecretKey:  secret,
			Issuer:     issuer,
			Audience:   audience,
			CookieName: cookieName,
		},
	}
	validator := auth.NewTokenValidator(cfg)

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.UserClaims{
		ID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Audience:  jwt.ClaimStrings{audience},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
		},
	})
	signedToken, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	handler := Logger(Auth(validator, cookieName)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := auth.GetUserID(r.Context()); got != userID {
			t.Errorf("user ID in handler = %v, want %v", got, userID)
		}
		w.WriteHeader(http.StatusNoContent)
	})))

	request := httptest.NewRequest(http.MethodGet, "/test", nil)
	request.AddCookie(&http.Cookie{Name: cookieName, Value: signedToken})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	entries := decodeLogEntries(t, buf)
	if len(entries) != 1 {
		t.Fatalf("got %d log entries, want only the access log", len(entries))
	}
	if entries[0]["user_id"] != userID.String() {
		t.Fatalf("user_id = %v, want %s", entries[0]["user_id"], userID)
	}
}

func TestLogger5xxDoesNotLogRawError(t *testing.T) {
	buf := captureDefaultLogger(t)

	handler := Logger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apihandler.WriteError(
			r.Context(),
			w,
			fmt.Errorf("%w: login=alice chat_name=secret-chat text=private-message", errs.ErrInternal),
		)
	}))

	request := httptest.NewRequest(http.MethodGet, "/test", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	entries := accessLogEntries(t, buf)
	if len(entries) != 1 {
		t.Fatalf("got %d access log entries, want 1", len(entries))
	}
	if entries[0]["error"] != nil {
		t.Fatalf("raw error attribute is present: %v", entries[0]["error"])
	}
	if errorType, ok := entries[0]["error_type"].(string); !ok || errorType == "" {
		t.Fatal("error_type is missing")
	}

	output := buf.String()
	for _, pii := range []string{"alice", "secret-chat", "private-message", "login="} {
		if strings.Contains(output, pii) {
			t.Fatalf("access log contains PII %q: %s", pii, output)
		}
	}
}

func TestLoggerUsesMatchedRoutePattern(t *testing.T) {
	buf := captureDefaultLogger(t)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /chats/{chatId}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	handler := Logger(mux)
	request := httptest.NewRequest(http.MethodGet, "/chats/018f95a6-8d28-7000-8000-000000000503", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	entries := accessLogEntries(t, buf)
	if len(entries) != 1 {
		t.Fatalf("got %d access log entries, want 1", len(entries))
	}
	if entries[0]["route"] != "GET /chats/{chatId}" {
		t.Fatalf("route = %v, want GET /chats/{chatId}", entries[0]["route"])
	}
}

func TestLoggerRequestIDHeader(t *testing.T) {
	t.Run("valid incoming request id", func(t *testing.T) {
		buf := captureDefaultLogger(t)
		incoming := uuid.MustParse("018f95a6-8d28-7000-8000-000000000502")

		handler := Logger(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		request := httptest.NewRequest(http.MethodGet, "/test", nil)
		request.Header.Set("X-Request-ID", incoming.String())
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		if got := recorder.Header().Get("X-Request-ID"); got != incoming.String() {
			t.Fatalf("X-Request-ID = %q, want %q", got, incoming)
		}

		entries := accessLogEntries(t, buf)
		if len(entries) != 1 {
			t.Fatalf("got %d access log entries, want 1", len(entries))
		}
		if entries[0]["request_id"] != incoming.String() {
			t.Fatalf("request_id = %v, want %s", entries[0]["request_id"], incoming)
		}
	})

	t.Run("invalid incoming request id", func(t *testing.T) {
		buf := captureDefaultLogger(t)

		handler := Logger(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		request := httptest.NewRequest(http.MethodGet, "/test", nil)
		request.Header.Set("X-Request-ID", "not-a-uuid")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		responseRequestID := recorder.Header().Get("X-Request-ID")
		if _, err := uuid.Parse(responseRequestID); err != nil {
			t.Fatalf("X-Request-ID %q is not a UUID: %v", responseRequestID, err)
		}

		entries := accessLogEntries(t, buf)
		if len(entries) != 1 {
			t.Fatalf("got %d access log entries, want 1", len(entries))
		}
		if entries[0]["request_id"] != responseRequestID {
			t.Fatalf("request_id = %v, want %s", entries[0]["request_id"], responseRequestID)
		}
	})
}

func TestLimitRateDoesNotLogAllowedRequestsAndLogs429(t *testing.T) {
	t.Run("allowed request has no rate limit noise", func(t *testing.T) {
		buf := captureDefaultLogger(t)
		limiter := ratelimiter.New(&config.Config{
			RateLimiter: config.RateLimiterConfig{
				Limit:                  100,
				MaxBurst:               100,
				CleanupIntervalSeconds: 3600,
				IPIdleLifetimeSeconds:  3600,
			},
		})

		handler := Logger(LimitRate(limiter)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})))

		request := httptest.NewRequest(http.MethodGet, "/test", nil)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		entries := decodeLogEntries(t, buf)
		if len(entries) != 1 {
			t.Fatalf("got %d log entries, want only the access log", len(entries))
		}
	})

	t.Run("429 is warn with trusted client ip and limit", func(t *testing.T) {
		buf := captureDefaultLogger(t)
		limiter := ratelimiter.New(&config.Config{
			RateLimiter: config.RateLimiterConfig{
				Limit:                  0,
				MaxBurst:               0,
				CleanupIntervalSeconds: 3600,
				IPIdleLifetimeSeconds:  3600,
			},
		})

		handler := Logger(LimitRate(limiter)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})))

		request := httptest.NewRequest(http.MethodGet, "/rate", nil)
		request.RemoteAddr = "192.0.2.10:12345"
		request.Header.Set("X-Real-IP", "10.0.0.1")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		entries := accessLogEntries(t, buf)
		if len(entries) != 1 {
			t.Fatalf("got %d access log entries, want 1", len(entries))
		}

		entry := entries[0]
		if entry["level"] != "WARN" {
			t.Fatalf("level = %v, want WARN", entry["level"])
		}
		if entry["error_kind"] != "rate_limited" {
			t.Fatalf("error_kind = %v, want rate_limited", entry["error_kind"])
		}
		if entry["client_ip"] != "192.0.2.10" {
			t.Fatalf("client_ip = %v, want trusted remote address", entry["client_ip"])
		}
		if entry["path"] != "/rate" {
			t.Fatalf("path = %v, want /rate", entry["path"])
		}
		if _, ok := entry["limit"]; !ok {
			t.Fatal("limit is missing")
		}
	})
}

func TestLoggerWrapperSupportsWebSocketUpgrade(t *testing.T) {
	buf := captureDefaultLogger(t)

	var upgrader websocket.Upgrader
	upgraded := make(chan struct{})
	completed := make(chan struct{})

	wrapped := Logger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			http.Error(w, "upgrade failed", http.StatusInternalServerError)
			return
		}
		close(upgraded)
		_ = conn.Close()
	}))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrapped.ServeHTTP(w, r)
		close(completed)
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}
	_ = conn.Close()

	<-upgraded
	<-completed

	entries := accessLogEntries(t, buf)
	if len(entries) != 1 {
		t.Fatalf("got %d access log entries, want 1", len(entries))
	}
	if status := intField(t, entries[0], "status"); status != http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want %d", status, http.StatusSwitchingProtocols)
	}
}
