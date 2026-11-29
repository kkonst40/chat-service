package requestinfo_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/kkonst40/chat-service/internal/api/requestinfo"
	"github.com/kkonst40/chat-service/internal/testutil"
)

func TestInfo_RequestID(t *testing.T) {
	info := requestinfo.New(testutil.ChatID)
	if info.RequestID() != testutil.ChatID.String() {
		t.Fatalf("request ID = %q, want %q", info.RequestID(), testutil.ChatID)
	}
}

func TestInfo_UserID(t *testing.T) {
	info := requestinfo.New(testutil.ChatID)

	info.SetUserID(uuid.Nil)
	if info.UserID() != "" {
		t.Fatalf("nil user ID was stored: %q", info.UserID())
	}

	info.SetUserID(testutil.UserID)
	if info.UserID() != testutil.UserID.String() {
		t.Fatalf("user ID = %q, want %q", info.UserID(), testutil.UserID)
	}
}

func TestInfo_Error(t *testing.T) {
	info := requestinfo.New(testutil.ChatID)
	wantErr := errors.New("boom")

	info.SetError("forbidden", wantErr)

	kind, err := info.Error()
	if kind != "forbidden" {
		t.Fatalf("kind = %q, want forbidden", kind)
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
}

func TestInfo_RateLimit(t *testing.T) {
	info := requestinfo.New(testutil.ChatID)

	if _, _, ok := info.RateLimit(); ok {
		t.Fatal("rate limit should be unset initially")
	}

	info.SetRateLimit("192.0.2.10", 25)

	ip, limit, ok := info.RateLimit()
	if !ok || ip != "192.0.2.10" || limit != 25 {
		t.Fatalf("rate limit = (%q, %v, %v)", ip, limit, ok)
	}
}

func TestInfo_Context(t *testing.T) {
	info := requestinfo.New(testutil.ChatID)
	ctx := requestinfo.WithContext(context.Background(), info)

	if got := requestinfo.FromContext(ctx); got != info {
		t.Fatalf("FromContext = %p, want %p", got, info)
	}
	if got := requestinfo.FromContext(context.Background()); got != nil {
		t.Fatalf("FromContext on empty context = %p, want nil", got)
	}
}

func TestInfo_ConcurrentAccess(t *testing.T) {
	info := requestinfo.New(testutil.ChatID)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()

			info.SetUserID(uuid.New())
			info.SetError("internal", errors.New("boom"))
			info.SetRateLimit("192.0.2.10", float64(index))
			_, _ = info.Error()
			_ = info.UserID()
			_, _, _ = info.RateLimit()
			_ = info.RequestID()
		}(i)
	}
	wg.Wait()
}
