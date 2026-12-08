package message

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/observability/audit"
	"github.com/kkonst40/chat-service/internal/repository"
)

type Service struct {
	messageRepository MessageRepository
	chatService       ChatService
	chatUserService   ChatUserService
	dispatcher        Dispatcher
	textMaxLength     int
}

type MessageRepository interface {
	GetMessage(ctx context.Context, msgID uuid.UUID) (model.Message, error)
	GetChatMessages(ctx context.Context, chatID uuid.UUID, from uuid.UUID, count int64) ([]model.Message, error)
	CreateMessage(ctx context.Context, msg *model.Message) error
	UpdateMessage(ctx context.Context, msg *model.Message) error
	DeleteMessage(ctx context.Context, msgID uuid.UUID) error
}

type Dispatcher interface {
	Publish(e event.Event, userIDs ...uuid.UUID)
}

type ChatService interface {
	ChatExists(ctx context.Context, chatID uuid.UUID) (bool, error)
}

type ChatUserService interface {
	GetChatUser(ctx context.Context, chatID uuid.UUID, userID uuid.UUID) (model.ChatUser, error)
	GetUserLogins(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]string, error)
}

func New(
	messageRepository MessageRepository,
	chatService ChatService,
	chatUserService ChatUserService,
	dispatcher Dispatcher,
	textMaxLength int,
) *Service {
	return &Service{
		messageRepository: messageRepository,
		chatService:       chatService,
		chatUserService:   chatUserService,
		dispatcher:        dispatcher,
		textMaxLength:     textMaxLength,
	}
}

func (s *Service) GetChatMessages(ctx context.Context, chatID uuid.UUID, from uuid.UUID, count int64, requesterID uuid.UUID) ([]model.Message, error) {
	exists, err := s.chatService.ChatExists(ctx, chatID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf(
			"%w: chat %v",
			errs.ErrChatNotFound,
			chatID,
		)
	}
	if _, err := s.chatUserService.GetChatUser(ctx, chatID, requesterID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Do not reveal whether the chat exists to a non-member.
			return nil, fmt.Errorf("%w: chat %v", errs.ErrChatNotFound, chatID)
		}
		return nil, fmt.Errorf("get requester %v in chat %v: %w", requesterID, chatID, err)
	}

	messages, err := s.messageRepository.GetChatMessages(ctx, chatID, from, count)
	if err != nil {
		return nil, fmt.Errorf("get chat %v messages: %w", chatID, err)
	}
	slog.DebugContext(ctx, "messages_fetched", "chat_id", chatID, "count", len(messages))

	userIDs := make([]uuid.UUID, 0, len(messages)*2)
	for i := range messages {
		userIDs = append(userIDs, messages[i].UserID)
		if messages[i].ReplyTo != nil {
			userIDs = append(userIDs, messages[i].ReplyTo.UserID)
		}
		if messages[i].ForwardedFrom != nil {
			userIDs = append(userIDs, messages[i].ForwardedFrom.UserID)
		}
	}

	logins, err := s.chatUserService.GetUserLogins(ctx, userIDs)
	if err != nil {
		return nil, fmt.Errorf("get user logins: %w", err)
	}

	for i := range messages {
		messages[i].UserName = logins[messages[i].UserID]
		if messages[i].ReplyTo != nil {
			messages[i].ReplyTo.UserName = logins[messages[i].ReplyTo.UserID]
		}
		if messages[i].ForwardedFrom != nil {
			messages[i].ForwardedFrom.UserName = logins[messages[i].ForwardedFrom.UserID]
		}
	}

	return messages, nil
}

func (s *Service) CreateMessage(ctx context.Context, userID, chatID uuid.UUID, text string, replyToMessageID *uuid.UUID) (*model.Message, error) {
	if err := s.ensureChatMember(ctx, chatID, userID); err != nil {
		return nil, err
	}

	var replyTo *model.MessagePreview
	if replyToMessageID != nil {
		repliedMsg, err := s.messageRepository.GetMessage(ctx, *replyToMessageID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return nil, fmt.Errorf("%w: ID %v", errs.ErrMsgNotFound, *replyToMessageID)
			}
			return nil, fmt.Errorf("get replied message %v: %w", *replyToMessageID, err)
		}

		if repliedMsg.ChatID != chatID {
			return nil, fmt.Errorf("%w: ID %v", errs.ErrMsgNotFound, *replyToMessageID)
		}

		replyTo = &model.MessagePreview{
			ID:     repliedMsg.ID,
			UserID: repliedMsg.UserID,
			Text:   repliedMsg.Text,
		}
	}

	newID := uuid.NewV7()

	msg := &model.Message{
		ID:               newID,
		UserID:           userID,
		ChatID:           chatID,
		Text:             limitText(text, s.textMaxLength),
		CreatedAt:        time.Now(),
		ReplyToMessageID: replyToMessageID,
		ReplyTo:          replyTo,
	}

	if err := s.messageRepository.CreateMessage(ctx, msg); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("%w: ID %v", errs.ErrChatNotFound, chatID)
		}

		return nil, fmt.Errorf("create message: %w", err)
	}
	slog.DebugContext(ctx, "message_created", "message_id", msg.ID, "chat_id", chatID)

	if err := s.publishCreateMessage(ctx, msg); err != nil {
		return nil, err
	}

	return msg, nil
}

func (s *Service) ForwardMessage(ctx context.Context, requesterID, targetChatID, sourceMessageID uuid.UUID) (*model.Message, error) {
	if err := s.ensureChatMember(ctx, targetChatID, requesterID); err != nil {
		return nil, err
	}

	source, err := s.messageRepository.GetMessage(ctx, sourceMessageID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("%w: ID %v", errs.ErrMsgNotFound, sourceMessageID)
		}
		return nil, fmt.Errorf("get source message %v: %w", sourceMessageID, err)
	}

	if _, err := s.chatUserService.GetChatUser(ctx, source.ChatID, requesterID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Do not reveal messages from chats the requester cannot access.
			return nil, fmt.Errorf("%w: ID %v", errs.ErrMsgNotFound, sourceMessageID)
		}
		return nil, fmt.Errorf("get requester %v in source chat %v: %w", requesterID, source.ChatID, err)
	}

	forwardedFromUserID := source.UserID
	if source.ForwardedFrom != nil {
		forwardedFromUserID = source.ForwardedFrom.UserID
	}

	nameMap, err := s.chatUserService.GetUserLogins(ctx, []uuid.UUID{forwardedFromUserID})
	if err != nil {
		return nil, fmt.Errorf("get forwarded author login: %w", err)
	}

	forwardedFrom := &model.ForwardedFrom{
		UserID:   forwardedFromUserID,
		UserName: nameMap[forwardedFromUserID],
	}

	newID := uuid.NewV7()

	msg := &model.Message{
		ID:            newID,
		UserID:        requesterID,
		ChatID:        targetChatID,
		Text:          source.Text,
		CreatedAt:     time.Now(),
		ForwardedFrom: forwardedFrom,
	}

	if err := s.messageRepository.CreateMessage(ctx, msg); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("%w: ID %v", errs.ErrChatNotFound, targetChatID)
		}

		return nil, fmt.Errorf("create forwarded message: %w", err)
	}
	slog.DebugContext(ctx, "message_forwarded", "message_id", msg.ID, "target_chat_id", targetChatID)

	if err := s.publishCreateMessage(ctx, msg); err != nil {
		return nil, err
	}

	return msg, nil
}

func (s *Service) ensureChatMember(ctx context.Context, chatID, userID uuid.UUID) error {
	exists, err := s.chatService.ChatExists(ctx, chatID)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: chat %v", errs.ErrChatNotFound, chatID)
	}

	if _, err := s.chatUserService.GetChatUser(ctx, chatID, userID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Do not reveal whether the chat exists to a non-member.
			return fmt.Errorf("%w: chat %v", errs.ErrChatNotFound, chatID)
		}
		return fmt.Errorf("get user %v in chat %v: %w", userID, chatID, err)
	}

	return nil
}

func (s *Service) publishCreateMessage(ctx context.Context, msg *model.Message) error {
	userIDs := []uuid.UUID{msg.UserID}
	if msg.ReplyTo != nil {
		userIDs = append(userIDs, msg.ReplyTo.UserID)
	}

	nameMap, err := s.chatUserService.GetUserLogins(ctx, userIDs)
	if err != nil {
		return fmt.Errorf("get user logins: %w", err)
	}

	msg.UserName = nameMap[msg.UserID]
	if msg.ReplyTo != nil {
		msg.ReplyTo.UserName = nameMap[msg.ReplyTo.UserID]
	}

	eventPayload := event.CreateMsgEvent{
		MsgID:    msg.ID,
		UserID:   msg.UserID,
		UserName: msg.UserName,
		Text:     msg.Text,
	}
	if msg.ReplyTo != nil {
		eventPayload.ReplyTo = &event.ReplyToMsgEvent{
			MsgID:    msg.ReplyTo.ID,
			UserID:   msg.ReplyTo.UserID,
			UserName: msg.ReplyTo.UserName,
			Text:     msg.ReplyTo.Text,
		}
	}
	if msg.ForwardedFrom != nil {
		eventPayload.ForwardedFrom = &event.ForwardedFromMsgEvent{
			UserID:   msg.ForwardedFrom.UserID,
			UserName: msg.ForwardedFrom.UserName,
		}
	}

	s.dispatcher.Publish(event.Event{
		Type:    event.CreateMsg,
		ChatID:  msg.ChatID,
		Payload: eventPayload,
	})

	return nil
}

func (s *Service) UpdateMessage(ctx context.Context, msgID uuid.UUID, text string, requesterID uuid.UUID) error {
	msg, err := s.messageRepository.GetMessage(ctx, msgID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: ID %v", errs.ErrMsgNotFound, msgID)
		}
		return fmt.Errorf("get message %v to update: %w", msgID, err)
	}

	if msg.UserID != requesterID {
		return fmt.Errorf(
			"%w: user %v has no permission to update message %v",
			errs.ErrForbidden,
			requesterID,
			msgID,
		)
	}

	if msg.ForwardedFrom != nil {
		return fmt.Errorf("%w: forwarded message %v cannot be edited", errs.ErrForbidden, msgID)
	}

	newMsg := &model.Message{
		ID:               msgID,
		UserID:           msg.UserID,
		ChatID:           msg.ChatID,
		Text:             limitText(text, s.textMaxLength),
		CreatedAt:        msg.CreatedAt,
		ReplyToMessageID: msg.ReplyToMessageID,
		ReplyTo:          msg.ReplyTo,
		ForwardedFrom:    msg.ForwardedFrom,
	}

	err = s.messageRepository.UpdateMessage(ctx, newMsg)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: ID %v", errs.ErrMsgNotFound, msgID)
		}
		return fmt.Errorf("update message %v: %w", msgID, err)
	}
	slog.DebugContext(ctx, "message_updated", "message_id", msgID)

	s.dispatcher.Publish(event.Event{
		Type:   event.UpdateMsg,
		ChatID: msg.ChatID,
		Payload: event.UpdateMsgEvent{
			MsgID: msgID,
			Text:  newMsg.Text,
		},
	})

	return nil
}

func (s *Service) DeleteMessage(ctx context.Context, msgID uuid.UUID, requesterID uuid.UUID) error {
	msg, err := s.messageRepository.GetMessage(ctx, msgID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: ID %v", errs.ErrMsgNotFound, msgID)
		}
		return fmt.Errorf("get message %v to delete: %w", msgID, err)
	}

	if msg.UserID == requesterID {
		err = s.messageRepository.DeleteMessage(ctx, msgID)
		if err != nil {
			return fmt.Errorf("delete message %v: %w", msgID, err)
		}
		slog.DebugContext(ctx, "message_deleted", "message_id", msgID)

		return nil
	}

	requester, err := s.chatUserService.GetChatUser(ctx, msg.ChatID, requesterID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Do not reveal whether the chat exists to a non-member.
			return fmt.Errorf("%w: chat %v", errs.ErrChatNotFound, msg.ChatID)
		}
		return fmt.Errorf("get requester %v to delete message: %w", requesterID, err)
	}

	sender, err := s.chatUserService.GetChatUser(ctx, msg.ChatID, msg.UserID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: user ID %v", errs.ErrUserNotFound, msg.UserID)
		}
		return fmt.Errorf("get user %v to delete his message: %w", msg.UserID, err)
	}

	if model.RolePriority[requester.Role] <= model.RolePriority[sender.Role] {
		return fmt.Errorf(
			"%w: user %v has no permission to delete message %v",
			errs.ErrForbidden,
			requesterID,
			msgID,
		)
	}

	err = s.messageRepository.DeleteMessage(ctx, msgID)
	if err != nil {
		return fmt.Errorf("delete message %v: %w", msgID, err)
	}
	slog.DebugContext(ctx, "message_deleted", "message_id", msgID)

	audit.Success(
		ctx,
		"chat.message.deleted",
		slog.Any("actor_id", requesterID),
		slog.Any("chat_id", msg.ChatID),
		slog.Any("target_id", msgID),
		slog.Any("message_id", msgID),
	)

	s.dispatcher.Publish(event.Event{
		Type:   event.DeleteMsg,
		ChatID: msg.ChatID,
		Payload: event.DeleteMsgEvent{
			MsgID: msgID,
		},
	})

	return nil
}

func limitText(s string, maxChars int) string {
	if len(s) <= maxChars {
		return s
	}

	count := 0
	for byteIndex := range s {
		if count == maxChars {
			return s[:byteIndex]
		}
		count++
	}
	return s
}
