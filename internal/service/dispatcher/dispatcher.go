package dispatcher

import (
	"context"

	"github.com/google/uuid"
	"github.com/kkonst40/chat-service/internal/domain/event"
)

type Dispatcher struct {
	broadcaster Broadcaster
	userRepo    UserRepository
}

type Broadcaster interface {
	BroadcastToUsers(userIDs []uuid.UUID, e event.Event)
}

type UserRepository interface {
	GetChatUserIDs(ctx context.Context, chatID uuid.UUID) ([]uuid.UUID, error)
}

func New(
	broadcaster Broadcaster,
	userRepo UserRepository,
) *Dispatcher {
	return &Dispatcher{
		broadcaster: broadcaster,
		userRepo:    userRepo,
	}
}

func (d *Dispatcher) Publish(e event.Event, userIDs ...uuid.UUID) {
	if len(userIDs) == 0 {
		userIDs, _ = d.userRepo.GetChatUserIDs(context.TODO(), e.ChatID)
	}

	d.broadcaster.BroadcastToUsers(userIDs, e)
}
