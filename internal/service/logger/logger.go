package logger

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"

	"github.com/google/uuid"
)

const serviceName = "chat-service"

// Version can be overridden at build time with:
// -ldflags "-X github.com/kkonst40/chat-service/internal/service/logger.Version=<version>"
var Version string

type ctxKey struct{}

var requestIDKey = ctxKey{}

func ContextWithRequestID(ctx context.Context, requestID uuid.UUID) context.Context {
	return context.WithValue(ctx, requestIDKey, requestID.String())
}

type ContextHandler struct {
	slog.Handler
}

func (h *ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	if id, ok := ctx.Value(requestIDKey).(string); ok && id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}

	return h.Handler.Handle(ctx, r)
}

func (h *ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ContextHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h *ContextHandler) WithGroup(name string) slog.Handler {
	return &ContextHandler{Handler: h.Handler.WithGroup(name)}
}

func New(env string, w io.Writer) (*slog.Logger, error) {
	if w == nil {
		return nil, fmt.Errorf("logger writer is nil")
	}

	level := slog.LevelInfo
	switch env {
	case "prod":
	case "dev":
		level = slog.LevelDebug
	default:
		return nil, fmt.Errorf("unknown environment %q: expected dev or prod", env)
	}

	opts := &slog.HandlerOptions{
		Level:       level,
		ReplaceAttr: replaceAttr,
	}

	var handler slog.Handler
	if env == "prod" {
		handler = slog.NewJSONHandler(w, opts)
	} else {
		handler = slog.NewTextHandler(w, opts)
	}

	handler = handler.WithAttrs([]slog.Attr{
		slog.String("service", serviceName),
		slog.String("env", env),
		slog.String("version", buildVersion()),
		slog.String("instance", instanceName()),
	})

	return slog.New(&ContextHandler{Handler: handler}), nil
}

func replaceAttr(_ []string, attr slog.Attr) slog.Attr {
	switch strings.ToLower(attr.Key) {
	case "password", "token", "cookie", "authorization", "text", "chat_name", "chatname",
		"new_name", "login", "value", "username", "user_name", "secret":
		return slog.String(attr.Key, "[REDACTED]")
	case "requestid":
		attr.Key = "request_id"
	}

	return attr
}

func buildVersion() string {
	if Version != "" {
		return Version
	}

	if info, ok := debug.ReadBuildInfo(); ok {
		if version := info.Main.Version; version != "" && version != "(devel)" {
			return version
		}
	}

	return "dev"
}

func instanceName() string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		return "unknown"
	}

	return hostname
}
