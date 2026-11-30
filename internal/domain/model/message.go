package model

import (
	"time"

	"github.com/google/uuid"
)

type Message struct {
	ID               uuid.UUID
	UserID           uuid.UUID
	UserName         string
	ChatID           uuid.UUID
	Text             string
	CreatedAt        time.Time
	ReplyToMessageID *uuid.UUID
	ReplyTo          *MessagePreview
	ForwardedFrom    *ForwardedFrom
}

type MessagePreview struct {
	ID       uuid.UUID
	UserID   uuid.UUID
	UserName string
	Text     string
}

type ForwardedFrom struct {
	UserID   uuid.UUID
	UserName string
}
