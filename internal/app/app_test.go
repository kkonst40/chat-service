package app

import (
	"errors"
	"fmt"
	"net/url"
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

func TestSanitizeConnectionErrorEncodedVariants(t *testing.T) {
	secret := "p@ss/word:100%"
	err := fmt.Errorf(
		"raw=%s query=%s path=%s",
		secret,
		url.QueryEscape(secret),
		url.PathEscape(secret),
	)

	sanitized := sanitizeConnectionError(err, secret)
	for _, leak := range []string{
		secret,
		url.QueryEscape(secret),
		url.PathEscape(secret),
	} {
		if strings.Contains(sanitized.Error(), leak) {
			t.Fatalf("sanitized error contains secret variant %q: %s", leak, sanitized.Error())
		}
	}
	if !strings.Contains(sanitized.Error(), "[REDACTED]") {
		t.Fatalf("sanitized error does not contain redaction marker: %s", sanitized.Error())
	}
	if !strings.Contains(sanitized.Error(), "raw=") {
		t.Fatalf("sanitized error lost useful context: %s", sanitized.Error())
	}
}

func TestSanitizeConnectionErrorNil(t *testing.T) {
	if err := sanitizeConnectionError(nil, "secret"); err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
}
