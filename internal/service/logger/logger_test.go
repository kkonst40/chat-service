package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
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
		require.NoError(t, json.Unmarshal([]byte(line), &entry), "log line is not valid JSON: %q", line)
		result = append(result, entry)
	}

	return result
}

func TestNewProductionWritesJSONWithBaseAttributes(t *testing.T) {
	var buf bytes.Buffer

	log, err := New("prod", &buf)
	require.NoError(t, err)
	log.Info("hello", "answer", 42)

	entries := decodeLogLines(t, &buf)
	require.Len(t, entries, 1)

	entry := entries[0]
	require.Equal(t, serviceName, entry["service"])
	require.Equal(t, "prod", entry["env"])

	version, ok := entry["version"].(string)
	require.True(t, ok)
	require.NotEmpty(t, version)

	_, ok = entry["instance"].(string)
	require.True(t, ok, "instance is missing")
}

func TestNewRejectsUnknownEnvironment(t *testing.T) {
	var buf bytes.Buffer

	_, err := New("staging", &buf)
	require.Error(t, err)
}

func TestNewRejectsNilWriter(t *testing.T) {
	_, err := New("prod", nil)
	require.Error(t, err)
}

func TestNewDevWritesText(t *testing.T) {
	var buf bytes.Buffer

	log, err := New("dev", &buf)
	require.NoError(t, err)
	log.Info("hello", "answer", 42)

	output := buf.String()
	require.Contains(t, output, "service=chat-service")
	require.False(t, strings.HasPrefix(strings.TrimSpace(output), "{"))
}

func TestContextHandlerPreservesRequestIDWithAttrsAndGroup(t *testing.T) {
	var buf bytes.Buffer

	log, err := New("prod", &buf)
	require.NoError(t, err)

	requestID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000500")
	ctx := ContextWithRequestID(context.Background(), requestID)

	log.With("component", "test").WithGroup("details").InfoContext(ctx, "hello")

	output := buf.String()
	require.Contains(t, output, `"request_id"`)
	require.Contains(t, output, requestID.String())
	require.Contains(t, output, `"component":"test"`)
}

func TestRedaction(t *testing.T) {
	var buf bytes.Buffer

	log, err := New("prod", &buf)
	require.NoError(t, err)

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
	require.Len(t, entries, 1)

	entry := entries[0]
	for _, key := range []string{
		"password", "token", "cookie", "authorization", "text", "chat_name", "login", "value",
	} {
		require.Equal(t, "[REDACTED]", entry[key], "key %q", key)
	}
	require.Equal(t, "keep-me", entry["user_id"])
}
