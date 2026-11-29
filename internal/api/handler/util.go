package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/kkonst40/chat-service/internal/api/requestinfo"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
)

func WriteJSON(ctx context.Context, w http.ResponseWriter, statusCode int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)

	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.ErrorContext(ctx, "json_encode_failed", "error", err)
	}
}

func WriteError(ctx context.Context, w http.ResponseWriter, err error) {
	statusCode, resp := errs.MapError(err)
	kind := errorKind(err)

	info := requestinfo.FromContext(ctx)
	if info != nil {
		info.SetError(kind, err)
	} else if statusCode >= http.StatusInternalServerError {
		slog.ErrorContext(
			ctx,
			"http_error",
			"status", statusCode,
			"error_kind", kind,
			"error_type", fmt.Sprintf("%T", err),
		)
	}

	WriteJSON(ctx, w, statusCode, resp)
}

func errorKind(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errs.ErrChatNotFound):
		return "chat_not_found"
	case errors.Is(err, errs.ErrUserNotFound):
		return "user_not_found"
	case errors.Is(err, errs.ErrMsgNotFound):
		return "message_not_found"
	case errors.Is(err, errs.ErrInvalidRequest):
		return "invalid_request"
	case errors.Is(err, errs.ErrForbidden):
		return "forbidden"
	case errors.Is(err, errs.ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, errs.ErrConflict):
		return "conflict"
	case errors.Is(err, errs.ErrTooManyRequests):
		return "rate_limited"
	case errors.Is(err, errs.ErrTooManyOpenConnections):
		return "too_many_connections"
	case errors.Is(err, errs.ErrChatConnection):
		return "chat_connection"
	case errors.Is(err, errs.ErrExternalService):
		return "external_service"
	case err == nil:
		return ""
	default:
		return "internal"
	}
}

func GetRealIP(r *http.Request) string {
	if realIP := r.Header.Get("X-Real-IP"); realIP != "" {
		return realIP
	}

	xForwardedFor := r.Header.Get("X-Forwarded-For")
	if xForwardedFor != "" {
		ips := strings.Split(xForwardedFor, ",")
		return strings.TrimSpace(ips[0])
	}

	return GetRemoteIP(r)
}

func GetRemoteIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	return ip
}

func BindJSON(r *http.Request, dst any, validate *validator.Validate) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		return err
	}

	return validate.Struct(dst)
}
