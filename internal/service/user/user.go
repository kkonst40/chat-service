package user

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"

	"github.com/google/uuid"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/repository"
	"github.com/kkonst40/chat-service/internal/service/audit"
)

const (
	maxChatUsers   = 100
	maxUsersPerAdd = 50
)

type Service struct {
	userRepository UserRepository
	chatRepository ChatRepository
	dispatcher     Dispatcher
	ssoClient      SSOClient
	loginCache     UserLoginCache
}

type UserLoginCache interface {
	GetUserLogins(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]string, error)
	SetUserLogins(ctx context.Context, logins map[uuid.UUID]string) error
}

type UserRepository interface {
	GetChatUser(ctx context.Context, chatID, userID uuid.UUID) (model.User, error)
	GetChatUsers(ctx context.Context, chatID uuid.UUID) ([]model.User, error)
	GetChatUserIDs(ctx context.Context, chatID uuid.UUID) ([]uuid.UUID, error)
	GetPersonalChatsInterlocutors(ctx context.Context, userID uuid.UUID) (map[uuid.UUID]uuid.UUID, error)
	AddChatUsers(ctx context.Context, chatID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error)
	DeleteChatUser(ctx context.Context, chatID uuid.UUID, userID uuid.UUID) error
	UpdateUserRole(ctx context.Context, chatID, userID uuid.UUID, newRole model.Role) error
	UserInChat(ctx context.Context, chatID, userID uuid.UUID) (bool, error)
}

type ChatRepository interface {
	GetChat(ctx context.Context, chatID uuid.UUID) (model.Chat, error)
}

type SSOClient interface {
	ExistMany(ctx context.Context, userIDs []uuid.UUID) ([]uuid.UUID, error)
	GetUsersLogins(ctx context.Context, userIDs []uuid.UUID) ([]model.UserInfo, error)
	GetUsersIDs(ctx context.Context, userLogins []string) ([]model.UserInfo, error)
}

type Dispatcher interface {
	Publish(e event.Event, userIDs ...uuid.UUID)
}

func New(
	userRepository UserRepository,
	chatRepository ChatRepository,
	dispatcher Dispatcher,
	ssoClient SSOClient,
	loginCache UserLoginCache,
) *Service {
	return &Service{
		userRepository: userRepository,
		chatRepository: chatRepository,
		dispatcher:     dispatcher,
		ssoClient:      ssoClient,
		loginCache:     loginCache,
	}
}

func (s *Service) GetChatUser(ctx context.Context, chatID, userID uuid.UUID) (model.User, error) {
	//??
	return s.userRepository.GetChatUser(ctx, chatID, userID)
}

func (s *Service) GetChatUsers(ctx context.Context, chatID uuid.UUID, requesterID uuid.UUID) ([]model.User, error) {
	slog.DebugContext(ctx, "userService.GetChatUsers", "chatID", chatID)

	if _, err := s.chatRepository.GetChat(ctx, chatID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, fmt.Errorf("%w: ID %v", errs.ErrChatNotFound, chatID)
		}
		return nil, fmt.Errorf("get chat %v: %w", chatID, err)
	}

	if _, err := s.userRepository.GetChatUser(ctx, chatID, requesterID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Do not reveal whether the chat exists to a non-member.
			return nil, fmt.Errorf(
				"%w: user %v is not in chat %v",
				errs.ErrChatNotFound,
				requesterID,
				chatID,
			)
		}
		return nil, fmt.Errorf("get requester %v in chat %v: %w", requesterID, chatID, err)
	}

	user, err := s.userRepository.GetChatUsers(ctx, chatID)
	if err != nil {
		return nil, fmt.Errorf("get chat %v users: %w", chatID, err)
	}
	slog.DebugContext(ctx, "chat users retrieved")

	return user, nil
}

func (s *Service) GetChatUserIDs(ctx context.Context, chatID uuid.UUID) ([]uuid.UUID, error) {
	slog.DebugContext(ctx, "userService.GetChatUserIDs", "chatID", chatID)

	userIDs, err := s.userRepository.GetChatUserIDs(ctx, chatID)
	if err != nil {
		return nil, fmt.Errorf("get chat %v user ids: %w", chatID, err)
	}
	slog.DebugContext(ctx, "chat user ids retrieved")

	return userIDs, nil
}

func (s *Service) AddChatUsers(ctx context.Context, chatID uuid.UUID, userNames []string, requesterID uuid.UUID) error {
	slog.DebugContext(ctx, "userService.AddChatUsers", "chatID", chatID)

	chat, err := s.chatRepository.GetChat(ctx, chatID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: ID %v", errs.ErrChatNotFound, chatID)
		}
		return fmt.Errorf("get chat %v before adding users: %w", chatID, err)
	}

	requester, err := s.userRepository.GetChatUser(ctx, chatID, requesterID)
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
		return fmt.Errorf("get requester %v before adding users: %w", requesterID, err)
	}

	if model.UserPriority[requester.Role] < model.UserPriority[model.Admin] {
		return fmt.Errorf(
			"%w: user %v has no permission to add users to chat %v",
			errs.ErrForbidden,
			requesterID,
			chatID,
		)
	}

	if !chat.IsGroup {
		return fmt.Errorf("%w: cannot add users to a personal chat", errs.ErrInvalidRequest)
	}

	names, err := normalizeUserNames(userNames)
	if err != nil {
		return err
	}

	userIDsMap, err := s.GetUserIDs(ctx, names)
	if err != nil {
		return fmt.Errorf("get user IDs before add to chat %v: %w", chatID, err)
	}

	missingNames := make([]string, 0)
	for _, name := range names {
		if _, ok := userIDsMap[name]; !ok {
			missingNames = append(missingNames, name)
		}
	}
	if len(missingNames) > 0 {
		return fmt.Errorf("%w: unknown user names: %s", errs.ErrUserNotFound, strings.Join(missingNames, ", "))
	}

	existingUsers, err := s.userRepository.GetChatUsers(ctx, chatID)
	if err != nil {
		return fmt.Errorf("get chat %v users before add: %w", chatID, err)
	}

	existingIDs := make(map[uuid.UUID]struct{}, len(existingUsers))
	recipientIDs := make([]uuid.UUID, 0, len(existingUsers)+len(names))
	for _, user := range existingUsers {
		existingIDs[user.ID] = struct{}{}
		recipientIDs = append(recipientIDs, user.ID)
	}

	toAdd := make([]uuid.UUID, 0, len(names))
	loginByID := make(map[uuid.UUID]string, len(names))
	seenIDs := make(map[uuid.UUID]struct{}, len(names))
	for _, name := range names {
		userID := userIDsMap[name]
		loginByID[userID] = name

		if userID == requesterID {
			continue
		}
		if _, ok := existingIDs[userID]; ok {
			continue
		}
		if _, ok := seenIDs[userID]; ok {
			continue
		}

		seenIDs[userID] = struct{}{}
		toAdd = append(toAdd, userID)
	}

	// Adding an existing participant or the requester is an idempotent no-op.
	if len(toAdd) == 0 {
		return nil
	}

	if len(toAdd) > maxUsersPerAdd {
		return fmt.Errorf(
			"%w: cannot add more than %d users at once",
			errs.ErrInvalidRequest,
			maxUsersPerAdd,
		)
	}

	if len(existingUsers)+len(toAdd) > maxChatUsers {
		return fmt.Errorf(
			"%w: chat %v cannot have more than %d users",
			errs.ErrConflict,
			chatID,
			maxChatUsers,
		)
	}

	requesterLogins, err := s.GetUserLogins(ctx, []uuid.UUID{requesterID})
	if err != nil {
		return fmt.Errorf("get requester %v login before adding users: %w", requesterID, err)
	}

	addedUserIDs, err := s.userRepository.AddChatUsers(ctx, chatID, toAdd)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: ID %v", errs.ErrChatNotFound, chatID)
		}
		return fmt.Errorf("add chat %v users: %w", chatID, err)
	}
	slog.DebugContext(ctx, "chat users added")

	recipientIDs = append(recipientIDs, toAdd...)

	for _, addedUserID := range addedUserIDs {
		s.dispatcher.Publish(event.Event{
			Type:   event.CreateChatUser,
			ChatID: chatID,
			Payload: event.CreateUserEvent{
				UserID:      requesterID,
				UserName:    requesterLogins[requesterID],
				NewUserID:   addedUserID,
				NewUserName: loginByID[addedUserID],
			},
		}, recipientIDs...)
	}

	if len(addedUserIDs) > 0 {
		audit.Success(
			ctx,
			"chat.user.added",
			"actor_id", requesterID,
			"chat_id", chatID,
			"target_ids", addedUserIDs,
		)
	}

	return nil
}

func normalizeUserNames(userNames []string) ([]string, error) {
	if len(userNames) == 0 {
		return nil, fmt.Errorf("%w: user names are required", errs.ErrInvalidRequest)
	}

	names := make([]string, 0, len(userNames))
	seen := make(map[string]struct{}, len(userNames))
	for _, rawName := range userNames {
		name := strings.TrimSpace(rawName)
		if name == "" {
			return nil, fmt.Errorf("%w: empty user name", errs.ErrInvalidRequest)
		}
		if _, ok := seen[name]; ok {
			continue
		}

		seen[name] = struct{}{}
		names = append(names, name)
	}

	return names, nil
}

func (s *Service) DeleteChatUser(ctx context.Context, chatID uuid.UUID, userID uuid.UUID, requesterID uuid.UUID) error {
	slog.DebugContext(ctx, "userService.DeleteChatUser", "chatID", chatID)

	chat, err := s.chatRepository.GetChat(ctx, chatID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: ID %v", errs.ErrChatNotFound, chatID)
		}
		return fmt.Errorf("get chat %v before deleting user: %w", chatID, err)
	}

	requester, err := s.userRepository.GetChatUser(ctx, chatID, requesterID)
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
		return fmt.Errorf("get requester %v to perform delete: %w", requesterID, err)
	}

	if userID == requesterID {
		if !chat.IsGroup {
			// A personal chat cannot be left by one participant; use chat deletion.
			// This is a safe interim policy until the product decides whether
			// leaving should delete the personal chat for both participants.
			return fmt.Errorf(
				"%w: personal chat cannot be left; delete the chat instead",
				errs.ErrConflict,
			)
		}

		if requester.Role == model.Owner {
			owners, err := s.countChatOwners(ctx, chatID)
			if err != nil {
				return err
			}
			if owners <= 1 {
				return fmt.Errorf(
					"%w: OWNER_MUST_TRANSFER: chat %v must keep at least one owner",
					errs.ErrConflict,
					chatID,
				)
			}
		}

		return s.deleteChatUserAndPublish(ctx, chatID, userID, requesterID)
	}

	user, err := s.userRepository.GetChatUser(ctx, chatID, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: user ID %v, chat ID %v", errs.ErrUserNotFound, userID, chatID)
		}
		return fmt.Errorf("get user %v to delete: %w", userID, err)
	}

	if model.UserPriority[requester.Role] <= model.UserPriority[user.Role] {
		return fmt.Errorf(
			"%w: user %v has no permission to delete user %v from chat %v",
			errs.ErrForbidden,
			requesterID,
			userID,
			chatID,
		)
	}

	return s.deleteChatUserAndPublish(ctx, chatID, userID, requesterID)
}

func (s *Service) countChatOwners(ctx context.Context, chatID uuid.UUID) (int, error) {
	users, err := s.userRepository.GetChatUsers(ctx, chatID)
	if err != nil {
		return 0, fmt.Errorf("get chat %v users: %w", chatID, err)
	}

	owners := 0
	for _, user := range users {
		if user.Role == model.Owner {
			owners++
		}
	}

	return owners, nil
}

func (s *Service) deleteChatUserAndPublish(ctx context.Context, chatID, userID, requesterID uuid.UUID) error {
	userIDs, err := s.userRepository.GetChatUserIDs(ctx, chatID)
	if err != nil {
		return fmt.Errorf("get chat %v user ids before delete: %w", chatID, err)
	}
	// The deleted user must receive the event too, so the recipient list is
	// captured before deletion and passed explicitly.
	userIDs = appendUniqueUserID(userIDs, userID)
	userIDs = appendUniqueUserID(userIDs, requesterID)

	logins, err := s.GetUserLogins(ctx, []uuid.UUID{requesterID, userID})
	if err != nil {
		return fmt.Errorf("get user logins before delete from chat %v: %w", chatID, err)
	}

	err = s.userRepository.DeleteChatUser(ctx, chatID, userID)
	if err != nil {
		if errors.Is(err, repository.ErrLastOwner) {
			return fmt.Errorf(
				"%w: OWNER_MUST_TRANSFER: chat %v must keep at least one owner",
				errs.ErrConflict,
				chatID,
			)
		}
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: user ID %v, chat ID %v", errs.ErrUserNotFound, userID, chatID)
		}
		return fmt.Errorf("delete user %v from chat %v: %w", userID, chatID, err)
	}
	slog.DebugContext(ctx, "user deleted")

	s.dispatcher.Publish(event.Event{
		Type:   event.DeleteChatUser,
		ChatID: chatID,
		Payload: event.DeleteUserEvent{
			UserID:          requesterID,
			UserName:        logins[requesterID],
			DeletedUserID:   userID,
			DeletedUserName: logins[userID],
		},
	}, userIDs...)

	audit.Success(
		ctx,
		"chat.user.removed",
		"actor_id", requesterID,
		"chat_id", chatID,
		"target_id", userID,
	)

	return nil
}

func appendUniqueUserID(userIDs []uuid.UUID, userID uuid.UUID) []uuid.UUID {
	for _, id := range userIDs {
		if id == userID {
			return userIDs
		}
	}

	return append(userIDs, userID)
}

func (s *Service) UpdateUserRole(ctx context.Context, chatID, userID uuid.UUID, newRole model.Role, requesterID uuid.UUID) error {
	slog.DebugContext(ctx, "userService.UpdateUserRole", "chatID", chatID, "chatUserID", userID, "role", newRole)

	if _, ok := model.UserPriority[newRole]; !ok {
		return fmt.Errorf("%w: role name", errs.ErrInvalidRequest)
	}

	requester, err := s.userRepository.GetChatUser(ctx, chatID, requesterID)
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
		return fmt.Errorf("get requester %v to perform role update: %w", requesterID, err)
	}

	if userID == requesterID {
		return fmt.Errorf("%w: cannot change own role", errs.ErrForbidden)
	}

	user, err := s.userRepository.GetChatUser(ctx, chatID, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: user ID %v, chat ID %v", errs.ErrUserNotFound, userID, chatID)
		}
		return fmt.Errorf("get user %v to update: %w", userID, err)
	}

	if model.UserPriority[requester.Role] <= model.UserPriority[user.Role] {
		return fmt.Errorf(
			"%w: user %v has no permission to update user %v role",
			errs.ErrForbidden,
			requesterID,
			userID,
		)
	}

	if model.UserPriority[newRole] > model.UserPriority[requester.Role] {
		return fmt.Errorf(
			"%w: user %v cannot grant role %v",
			errs.ErrForbidden,
			requesterID,
			newRole,
		)
	}

	oldRole := user.Role
	err = s.userRepository.UpdateUserRole(ctx, chatID, userID, newRole)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return fmt.Errorf("%w: user ID %v, chat ID %v", errs.ErrUserNotFound, userID, chatID)
		}
		return fmt.Errorf("update user %v role (to %v) in chat %v: %w", userID, newRole, chatID, err)
	}
	slog.DebugContext(ctx, "user role updated")

	audit.Success(
		ctx,
		"chat.user.role_changed",
		"actor_id", requesterID,
		"chat_id", chatID,
		"target_id", userID,
		"old_role", oldRole,
		"new_role", newRole,
	)

	return nil
}

func (s *Service) HasPermission(ctx context.Context, chatID, requesterID uuid.UUID, role model.Role) bool {
	requester, err := s.GetChatUser(ctx, chatID, requesterID)
	if err != nil {
		return false
	}

	if model.UserPriority[requester.Role] < model.UserPriority[role] {
		return false
	}

	return true
}

func (s *Service) UserInChat(ctx context.Context, chatID, userID uuid.UUID) bool {
	result, err := s.userRepository.UserInChat(ctx, chatID, userID)
	if err != nil {
		return false
	}

	return result
}

func (s *Service) GetPersonalChatsInterlocutors(ctx context.Context, userID uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	chatsInterlocutors, err := s.userRepository.GetPersonalChatsInterlocutors(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get personal chats interlocutors IDs of user %v: %w", userID, err)
	}

	return chatsInterlocutors, nil
}

func (s *Service) existMany(ctx context.Context, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	IDs, err := s.ssoClient.ExistMany(ctx, userIDs)
	if err != nil {
		return nil, fmt.Errorf(
			"%w: sso service (ExistMany): %w",
			errs.ErrExternalService,
			err,
		)
	}

	return IDs, nil
}

func (s *Service) GetUserLogins(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	userIDs = unique(userIDs)
	result := make(map[uuid.UUID]string, len(userIDs))

	if s.loginCache == nil {
		userInfos, err := s.ssoClient.GetUsersLogins(ctx, userIDs)
		if err != nil {
			return nil, fmt.Errorf("%w: sso service (GetUsersLogins): %w", errs.ErrExternalService, err)
		}

		for _, userInfo := range userInfos {
			result[userInfo.ID] = userInfo.Login
		}

		return result, nil
	}

	cachedLogins, err := s.loginCache.GetUserLogins(ctx, userIDs)
	if err != nil {
		slog.WarnContext(ctx, "user_login_cache_get_failed", "error", err)
		cachedLogins = map[uuid.UUID]string{}
	}

	slog.DebugContext(ctx, "got logins from cache")

	maps.Copy(result, cachedLogins)

	missingIDs := make([]uuid.UUID, 0, len(userIDs))
	for _, id := range userIDs {
		if _, ok := cachedLogins[id]; !ok {
			missingIDs = append(missingIDs, id)
		}
	}

	if len(missingIDs) == 0 {
		return result, nil
	}

	userInfos, err := s.ssoClient.GetUsersLogins(ctx, missingIDs)
	if err != nil {
		return nil, fmt.Errorf("%w: sso service (GetUsersLogins): %w", errs.ErrExternalService, err)
	}

	toCache := make(map[uuid.UUID]string, len(userInfos))
	for _, userInfo := range userInfos {
		result[userInfo.ID] = userInfo.Login
		toCache[userInfo.ID] = userInfo.Login
	}

	if err := s.loginCache.SetUserLogins(ctx, toCache); err != nil {
		slog.WarnContext(ctx, "user_login_cache_set_failed", "error", err)
	}

	return result, nil
}

func (s *Service) GetUserIDs(ctx context.Context, userLogins []string) (map[string]uuid.UUID, error) {
	userLogins = unique(userLogins)
	result := make(map[string]uuid.UUID, len(userLogins))

	userInfos, err := s.ssoClient.GetUsersIDs(ctx, userLogins)
	if err != nil {
		return nil, fmt.Errorf("%w: sso service (GetUsersIDs): %w", errs.ErrExternalService, err)
	}

	for _, userInfo := range userInfos {
		result[userInfo.Login] = userInfo.ID
	}
	return result, nil
}

func unique[T comparable](values []T) []T {
	uniqueValues := make(map[T]struct{})
	for _, value := range values {
		uniqueValues[value] = struct{}{}
	}

	result := make([]T, 0, len(uniqueValues))
	for value := range uniqueValues {
		result = append(result, value)
	}

	return result
}
