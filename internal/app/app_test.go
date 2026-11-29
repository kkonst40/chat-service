package app

import (
	"errors"
	"strings"
	"testing"
)

func TestSanitizeConnectionError(t *testing.T) {
	err := errors.New("connection failed for postgres://user:super-secret@db:5432/chat")
	sanitized := sanitizeConnectionError(err, "super-secret")

	if strings.Contains(sanitized.Error(), "super-secret") {
		t.Fatalf("sanitized error contains secret: %s", sanitized.Error())
	}
	if !strings.Contains(sanitized.Error(), "[REDACTED]") {
		t.Fatalf("sanitized error does not contain redaction marker: %s", sanitized.Error())
	}
	if !strings.Contains(sanitized.Error(), "postgres://user:") {
		t.Fatalf("sanitized error lost useful context: %s", sanitized.Error())
	}
}

func TestSanitizeConnectionErrorNil(t *testing.T) {
	if err := sanitizeConnectionError(nil, "secret"); err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
}
