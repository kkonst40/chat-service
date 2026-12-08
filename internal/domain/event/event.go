package event

import (
	"uuid"
)

type EventType string

const (
	CreateMsg EventType = "CREATE_MESSAGE"
	UpdateMsg EventType = "UPDATE_MESSAGE"
	DeleteMsg EventType = "DELETE_MESSAGE"

	CreateChat EventType = "CREATE_CHAT"
	UpdateChat EventType = "UPDATE_CHAT"
	DeleteChat EventType = "DELETE_CHAT"

	CreateChatUser EventType = "CREATE_CHATUSER"
	UpdateChatUser EventType = "UPDATE_CHATUSER"
	DeleteChatUser EventType = "DELETE_CHATUSER"
)

type Event struct {
	Type    EventType `json:"type"`
	ChatID  uuid.UUID `json:"chat_id"`
	Payload any       `json:"payload"`
}

type CreateMsgEvent struct {
	MsgID         uuid.UUID              `json:"msg_id"`
	UserID        uuid.UUID              `json:"user_id"`
	UserName      string                 `json:"user_name"`
	Text          string                 `json:"text"`
	ReplyTo       *ReplyToMsgEvent       `json:"reply_to,omitempty"`
	ForwardedFrom *ForwardedFromMsgEvent `json:"forwarded_from,omitempty"`
}

type ReplyToMsgEvent struct {
	MsgID    uuid.UUID `json:"msg_id"`
	UserID   uuid.UUID `json:"user_id"`
	UserName string    `json:"user_name"`
	Text     string    `json:"text"`
}

type ForwardedFromMsgEvent struct {
	UserID   uuid.UUID `json:"user_id"`
	UserName string    `json:"user_name"`
}

type UpdateMsgEvent struct {
	MsgID uuid.UUID `json:"msg_id"`
	Text  string    `json:"text"`
}

type DeleteMsgEvent struct {
	MsgID uuid.UUID `json:"msg_id"`
}

type CreateChatUserEvent struct {
	UserID      uuid.UUID `json:"user_id"`
	UserName    string    `json:"user_name"`
	NewUserID   uuid.UUID `json:"new_user_id"`
	NewUserName string    `json:"new_user_name"`
}

type DeleteChatUserEvent struct {
	UserID          uuid.UUID `json:"user_id"`
	UserName        string    `json:"user_name"`
	DeletedUserID   uuid.UUID `json:"deleted_user_id"`
	DeletedUserName string    `json:"deleted_user_name"`
}

type CreateChatEvent struct {
	Name string `json:"name"`
}

type UpdateChatEvent struct {
	Name string `json:"name"`
}

type DeleteChatEvent struct {
	UserID   uuid.UUID `json:"user_id"`
	UserName string    `json:"user_name"`
}
