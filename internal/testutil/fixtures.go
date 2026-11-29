package testutil

import (
	"time"

	"github.com/google/uuid"
	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/domain/model"
)

var FixtureTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func NewUser(id, chatID uuid.UUID, role model.Role) model.User {
	return model.User{ID: id, ChatID: chatID, Role: role}
}

func NewChat(id uuid.UUID, name string, isGroup bool) model.Chat {
	return model.Chat{
		ID:            id,
		Name:          name,
		IsGroup:       isGroup,
		LastMessageAt: FixtureTime,
	}
}

func NewMessage(id, userID, chatID uuid.UUID, text string) model.Message {
	return model.Message{
		ID:        id,
		UserID:    userID,
		ChatID:    chatID,
		Text:      text,
		CreatedAt: FixtureTime,
	}
}

func NewEvent(eventType event.EventType, chatID uuid.UUID, payload any) event.Event {
	return event.Event{
		Type:    eventType,
		ChatID:  chatID,
		Payload: payload,
	}
}
