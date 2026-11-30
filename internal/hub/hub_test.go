package hub

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/testutil"
)

func newTestUserConn(buffer int) *UserConn {
	return &UserConn{
		send: make(chan event.Event, buffer),
		done: make(chan struct{}),
	}
}

func TestRegisterUnregister(t *testing.T) {
	h := NewHub()
	conn := newTestUserConn(1)

	h.Register(testutil.UserID, conn)
	if len(h.users[testutil.UserID]) != 1 {
		t.Fatalf("registered connections = %d, want 1", len(h.users[testutil.UserID]))
	}

	h.Register(testutil.UserID, conn)
	if len(h.users[testutil.UserID]) != 1 {
		t.Fatalf("duplicate register created %d connections, want 1", len(h.users[testutil.UserID]))
	}

	h.Unregister(testutil.UserID, conn)
	if _, ok := h.users[testutil.UserID]; ok {
		t.Fatal("user entry was not removed")
	}
}

func TestBroadcastToMultipleConnections(t *testing.T) {
	h := NewHub()
	first := newTestUserConn(1)
	second := newTestUserConn(1)
	h.Register(testutil.UserID, first)
	h.Register(testutil.UserID, second)

	want := testutil.NewEvent(event.CreateMsg, testutil.ChatID, event.CreateMsgEvent{MsgID: testutil.MessageID})
	h.BroadcastToUsers([]uuid.UUID{testutil.UserID}, want)

	for _, conn := range []*UserConn{first, second} {
		select {
		case got := <-conn.send:
			if got.Type != want.Type || got.ChatID != want.ChatID {
				t.Fatalf("event = %#v, want %#v", got, want)
			}
		default:
			t.Fatal("connection did not receive the event")
		}
	}
}

func TestBroadcastSlowClientClosesDoneOnce(t *testing.T) {
	h := NewHub()
	conn := newTestUserConn(0)
	h.Register(testutil.UserID, conn)

	h.BroadcastToUsers([]uuid.UUID{testutil.UserID}, testutil.NewEvent(event.CreateMsg, testutil.ChatID, nil))

	select {
	case <-conn.done:
	default:
		t.Fatal("slow client done channel was not closed")
	}

	h.BroadcastToUsers([]uuid.UUID{testutil.UserID}, testutil.NewEvent(event.CreateMsg, testutil.ChatID, nil))
}

func TestBroadcastToUnknownUserIsNoop(t *testing.T) {
	h := NewHub()
	h.BroadcastToUsers([]uuid.UUID{testutil.OtherUserID}, testutil.NewEvent(event.CreateMsg, testutil.ChatID, nil))
}

func TestBroadcastConcurrentSlowClient(t *testing.T) {
	h := NewHub()
	conn := newTestUserConn(1)
	h.Register(testutil.UserID, conn)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.BroadcastToUsers([]uuid.UUID{testutil.UserID}, testutil.NewEvent(event.CreateMsg, testutil.ChatID, nil))
		}()
	}
	wg.Wait()

	select {
	case <-conn.done:
	default:
		t.Fatal("slow client done channel was not closed by concurrent broadcasts")
	}
}

func TestConcurrentRegisterUnregisterBroadcast(t *testing.T) {
	h := NewHub()
	conn := newTestUserConn(1)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.Register(testutil.UserID, conn)
			h.BroadcastToUsers([]uuid.UUID{testutil.UserID}, testutil.NewEvent(event.CreateMsg, testutil.ChatID, nil))
			h.Unregister(testutil.UserID, conn)
		}()
	}
	wg.Wait()
}

func TestShutdownClosesRegisteredConnections(t *testing.T) {
	h := NewHub()
	conn := newTestUserConn(1)
	h.Register(testutil.UserID, conn)

	if err := h.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown error: %v", err)
	}

	select {
	case <-conn.done:
	default:
		t.Fatal("connection done channel was not closed")
	}

	if err := h.Shutdown(context.Background()); err != nil {
		t.Fatalf("repeated shutdown error: %v", err)
	}
}
