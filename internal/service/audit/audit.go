package audit

import (
	"context"
	"log/slog"
)

func Success(ctx context.Context, action string, attrs ...any) {
	args := make([]any, 0, len(attrs)+6)
	args = append(args, "audit", true, "action", action, "result", "success")
	args = append(args, attrs...)

	slog.InfoContext(ctx, "audit_event", args...)
}
