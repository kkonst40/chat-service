package dto

import (
	"time"
	"uuid"
)

type GetMessageResponse struct {
	ID            uuid.UUID               `json:"id"`
	UserID        uuid.UUID               `json:"user_id"`
	UserName      string                  `json:"user_name"`
	ChatID        uuid.UUID               `json:"chat_id"`
	Text          string                  `json:"text"`
	CreatedAt     time.Time               `json:"created_at"`
	ReplyTo       *ReplyToMessageResponse `json:"reply_to,omitempty"`
	ForwardedFrom *ForwardedFromResponse  `json:"forwarded_from,omitempty"`
}

type ReplyToMessageResponse struct {
	ID       uuid.UUID `json:"id"`
	UserID   uuid.UUID `json:"user_id"`
	UserName string    `json:"user_name"`
	Text     string    `json:"text"`
}

type ForwardedFromResponse struct {
	UserID   uuid.UUID `json:"user_id"`
	UserName string    `json:"user_name"`
}

type GetMessagesResponse struct {
	Messages []GetMessageResponse `json:"messages"`
}

type CreateMessageRequest struct {
	Text             string     `json:"text" validate:"nonblank"`
	ReplyToMessageID *uuid.UUID `json:"reply_to_message_id,omitempty"`
}

type ForwardMessageRequest struct {
	MessageID *uuid.UUID `json:"message_id" validate:"required"`
}

type UpdateMessageRequest struct {
	Text string `json:"text" validate:"nonblank"`
}
