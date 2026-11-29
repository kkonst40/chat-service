package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func decodeLogLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	result := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}

		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not valid JSON: %v (%q)", err, line)
		}
		result = append(result, entry)
	}

	return result
}

func TestNewProductionWritesJSONWithBaseAttributes(t *testing.T) {
	var buf bytes.Buffer

	log, err := New("prod", &buf)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	log.Info("hello", "answer", 42)

	entries := decodeLogLines(t, &buf)
	if len(entries) != 1 {
		t.Fatalf("got %d log lines, want 1", len(entries))
	}

	entry := entries[0]
	if entry["service"] != serviceName {
		t.Fatalf("service = %v, want %s", entry["service"], serviceName)
	}
	if entry["env"] != "prod" {
		t.Fatalf("env = %v, want prod", entry["env"])
	}
	if version, _ := entry["version"].(string); version == "" {
		t.Fatal("version is empty")
	}
	if _, ok := entry["instance"].(string); !ok {
		t.Fatal("instance is missing")
	}
}

func TestNewRejectsUnknownEnvironment(t *testing.T) {
	var buf bytes.Buffer

	if _, err := New("staging", &buf); err == nil {
		t.Fatal("expected an error for unknown environment")
	}
}

func TestNewRejectsNilWriter(t *testing.T) {
	if _, err := New("prod", nil); err == nil {
		t.Fatal("expected an error for nil writer")
	}
}

func TestNewDevWritesText(t *testing.T) {
	var buf bytes.Buffer

	log, err := New("dev", &buf)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	log.Info("hello", "answer", 42)

	output := buf.String()
	if !strings.Contains(output, "service=chat-service") {
		t.Fatalf("dev output does not contain service attribute: %s", output)
	}
	if strings.HasPrefix(strings.TrimSpace(output), "{") {
		t.Fatalf("dev output looks like JSON: %s", output)
	}
}

func TestContextHandlerPreservesRequestIDWithAttrsAndGroup(t *testing.T) {
	var buf bytes.Buffer

	log, err := New("prod", &buf)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	requestID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000500")
	ctx := ContextWithRequestID(context.Background(), requestID)

	log.With("component", "test").WithGroup("details").InfoContext(ctx, "hello")

	output := buf.String()
	if !strings.Contains(output, `"request_id"`) {
		t.Fatalf("request_id is missing: %s", output)
	}
	if !strings.Contains(output, requestID.String()) {
		t.Fatalf("request_id value is missing: %s", output)
	}
	if !strings.Contains(output, `"component":"test"`) {
		t.Fatalf("component attribute is missing: %s", output)
	}
}

func TestRedaction(t *testing.T) {
	var buf bytes.Buffer

	log, err := New("prod", &buf)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	log.Info(
		"redaction",
		"password", "secret-password",
		"token", "secret-token",
		"cookie", "session=1",
		"authorization", "Bearer token",
		"text", "private message",
		"chat_name", "private chat",
		"login", "alice",
		"value", "raw payload",
		"user_id", "keep-me",
	)

	entries := decodeLogLines(t, &buf)
	if len(entries) != 1 {
		t.Fatalf("got %d log lines, want 1", len(entries))
	}

	entry := entries[0]
	for _, key := range []string{
		"password", "token", "cookie", "authorization", "text", "chat_name", "login", "value",
	} {
		if entry[key] != "[REDACTED]" {
			t.Fatalf("%s = %v, want [REDACTED]", key, entry[key])
		}
	}
	if entry["user_id"] != "keep-me" {
		t.Fatalf("user_id = %v, want keep-me", entry["user_id"])
	}
}
