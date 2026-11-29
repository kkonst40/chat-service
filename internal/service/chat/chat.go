package chat

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/repository"
	"github.com/kkonst40/chat-service/internal/service/audit"
)

type Service struct {
	chatRepository ChatRepository
	userService    UserService
	dispatcher     Dispatcher
}

type ChatRepository interface {
	GetChat(ctx context.Context, chatID uuid.UUID) (model.Chat, error)
	GetUserChats(ctx context.Context, userID uuid.UUID, filter model.ChatFilter) ([]model.Chat, error)
	CreateGroupChat(ctx context.Context, chat *model.Chat, creatorID uuid.UUID, userIDs []uuid.UUID) error
	CreatePersonalChat(ctx context.Context, chat *model.Chat, userID1, userID2 uuid.UUID) error
	UpdateChatName(ctx context.Context, chatID uuid.UUID, name string) error
	DeleteChat(ctx context.Context, chatID uuid.UUID) error
	DeletePersonalChat(ctx context.Context, userID1, userID2 uuid.UUID) error
	ChatExists(ctx context.Context, chatID uuid.UUID) (bool, error)
}

type UserService interface {
	GetChatUser(ctx context.Context, chatID uuid.UUID, userID uuid.UUID) (model.User, error)
	GetChatUserIDs(ctx context.Context, chatID uuid.UUID) ([]uuid.UUID, error)
	GetUserIDs(ctx context.Context, userLogins []string) (map[string]uuid.UUID, error)
	GetUserLogins(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]string, error)
	GetPersonalChatsInterlocutors(ctx context.Context, userID uuid.UUID) (map[uuid.UUID]uuid.UUID, error)
	AddChatUsers(ctx context.Context, chatID uuid.UUID, userNames []string, requesterID uuid.UUID) error
}

type Dispatcher interface {
	Publish(e event.Event, userIDs ...uuid.UUID)
}

func New(
	chatRepository ChatRepository,
	userService UserService,
	dispatcher Dispatcher,
) *Service {
	service := Service{
		chatRepository: chatRepository,
		userService:    userService,
		dispatcher:     dispatcher,
	}

	return &service
}

func (s *Service) GetChat(ctx context.Context, chatID uuid.UUID) (model.Chat, error) {
	slog.DebugContext(ctx, "chatService.GetChat", "chatID", chatID)

	chat, err := s.chatRepository.GetChat(ctx, chatID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return model.Chat{}, fmt.Errorf("%w: id %v", errs.ErrChatNotFound, chatID)
		}
		return model.Chat{}, fmt.Errorf("get chat %v: %w", chatID, err)
	}
	slog.DebugContext(ctx, "chat retrieved")

	return chat, nil
}

func (s *Service) GetUserChats(ctx context.Context, userID uuid.UUID, filter model.ChatFilter) ([]model.Chat, error) {
	slog.DebugContext(ctx, "chatService.GetUserChats")

	chats, err := s.chatRepository.GetUserChats(ctx, userID, filter)
	if err != nil {
		return nil, fmt.Errorf("get user %v chats: %w", userID, err)
	}
	slog.DebugContext(ctx, "chats retrieved")

	if filter == model.GroupChats {
		return chats, nil
	}

	chatsInterlocutors, err := s.userService.GetPersonalChatsInterlocutors(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user %v chats: %w", userID, err)
	}

	userIDs := make([]uuid.UUID, 0, len(chatsInterlocutors))
	for _, interlocutorID := range chatsInterlocutors {
		userIDs = append(userIDs, interlocutorID)
	}

	logins, err := s.userService.GetUserLogins(ctx, userIDs)
	if err != nil {
		return nil, fmt.Errorf("get user %v chats: %w", userID, err)
	}

	for i := range chats {
		if !chats[i].IsGroup {
			chats[i].Name = logins[chatsInterlocutors[chats[i].ID]]
		}
	}

	return chats, nil
}

func (s *Service) CreateGroupChat(ctx context.Context, name string, userNames []string, requesterID uuid.UUID) (model.Chat, error) {
	slog.DebugContext(ctx, "chatService.CreateChat")

	newID, err := uuid.NewV7()
	if err != nil {
		return model.Chat{}, fmt.Errorf("%w: generating uuid: %w", errs.ErrInternal, err)
	}

	chat := model.Chat{
		ID:            newID,
		Name:          name,
		IsGroup:       true,
		LastMessageAt: time.Now(),
	}

	userIDsMap, err := s.userService.GetUserIDs(ctx, userNames)
	if err != nil {
		return model.Chat{}, fmt.Errorf("get user IDs before create chat: %w", err)
	}

	userIDs := make([]uuid.UUID, 0, len(userIDsMap))
	for _, userName := range userNames {
		userID, ok := userIDsMap[userName]
		if ok {
			userIDs = append(userIDs, userID)
		}
	}

	err = s.chatRepository.CreateGroupChat(ctx, &chat, requesterID, userIDs)
	if err != nil {
		return model.Chat{}, fmt.Errorf("create chat: %w", err)
	}
	slog.DebugContext(ctx, "chat created")

	audit.Success(
		ctx,
		"chat.created",
		"actor_id", requesterID,
		"chat_id", chat.ID,
		"target_ids", userIDs,
	)

	// The repository already inserted the creator and all initial participants.
	// Calling AddChatUsers here would re-run its authorization/limit checks after
	// the chat was committed and could turn a successful creation into an error.
	s.dispatcher.Publish(event.Event{
		Type:   event.CreateChat,
		ChatID: newID,
		Payload: event.CreateChatEvent{
			Name: name,
		},
	})

	return chat, nil
}

func (s *Service) CreatePersonalChat(ctx context.Context, userID1 uuid.UUID, userName2 string) (model.Chat, error) {
	slog.DebugContext(ctx, "chatService.CreatePersonalChat", "user_id", userID1)

	newID, err := uuid.NewV7()
	if err != nil {
		return model.Chat{}, fmt.Errorf("%w: generating uuid: %w", errs.ErrInternal, err)
	}

	chat := model.Chat{
		ID:            newID,
		Name:          "",
		IsGroup:       false,
		LastMessageAt: time.Now(),
	}

	idMap, err := s.userService.GetUserIDs(ctx, []string{userName2})
	if err != nil {
		return model.Chat{}, fmt.Errorf("create personal chat: %w", err)
	}

	userID2, ok := idMap[userName2]
	if !ok {
		return model.Chat{}, fmt.Errorf("%w: user name '%s'", errs.ErrUserNotFound, userName2)
	}

	err = s.chatRepository.CreatePersonalChat(ctx, &chat, userID1, userID2)
	if err != nil {
		return model.Chat{}, fmt.Errorf("create personal chat: %w", err)
	}
	slog.DebugContext(ctx, "personal chat created")

	audit.Success(
		ctx,
		"chat.created",
		"actor_id", userID1,
		"chat_id", chat.ID,
		"target_id", userID2,
	)

	s.dispatcher.Publish(event.Event{
		Type:   event.CreateChat,
		ChatID: newID,
		Payload: event.CreateChatEvent{
			Name: "",
		},
	})

	return chat, nil
}

func (s *Service) UpdateChatName(ctx context.Context, chatID uuid.UUID, name string, requesterID uuid.UUID) error {
	slog.DebugContext(ctx, "chatService.UpdateChatName", "chatID", chatID)

	if err := s.authorizeChat(ctx, chatID, requesterID, model.Admin); err != nil {
		return err
	}

	err := s.chatRepository.UpdateChatName(ctx, chatID, name)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: ID %v", errs.ErrChatNotFound, chatID)
		}
		return fmt.Errorf("update chat %v name: %w", chatID, err)
	}
	slog.DebugContext(ctx, "chat name updated")

	audit.Success(
		ctx,
		"chat.renamed",
		"actor_id", requesterID,
		"chat_id", chatID,
		"target_id", chatID,
	)

	s.dispatcher.Publish(event.Event{
		Type:   event.UpdateChat,
		ChatID: chatID,
		Payload: event.UpdateChatEvent{
			Name: name,
		},
	})

	return nil
}

func (s *Service) DeleteChat(ctx context.Context, chatID uuid.UUID, requesterID uuid.UUID) error {
	slog.DebugContext(ctx, "chatService.DeleteChat", "chatID", chatID)

	if err := s.authorizeChat(ctx, chatID, requesterID, model.Owner); err != nil {
		return err
	}

	userIDs, err := s.userService.GetChatUserIDs(ctx, chatID)
	if err != nil {
		return fmt.Errorf("get chat %v user ids: %w", chatID, err)
	}

	err = s.chatRepository.DeleteChat(ctx, chatID)
	if err != nil {
		return fmt.Errorf("delete chat %v: %w", chatID, err)
	}
	slog.DebugContext(ctx, "chat deleted")

	audit.Success(
		ctx,
		"chat.deleted",
		"actor_id", requesterID,
		"chat_id", chatID,
		"target_ids", userIDs,
	)

	s.dispatcher.Publish(event.Event{
		Type:    event.DeleteChat,
		ChatID:  chatID,
		Payload: event.DeleteChatEvent{},
	}, userIDs...)

	return nil
}

func (s *Service) authorizeChat(ctx context.Context, chatID, requesterID uuid.UUID, minRole model.Role) error {
	if _, err := s.chatRepository.GetChat(ctx, chatID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: ID %v", errs.ErrChatNotFound, chatID)
		}
		return fmt.Errorf("get chat %v: %w", chatID, err)
	}

	requester, err := s.userService.GetChatUser(ctx, chatID, requesterID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Do not reveal whether the chat exists to a non-member.
			return fmt.Errorf(
				"%w: user %v is not in chat %v",
				errs.ErrChatNotFound,
				requesterID,
				chatID,
			)
		}
		return fmt.Errorf("get chat %v user %v: %w", chatID, requesterID, err)
	}

	if model.UserPriority[requester.Role] < model.UserPriority[minRole] {
		return fmt.Errorf(
			"%w: user %v has no permission in chat %v",
			errs.ErrForbidden,
			requesterID,
			chatID,
		)
	}

	return nil
}

func (s *Service) ChatExists(ctx context.Context, chatID uuid.UUID) bool {
	exists, err := s.chatRepository.ChatExists(ctx, chatID)
	if err != nil {
		return false
	}

	return exists
}
