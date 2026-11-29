package handler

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

	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/service/logger"
)

func TestWriteErrorFallbackDoesNotLogRawError(t *testing.T) {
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

	recorder := httptest.NewRecorder()
	WriteError(
		context.Background(),
		recorder,
		fmt.Errorf("%w: login=alice chat_name=secret-chat text=private-message", errs.ErrInternal),
	)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want 1", len(lines))
	}

	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("log line is not valid JSON: %v", err)
	}
	if entry["msg"] != "http_error" {
		t.Fatalf("msg = %v, want http_error", entry["msg"])
	}
	if entry["error"] != nil {
		t.Fatalf("raw error attribute is present: %v", entry["error"])
	}
	if errorType, ok := entry["error_type"].(string); !ok || errorType == "" {
		t.Fatal("error_type is missing")
	}

	output := buf.String()
	for _, pii := range []string{"alice", "secret-chat", "private-message", "login="} {
		if strings.Contains(output, pii) {
			t.Fatalf("fallback log contains PII %q: %s", pii, output)
		}
	}
}
