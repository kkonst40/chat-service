package dispatcher

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/testutil"
)

type fakeUserRepository struct {
	ids   map[uuid.UUID][]uuid.UUID
	err   error
	calls int
}

func (r *fakeUserRepository) GetChatUserIDs(_ context.Context, chatID uuid.UUID) ([]uuid.UUID, error) {
	r.calls++
	if r.err != nil {
		return nil, r.err
	}

	return append([]uuid.UUID(nil), r.ids[chatID]...), nil
}

func TestPublish_ExplicitRecipients(t *testing.T) {
	repo := &fakeUserRepository{}
	broadcaster := &testutil.FakeBroadcaster{}
	dispatcher := New(broadcaster, repo)
	e := testutil.NewEvent(event.CreateMsg, testutil.ChatID, nil)

	dispatcher.Publish(e, testutil.UserID, testutil.OtherUserID)

	broadcasts := broadcaster.Broadcasts()
	if len(broadcasts) != 1 {
		t.Fatalf("broadcasts = %d, want 1", len(broadcasts))
	}
	if len(broadcasts[0].UserIDs) != 2 {
		t.Fatalf("recipients = %v, want 2", broadcasts[0].UserIDs)
	}
	if repo.calls != 0 {
		t.Fatalf("fallback lookup was called %d times, want 0", repo.calls)
	}
}

func TestPublish_FallbackLookup(t *testing.T) {
	repo := &fakeUserRepository{
		ids: map[uuid.UUID][]uuid.UUID{
			testutil.ChatID: {testutil.UserID, testutil.OtherUserID},
		},
	}
	broadcaster := &testutil.FakeBroadcaster{}
	dispatcher := New(broadcaster, repo)
	e := testutil.NewEvent(event.CreateMsg, testutil.ChatID, nil)

	dispatcher.Publish(e)

	if repo.calls != 1 {
		t.Fatalf("fallback lookup calls = %d, want 1", repo.calls)
	}
	broadcasts := broadcaster.Broadcasts()
	if len(broadcasts) != 1 {
		t.Fatalf("broadcasts = %d, want 1", len(broadcasts))
	}
	if len(broadcasts[0].UserIDs) != 2 {
		t.Fatalf("recipients = %v, want 2", broadcasts[0].UserIDs)
	}
}

func TestPublish_FallbackLookupErrorIsSwallowed(t *testing.T) {
	repo := &fakeUserRepository{err: errors.New("db error")}
	broadcaster := &testutil.FakeBroadcaster{}
	dispatcher := New(broadcaster, repo)
	e := testutil.NewEvent(event.CreateMsg, testutil.ChatID, nil)

	dispatcher.Publish(e)

	broadcasts := broadcaster.Broadcasts()
	if len(broadcasts) != 1 {
		t.Fatalf("broadcasts = %d, want 1", len(broadcasts))
	}
	if len(broadcasts[0].UserIDs) != 0 {
		t.Fatalf("recipients = %v, want empty on lookup error", broadcasts[0].UserIDs)
	}
}
