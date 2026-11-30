package dto

import (
	"time"

	"github.com/google/uuid"
)

type GetMessageResponse struct {
	ID            uuid.UUID               `json:"id"`
	UserID        uuid.UUID               `json:"userId"`
	UserName      string                  `json:"userName"`
	ChatID        uuid.UUID               `json:"chatId"`
	Text          string                  `json:"text"`
	CreatedAt     time.Time               `json:"createdAt"`
	ReplyTo       *ReplyToMessageResponse `json:"replyTo,omitempty"`
	ForwardedFrom *ForwardedFromResponse  `json:"forwardedFrom,omitempty"`
}

type ReplyToMessageResponse struct {
	ID       uuid.UUID `json:"id"`
	UserID   uuid.UUID `json:"userId"`
	UserName string    `json:"userName"`
	Text     string    `json:"text"`
}

type ForwardedFromResponse struct {
	UserID   uuid.UUID `json:"userId"`
	UserName string    `json:"userName"`
}

type GetMessagesResponse struct {
	Messages []GetMessageResponse `json:"messages"`
}

type CreateMessageRequest struct {
	Text             string     `json:"text" validate:"required"`
	ReplyToMessageID *uuid.UUID `json:"replyToMessageId,omitempty"`
}

type ForwardMessageRequest struct {
	MessageID *uuid.UUID `json:"messageId" validate:"required"`
}

type UpdateMessageRequest struct {
	Text string `json:"text" validate:"required"`
}
