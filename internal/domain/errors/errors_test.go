package errors

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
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
		{name: "internal", err: fmt.Errorf("wrapped: %w", ErrInternal), wantStatus: http.StatusInternalServerError},
		{name: "external service", err: fmt.Errorf("wrapped: %w", ErrExternalService), wantStatus: http.StatusInternalServerError},
		{name: "chat connection", err: fmt.Errorf("wrapped: %w", ErrChatConnection), wantStatus: http.StatusForbidden},
		{name: "too many requests", err: fmt.Errorf("wrapped: %w", ErrTooManyRequests), wantStatus: http.StatusTooManyRequests},
		{name: "too many connections", err: fmt.Errorf("wrapped: %w", ErrTooManyOpenConnections), wantStatus: http.StatusTooManyRequests},
		{name: "deadline", err: context.DeadlineExceeded, wantStatus: http.StatusGatewayTimeout},
		{name: "unknown", err: stderrors.New("boom"), wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, _ := MapError(tt.err)
			require.Equal(t, tt.wantStatus, status)
		})
	}
}

func TestMapErrorConflictMessage(t *testing.T) {
	_, response := MapError(fmt.Errorf("%w: OWNER_MUST_TRANSFER", ErrConflict))

	require.Contains(t, response.Message, "OWNER_MUST_TRANSFER")
}

func TestMapErrorNil(t *testing.T) {
	status, response := MapError(nil)
	require.Zero(t, status)
	require.Empty(t, response.Message)
}

func TestMapErrorHidesInternalDetails(t *testing.T) {
	_, response := MapError(fmt.Errorf("%w: SELECT secret FROM chatusers", ErrDatabase))
	require.NotContains(t, response.Message, "SELECT")
	require.Equal(t, "Internal server error", response.Message)
}
