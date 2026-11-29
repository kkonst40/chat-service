package errors

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestMapErrorStatusCode(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{name: "chat not found", err: fmt.Errorf("wrapped: %w", ErrChatNotFound), wantStatus: http.StatusNotFound},
		{name: "user not found", err: fmt.Errorf("wrapped: %w", ErrUserNotFound), wantStatus: http.StatusNotFound},
		{name: "message not found", err: fmt.Errorf("wrapped: %w", ErrMsgNotFound), wantStatus: http.StatusNotFound},
		{name: "invalid request", err: fmt.Errorf("wrapped: %w", ErrInvalidRequest), wantStatus: http.StatusBadRequest},
		{name: "forbidden", err: fmt.Errorf("wrapped: %w", ErrForbidden), wantStatus: http.StatusForbidden},
		{name: "conflict", err: fmt.Errorf("wrapped: %w", ErrConflict), wantStatus: http.StatusConflict},
		{name: "unauthorized", err: fmt.Errorf("wrapped: %w", ErrUnauthorized), wantStatus: http.StatusUnauthorized},
		{name: "database", err: fmt.Errorf("wrapped: %w", ErrDatabase), wantStatus: http.StatusInternalServerError},
		{name: "deadline", err: context.DeadlineExceeded, wantStatus: http.StatusGatewayTimeout},
		{name: "unknown", err: stderrors.New("boom"), wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, _ := MapError(tt.err)
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d", status, tt.wantStatus)
			}
		})
	}
}

func TestMapErrorConflictMessage(t *testing.T) {
	_, response := MapError(fmt.Errorf("%w: OWNER_MUST_TRANSFER", ErrConflict))

	if !strings.Contains(response.Message, "OWNER_MUST_TRANSFER") {
		t.Fatalf("message = %q, want OWNER_MUST_TRANSFER", response.Message)
	}
}
