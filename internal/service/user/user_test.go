package user

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/repository"
	"github.com/kkonst40/chat-service/internal/service/logger"
)

type userKey struct {
	chatID uuid.UUID
	userID uuid.UUID
}

type fakeUserRepository struct {
	users map[userKey]model.User

	addUsersCalls  int
	addedUserIDs   []uuid.UUID
	addUsersErr    error
	deleteCalls    int
	deleteUserErr  error
	updateRoleCall int
	updatedRole    model.Role
	updateRoleErr  error
}

func newFakeUserRepository(users ...model.User) *fakeUserRepository {
	repo := &fakeUserRepository{
		users: make(map[userKey]model.User, len(users)),
	}
	for _, user := range users {
		repo.users[userKey{chatID: user.ChatID, userID: user.ID}] = user
	}

	return repo
}

func (r *fakeUserRepository) GetChatUser(_ context.Context, chatID, userID uuid.UUID) (model.User, error) {
	user, ok := r.users[userKey{chatID: chatID, userID: userID}]
	if !ok {
		return model.User{}, repository.ErrNotFound
	}

	return user, nil
}

func (r *fakeUserRepository) GetChatUsers(_ context.Context, chatID uuid.UUID) ([]model.User, error) {
	users := make([]model.User, 0)
	for key, user := range r.users {
		if key.chatID == chatID {
			users = append(users, user)
		}
	}

	return users, nil
}

func (r *fakeUserRepository) GetChatUserIDs(_ context.Context, chatID uuid.UUID) ([]uuid.UUID, error) {
	userIDs := make([]uuid.UUID, 0)
	for key := range r.users {
		if key.chatID == chatID {
			userIDs = append(userIDs, key.userID)
		}
	}

	return userIDs, nil
}

func (r *fakeUserRepository) GetPersonalChatsInterlocutors(context.Context, uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	return map[uuid.UUID]uuid.UUID{}, nil
}

func (r *fakeUserRepository) AddChatUsers(_ context.Context, chatID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	r.addUsersCalls++
	if r.addUsersErr != nil {
		return nil, r.addUsersErr
	}

	addedIDs := make([]uuid.UUID, 0, len(userIDs))
	for _, userID := range userIDs {
		key := userKey{chatID: chatID, userID: userID}
		if _, ok := r.users[key]; ok {
			continue
		}
		r.users[key] = model.User{ID: userID, ChatID: chatID, Role: model.Common}
		addedIDs = append(addedIDs, userID)
	}
	r.addedUserIDs = addedIDs

	return addedIDs, nil
}

func (r *fakeUserRepository) DeleteChatUser(_ context.Context, chatID, userID uuid.UUID) error {
	r.deleteCalls++
	if r.deleteUserErr != nil {
		return r.deleteUserErr
	}

	key := userKey{chatID: chatID, userID: userID}
	if _, ok := r.users[key]; !ok {
		return repository.ErrNotFound
	}
	delete(r.users, key)

	return nil
}

func (r *fakeUserRepository) UpdateUserRole(_ context.Context, chatID, userID uuid.UUID, newRole model.Role) error {
	r.updateRoleCall++
	if r.updateRoleErr != nil {
		return r.updateRoleErr
	}

	key := userKey{chatID: chatID, userID: userID}
	user, ok := r.users[key]
	if !ok {
		return repository.ErrNotFound
	}
	user.Role = newRole
	r.users[key] = user
	r.updatedRole = newRole

	return nil
}

func (r *fakeUserRepository) UserInChat(_ context.Context, chatID, userID uuid.UUID) (bool, error) {
	_, ok := r.users[userKey{chatID: chatID, userID: userID}]

	return ok, nil
}

type fakeChatRepository struct {
	chats map[uuid.UUID]model.Chat
}

func newFakeChatRepository(chats ...model.Chat) *fakeChatRepository {
	repo := &fakeChatRepository{
		chats: make(map[uuid.UUID]model.Chat, len(chats)),
	}
	for _, chat := range chats {
		repo.chats[chat.ID] = chat
	}

	return repo
}

func (r *fakeChatRepository) GetChat(_ context.Context, chatID uuid.UUID) (model.Chat, error) {
	chat, ok := r.chats[chatID]
	if !ok {
		return model.Chat{}, repository.ErrNotFound
	}

	return chat, nil
}

type fakeSSOClient struct {
	idsByLogin map[string]uuid.UUID
	loginsByID map[uuid.UUID]string
	err        error
}

func newFakeSSOClient(logins map[uuid.UUID]string) *fakeSSOClient {
	idsByLogin := make(map[string]uuid.UUID, len(logins))
	for id, login := range logins {
		idsByLogin[login] = id
	}

	return &fakeSSOClient{
		idsByLogin: idsByLogin,
		loginsByID: logins,
	}
}

func (c *fakeSSOClient) ExistMany(_ context.Context, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	if c.err != nil {
		return nil, c.err
	}

	return userIDs, nil
}

func (c *fakeSSOClient) GetUsersLogins(_ context.Context, userIDs []uuid.UUID) ([]model.UserInfo, error) {
	if c.err != nil {
		return nil, c.err
	}

	result := make([]model.UserInfo, 0, len(userIDs))
	for _, userID := range userIDs {
		if login, ok := c.loginsByID[userID]; ok {
			result = append(result, model.UserInfo{ID: userID, Login: login})
		}
	}

	return result, nil
}

func (c *fakeSSOClient) GetUsersIDs(_ context.Context, userLogins []string) ([]model.UserInfo, error) {
	if c.err != nil {
		return nil, c.err
	}

	result := make([]model.UserInfo, 0, len(userLogins))
	for _, login := range userLogins {
		if userID, ok := c.idsByLogin[login]; ok {
			result = append(result, model.UserInfo{ID: userID, Login: login})
		}
	}

	return result, nil
}

type publishedEvent struct {
	event   event.Event
	userIDs []uuid.UUID
}

type fakeDispatcher struct {
	events         []publishedEvent
	panicOnPublish bool
}

func (d *fakeDispatcher) Publish(e event.Event, userIDs ...uuid.UUID) {
	if d.panicOnPublish {
		panic("publish panic")
	}

	d.events = append(d.events, publishedEvent{event: e, userIDs: append([]uuid.UUID(nil), userIDs...)})
}

func TestUpdateUserRoleMatrix(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000001")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000002")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000003")

	tests := []struct {
		name          string
		requesterRole model.Role
		targetRole    model.Role
		newRole       model.Role
		wantErr       error
		wantUpdated   bool
	}{
		{
			name:          "common cannot grant admin",
			requesterRole: model.Common,
			targetRole:    model.Common,
			newRole:       model.Admin,
			wantErr:       errs.ErrForbidden,
		},
		{
			name:          "common cannot grant owner",
			requesterRole: model.Common,
			targetRole:    model.Common,
			newRole:       model.Owner,
			wantErr:       errs.ErrForbidden,
		},
		{
			name:          "admin can grant admin",
			requesterRole: model.Admin,
			targetRole:    model.Common,
			newRole:       model.Admin,
			wantUpdated:   true,
		},
		{
			name:          "admin cannot grant owner",
			requesterRole: model.Admin,
			targetRole:    model.Common,
			newRole:       model.Owner,
			wantErr:       errs.ErrForbidden,
		},
		{
			name:          "admin cannot change another admin",
			requesterRole: model.Admin,
			targetRole:    model.Admin,
			newRole:       model.Common,
			wantErr:       errs.ErrForbidden,
		},
		{
			name:          "owner can grant owner to common",
			requesterRole: model.Owner,
			targetRole:    model.Common,
			newRole:       model.Owner,
			wantUpdated:   true,
		},
		{
			name:          "owner can grant owner to admin",
			requesterRole: model.Owner,
			targetRole:    model.Admin,
			newRole:       model.Owner,
			wantUpdated:   true,
		},
		{
			name:          "owner can demote admin to common",
			requesterRole: model.Owner,
			targetRole:    model.Admin,
			newRole:       model.Common,
			wantUpdated:   true,
		},
		{
			name:          "owner cannot change another owner",
			requesterRole: model.Owner,
			targetRole:    model.Owner,
			newRole:       model.Common,
			wantErr:       errs.ErrForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeUserRepository(
				model.User{ID: requesterID, ChatID: chatID, Role: tt.requesterRole},
				model.User{ID: targetID, ChatID: chatID, Role: tt.targetRole},
			)
			service := New(repo, nil, nil, nil, nil)

			err := service.UpdateUserRole(context.Background(), chatID, targetID, tt.newRole, requesterID)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if repo.updateRoleCall != 0 {
					t.Fatalf("UpdateUserRole was called %d times, want 0", repo.updateRoleCall)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.wantUpdated {
				t.Fatal("test case does not expect an update")
			}
			if repo.updateRoleCall != 1 {
				t.Fatalf("UpdateUserRole was called %d times, want 1", repo.updateRoleCall)
			}
			if repo.updatedRole != tt.newRole {
				t.Fatalf("updated role = %v, want %v", repo.updatedRole, tt.newRole)
			}
		})
	}
}

func TestUpdateUserRoleRejectsSelfChange(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000001")
	userID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000002")

	repo := newFakeUserRepository(model.User{ID: userID, ChatID: chatID, Role: model.Owner})
	service := New(repo, nil, nil, nil, nil)

	err := service.UpdateUserRole(context.Background(), chatID, userID, model.Common, userID)
	if !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("error = %v, want %v", err, errs.ErrForbidden)
	}
	if repo.updateRoleCall != 0 {
		t.Fatalf("UpdateUserRole was called %d times, want 0", repo.updateRoleCall)
	}
}

func TestUpdateUserRoleRejectsInvalidRole(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000001")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000002")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000003")

	repo := newFakeUserRepository(
		model.User{ID: requesterID, ChatID: chatID, Role: model.Owner},
		model.User{ID: targetID, ChatID: chatID, Role: model.Common},
	)
	service := New(repo, nil, nil, nil, nil)

	err := service.UpdateUserRole(context.Background(), chatID, targetID, model.Role("superadmin"), requesterID)
	if !errors.Is(err, errs.ErrInvalidRequest) {
		t.Fatalf("error = %v, want %v", err, errs.ErrInvalidRequest)
	}
	if repo.updateRoleCall != 0 {
		t.Fatalf("UpdateUserRole was called %d times, want 0", repo.updateRoleCall)
	}
}

func TestUpdateUserRoleMapsMissingRequesterToNotFound(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000001")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000002")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000003")

	repo := newFakeUserRepository(model.User{ID: targetID, ChatID: chatID, Role: model.Common})
	service := New(repo, nil, nil, nil, nil)

	err := service.UpdateUserRole(context.Background(), chatID, targetID, model.Admin, requesterID)
	if !errors.Is(err, errs.ErrChatNotFound) {
		t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
	}
	if repo.updateRoleCall != 0 {
		t.Fatalf("UpdateUserRole was called %d times, want 0", repo.updateRoleCall)
	}
}

func TestUpdateUserRoleMapsMissingTargetToNotFound(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000001")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000002")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000003")

	repo := newFakeUserRepository(model.User{ID: requesterID, ChatID: chatID, Role: model.Owner})
	service := New(repo, nil, nil, nil, nil)

	err := service.UpdateUserRole(context.Background(), chatID, targetID, model.Admin, requesterID)
	if !errors.Is(err, errs.ErrUserNotFound) {
		t.Fatalf("error = %v, want %v", err, errs.ErrUserNotFound)
	}
	if repo.updateRoleCall != 0 {
		t.Fatalf("UpdateUserRole was called %d times, want 0", repo.updateRoleCall)
	}
}

func newChatUserTestService(
	chat model.Chat,
	users []model.User,
	ssoClient *fakeSSOClient,
) (*Service, *fakeUserRepository, *fakeDispatcher) {
	repo := newFakeUserRepository(users...)
	dispatcher := &fakeDispatcher{}
	service := New(repo, newFakeChatRepository(chat), dispatcher, ssoClient, nil)

	return service, repo, dispatcher
}

func containsID(ids []uuid.UUID, target uuid.UUID) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}

	return false
}

func captureUserAuditLogger(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	log, err := logger.New("prod", &buf)
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}

	previous := slog.Default()
	slog.SetDefault(log)
	t.Cleanup(func() {
		slog.SetDefault(previous)
	})

	return &buf
}

func userAuditEntries(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()

	result := make([]map[string]any, 0)
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}

		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not valid JSON: %v (%q)", err, line)
		}
		if entry["audit"] == true {
			result = append(result, entry)
		}
	}

	return result
}

func TestUserMutationsEmitAuditEvents(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000610")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000611")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000612")
	newUserID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000613")
	requestID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000614")

	buf := captureUserAuditLogger(t)

	chat := model.Chat{ID: chatID, IsGroup: true}
	users := []model.User{
		{ID: requesterID, ChatID: chatID, Role: model.Admin},
		{ID: targetID, ChatID: chatID, Role: model.Common},
	}
	sso := newFakeSSOClient(map[uuid.UUID]string{
		requesterID: "requester-login",
		targetID:    "target-login",
		newUserID:   "newbie-login",
	})
	service, _, _ := newChatUserTestService(chat, users, sso)

	ctx := logger.ContextWithRequestID(context.Background(), requestID)

	if err := service.AddChatUsers(ctx, chatID, []string{"newbie-login"}, requesterID); err != nil {
		t.Fatalf("AddChatUsers: %v", err)
	}
	if err := service.UpdateUserRole(ctx, chatID, newUserID, model.Admin, requesterID); err != nil {
		t.Fatalf("UpdateUserRole: %v", err)
	}
	if err := service.DeleteChatUser(ctx, chatID, targetID, requesterID); err != nil {
		t.Fatalf("DeleteChatUser: %v", err)
	}

	entries := userAuditEntries(t, buf)
	if len(entries) != 3 {
		t.Fatalf("got %d audit entries, want 3", len(entries))
	}

	if entries[0]["action"] != "chat.user.added" {
		t.Fatalf("first action = %v, want chat.user.added", entries[0]["action"])
	}
	targetIDs, ok := entries[0]["target_ids"].([]any)
	if !ok || len(targetIDs) != 1 || targetIDs[0] != newUserID.String() {
		t.Fatalf("target_ids = %v, want [%s]", entries[0]["target_ids"], newUserID)
	}

	if entries[1]["action"] != "chat.user.role_changed" {
		t.Fatalf("second action = %v, want chat.user.role_changed", entries[1]["action"])
	}
	if entries[1]["old_role"] != string(model.Common) || entries[1]["new_role"] != string(model.Admin) {
		t.Fatalf(
			"roles = %v -> %v, want %s -> %s",
			entries[1]["old_role"],
			entries[1]["new_role"],
			model.Common,
			model.Admin,
		)
	}

	if entries[2]["action"] != "chat.user.removed" {
		t.Fatalf("third action = %v, want chat.user.removed", entries[2]["action"])
	}
	if entries[2]["target_id"] != targetID.String() {
		t.Fatalf("target_id = %v, want %s", entries[2]["target_id"], targetID)
	}

	for _, entry := range entries {
		if entry["request_id"] != requestID.String() {
			t.Fatalf("request_id = %v, want %s", entry["request_id"], requestID)
		}
		if entry["result"] != "success" {
			t.Fatalf("result = %v, want success", entry["result"])
		}
	}

	output := buf.String()
	for _, pii := range []string{"requester-login", "target-login", "newbie-login"} {
		if strings.Contains(output, pii) {
			t.Fatalf("audit log contains login %q", pii)
		}
	}
}

func TestDeniedRoleChangeDoesNotEmitAudit(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000615")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000616")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000617")

	buf := captureUserAuditLogger(t)

	chat := model.Chat{ID: chatID, IsGroup: true}
	users := []model.User{
		{ID: requesterID, ChatID: chatID, Role: model.Admin},
		{ID: targetID, ChatID: chatID, Role: model.Common},
	}
	service, _, _ := newChatUserTestService(chat, users, newFakeSSOClient(nil))

	err := service.UpdateUserRole(context.Background(), chatID, targetID, model.Owner, requesterID)
	if !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("error = %v, want %v", err, errs.ErrForbidden)
	}
	if entries := userAuditEntries(t, buf); len(entries) != 0 {
		t.Fatalf("got %d audit entries for denied mutation, want 0", len(entries))
	}
}

func TestUserAuditIsWrittenBeforeDispatcherPanic(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000618")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000619")
	newUserID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000620")

	buf := captureUserAuditLogger(t)

	chat := model.Chat{ID: chatID, IsGroup: true}
	users := []model.User{{ID: requesterID, ChatID: chatID, Role: model.Admin}}
	sso := newFakeSSOClient(map[uuid.UUID]string{
		requesterID: "requester-login",
		newUserID:   "newbie-login",
	})
	repo := newFakeUserRepository(users...)
	dispatcher := &fakeDispatcher{panicOnPublish: true}
	service := New(repo, newFakeChatRepository(chat), dispatcher, sso, nil)

	func() {
		defer func() {
			if recovered := recover(); recovered == nil {
				t.Fatal("expected dispatcher panic")
			}
		}()

		_ = service.AddChatUsers(context.Background(), chatID, []string{"newbie-login"}, requesterID)
	}()

	entries := userAuditEntries(t, buf)
	if len(entries) != 1 {
		t.Fatalf("got %d audit entries, want 1", len(entries))
	}
	if entries[0]["action"] != "chat.user.added" {
		t.Fatalf("action = %v, want chat.user.added", entries[0]["action"])
	}
}

func TestGetChatUsersAccess(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000130")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000131")
	otherID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000132")

	t.Run("missing chat", func(t *testing.T) {
		service := New(newFakeUserRepository(), newFakeChatRepository(), &fakeDispatcher{}, newFakeSSOClient(nil), nil)

		_, err := service.GetChatUsers(context.Background(), chatID, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
	})

	t.Run("non-member", func(t *testing.T) {
		chat := model.Chat{ID: chatID, IsGroup: true}
		users := []model.User{{ID: otherID, ChatID: chatID, Role: model.Common}}
		service, _, _ := newChatUserTestService(chat, users, newFakeSSOClient(nil))

		_, err := service.GetChatUsers(context.Background(), chatID, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
	})

	t.Run("member", func(t *testing.T) {
		chat := model.Chat{ID: chatID, IsGroup: true}
		users := []model.User{
			{ID: requesterID, ChatID: chatID, Role: model.Common},
			{ID: otherID, ChatID: chatID, Role: model.Admin},
		}
		service, _, _ := newChatUserTestService(chat, users, newFakeSSOClient(nil))

		result, err := service.GetChatUsers(context.Background(), chatID, requesterID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(result) != 2 {
			t.Fatalf("got %d users, want 2", len(result))
		}
	})
}

func TestAddChatUsersPermissionMatrix(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000010")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000011")
	existingID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000012")
	newUserID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000013")

	tests := []struct {
		name          string
		requesterRole model.Role
		wantErr       error
		wantAdded     bool
	}{
		{name: "common cannot add users", requesterRole: model.Common, wantErr: errs.ErrForbidden},
		{name: "admin can add users", requesterRole: model.Admin, wantAdded: true},
		{name: "owner can add users", requesterRole: model.Owner, wantAdded: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chat := model.Chat{ID: chatID, IsGroup: true}
			users := []model.User{
				{ID: requesterID, ChatID: chatID, Role: tt.requesterRole},
				{ID: existingID, ChatID: chatID, Role: model.Common},
			}
			sso := newFakeSSOClient(map[uuid.UUID]string{
				requesterID: "requester",
				newUserID:   "newbie",
			})
			service, repo, dispatcher := newChatUserTestService(chat, users, sso)

			err := service.AddChatUsers(context.Background(), chatID, []string{"newbie"}, requesterID)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if repo.addUsersCalls != 0 {
					t.Fatalf("AddChatUsers was called %d times, want 0", repo.addUsersCalls)
				}
				if len(dispatcher.events) != 0 {
					t.Fatalf("published %d events, want 0", len(dispatcher.events))
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.wantAdded {
				t.Fatal("test case does not expect users to be added")
			}
			if repo.addUsersCalls != 1 {
				t.Fatalf("AddChatUsers was called %d times, want 1", repo.addUsersCalls)
			}
			if len(repo.addedUserIDs) != 1 || repo.addedUserIDs[0] != newUserID {
				t.Fatalf("added IDs = %v, want [%v]", repo.addedUserIDs, newUserID)
			}
			if len(dispatcher.events) != 1 {
				t.Fatalf("published %d events, want 1", len(dispatcher.events))
			}
			if dispatcher.events[0].event.Type != event.CreateChatUser {
				t.Fatalf("event type = %v, want %v", dispatcher.events[0].event.Type, event.CreateChatUser)
			}
			if !containsID(dispatcher.events[0].userIDs, requesterID) ||
				!containsID(dispatcher.events[0].userIDs, existingID) ||
				!containsID(dispatcher.events[0].userIDs, newUserID) {
				t.Fatalf("event recipients = %v, want all participants", dispatcher.events[0].userIDs)
			}
		})
	}
}

func TestAddChatUsersRejectsPersonalChat(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000020")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000021")
	newUserID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000022")

	tests := []struct {
		name          string
		requesterRole model.Role
		wantErr       error
	}{
		{name: "admin cannot add to personal chat", requesterRole: model.Admin, wantErr: errs.ErrInvalidRequest},
		{name: "owner cannot add to personal chat", requesterRole: model.Owner, wantErr: errs.ErrInvalidRequest},
		{name: "common cannot add to personal chat", requesterRole: model.Common, wantErr: errs.ErrForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chat := model.Chat{ID: chatID, IsGroup: false}
			users := []model.User{{ID: requesterID, ChatID: chatID, Role: tt.requesterRole}}
			sso := newFakeSSOClient(map[uuid.UUID]string{newUserID: "newbie"})
			service, repo, _ := newChatUserTestService(chat, users, sso)

			err := service.AddChatUsers(context.Background(), chatID, []string{"newbie"}, requesterID)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if repo.addUsersCalls != 0 {
				t.Fatalf("AddChatUsers was called %d times, want 0", repo.addUsersCalls)
			}
		})
	}
}

func TestAddChatUsersHidesMissingChatAndNonMember(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000030")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000031")

	t.Run("missing chat", func(t *testing.T) {
		service := New(newFakeUserRepository(), newFakeChatRepository(), &fakeDispatcher{}, newFakeSSOClient(nil), nil)

		err := service.AddChatUsers(context.Background(), chatID, []string{"newbie"}, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
	})

	t.Run("non-member", func(t *testing.T) {
		chat := model.Chat{ID: chatID, IsGroup: true}
		service, repo, _ := newChatUserTestService(chat, nil, newFakeSSOClient(nil))

		err := service.AddChatUsers(context.Background(), chatID, []string{"newbie"}, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
		if repo.addUsersCalls != 0 {
			t.Fatalf("AddChatUsers was called %d times, want 0", repo.addUsersCalls)
		}
	})
}

func TestAddChatUsersUnknownLoginIsAtomic(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000040")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000041")
	knownUserID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000042")

	chat := model.Chat{ID: chatID, IsGroup: true}
	users := []model.User{{ID: requesterID, ChatID: chatID, Role: model.Admin}}
	sso := newFakeSSOClient(map[uuid.UUID]string{
		requesterID: "requester",
		knownUserID: "known",
	})
	service, repo, dispatcher := newChatUserTestService(chat, users, sso)

	err := service.AddChatUsers(context.Background(), chatID, []string{"known", "missing"}, requesterID)
	if !errors.Is(err, errs.ErrUserNotFound) {
		t.Fatalf("error = %v, want %v", err, errs.ErrUserNotFound)
	}
	if repo.addUsersCalls != 0 {
		t.Fatalf("AddChatUsers was called %d times, want 0", repo.addUsersCalls)
	}
	if len(dispatcher.events) != 0 {
		t.Fatalf("published %d events, want 0", len(dispatcher.events))
	}
	if _, err := repo.GetChatUser(context.Background(), chatID, knownUserID); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("known user was added despite atomic failure: %v", err)
	}
}

func TestAddChatUsersDeduplicatesAndIgnoresSelf(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000050")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000051")
	newUserID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000052")

	chat := model.Chat{ID: chatID, IsGroup: true}
	users := []model.User{{ID: requesterID, ChatID: chatID, Role: model.Admin}}
	sso := newFakeSSOClient(map[uuid.UUID]string{
		requesterID: "admin",
		newUserID:   "newbie",
	})
	service, repo, dispatcher := newChatUserTestService(chat, users, sso)

	err := service.AddChatUsers(context.Background(), chatID, []string{"newbie", "newbie", "admin"}, requesterID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.addUsersCalls != 1 {
		t.Fatalf("AddChatUsers was called %d times, want 1", repo.addUsersCalls)
	}
	if len(repo.addedUserIDs) != 1 || repo.addedUserIDs[0] != newUserID {
		t.Fatalf("added IDs = %v, want [%v]", repo.addedUserIDs, newUserID)
	}
	if len(dispatcher.events) != 1 {
		t.Fatalf("published %d events, want 1", len(dispatcher.events))
	}
	if !containsID(dispatcher.events[0].userIDs, requesterID) ||
		!containsID(dispatcher.events[0].userIDs, newUserID) {
		t.Fatalf("event recipients = %v, want requester and new user", dispatcher.events[0].userIDs)
	}
}

func TestAddChatUsersNoOpWhenAlreadyMember(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000060")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000061")
	memberID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000062")

	chat := model.Chat{ID: chatID, IsGroup: true}
	users := []model.User{
		{ID: requesterID, ChatID: chatID, Role: model.Admin},
		{ID: memberID, ChatID: chatID, Role: model.Common},
	}
	sso := newFakeSSOClient(map[uuid.UUID]string{
		requesterID: "admin",
		memberID:    "member",
	})
	service, repo, dispatcher := newChatUserTestService(chat, users, sso)

	err := service.AddChatUsers(context.Background(), chatID, []string{"member"}, requesterID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.addUsersCalls != 0 {
		t.Fatalf("AddChatUsers was called %d times, want 0", repo.addUsersCalls)
	}
	if len(dispatcher.events) != 0 {
		t.Fatalf("published %d events, want 0", len(dispatcher.events))
	}
}

func TestAddChatUsersLimits(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000070")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000071")

	t.Run("per request limit", func(t *testing.T) {
		names := make([]string, 0, maxUsersPerAdd+1)
		logins := map[uuid.UUID]string{requesterID: "admin"}
		for i := 0; i <= maxUsersPerAdd; i++ {
			userID := uuid.New()
			name := "user" + userID.String()
			names = append(names, name)
			logins[userID] = name
		}
		sso := newFakeSSOClient(logins)

		chat := model.Chat{ID: chatID, IsGroup: true}
		users := []model.User{{ID: requesterID, ChatID: chatID, Role: model.Admin}}
		service, repo, _ := newChatUserTestService(chat, users, sso)

		err := service.AddChatUsers(context.Background(), chatID, names, requesterID)
		if !errors.Is(err, errs.ErrInvalidRequest) {
			t.Fatalf("error = %v, want %v", err, errs.ErrInvalidRequest)
		}
		if repo.addUsersCalls != 0 {
			t.Fatalf("AddChatUsers was called %d times, want 0", repo.addUsersCalls)
		}
	})

	t.Run("chat member limit", func(t *testing.T) {
		users := make([]model.User, 0, maxChatUsers)
		logins := map[uuid.UUID]string{requesterID: "admin"}
		users = append(users, model.User{ID: requesterID, ChatID: chatID, Role: model.Admin})
		for i := 0; i < maxChatUsers-2; i++ {
			userID := uuid.New()
			users = append(users, model.User{ID: userID, ChatID: chatID, Role: model.Common})
			logins[userID] = "member" + userID.String()
		}

		firstNewID := uuid.New()
		secondNewID := uuid.New()
		logins[firstNewID] = "new1"
		logins[secondNewID] = "new2"

		chat := model.Chat{ID: chatID, IsGroup: true}
		service, repo, _ := newChatUserTestService(chat, users, newFakeSSOClient(logins))

		err := service.AddChatUsers(context.Background(), chatID, []string{"new1", "new2"}, requesterID)
		if !errors.Is(err, errs.ErrConflict) {
			t.Fatalf("error = %v, want %v", err, errs.ErrConflict)
		}
		if repo.addUsersCalls != 0 {
			t.Fatalf("AddChatUsers was called %d times, want 0", repo.addUsersCalls)
		}
	})
}

func TestDeleteChatUserSelfRemoval(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000090")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000091")
	otherOwnerID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000092")

	tests := []struct {
		name           string
		isGroup        bool
		requesterRole  model.Role
		withOtherOwner bool
		wantErr        error
		wantDeleted    bool
	}{
		{
			name:          "last owner cannot leave group",
			isGroup:       true,
			requesterRole: model.Owner,
			wantErr:       errs.ErrConflict,
		},
		{
			name:           "owner can leave group with another owner",
			isGroup:        true,
			requesterRole:  model.Owner,
			withOtherOwner: true,
			wantDeleted:    true,
		},
		{
			name:          "admin can leave group",
			isGroup:       true,
			requesterRole: model.Admin,
			wantDeleted:   true,
		},
		{
			name:          "common can leave group",
			isGroup:       true,
			requesterRole: model.Common,
			wantDeleted:   true,
		},
		{
			name:           "owner cannot leave personal chat",
			isGroup:        false,
			requesterRole:  model.Owner,
			withOtherOwner: true,
			wantErr:        errs.ErrConflict,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chat := model.Chat{ID: chatID, IsGroup: tt.isGroup}
			users := []model.User{{ID: requesterID, ChatID: chatID, Role: tt.requesterRole}}
			logins := map[uuid.UUID]string{requesterID: "requester"}
			if tt.withOtherOwner {
				users = append(users, model.User{ID: otherOwnerID, ChatID: chatID, Role: model.Owner})
				logins[otherOwnerID] = "other-owner"
			}
			service, repo, dispatcher := newChatUserTestService(chat, users, newFakeSSOClient(logins))

			err := service.DeleteChatUser(context.Background(), chatID, requesterID, requesterID)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if repo.deleteCalls != 0 {
					t.Fatalf("DeleteChatUser was called %d times, want 0", repo.deleteCalls)
				}
				if len(dispatcher.events) != 0 {
					t.Fatalf("published %d events, want 0", len(dispatcher.events))
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.wantDeleted {
				t.Fatal("test case does not expect deletion")
			}
			if repo.deleteCalls != 1 {
				t.Fatalf("DeleteChatUser was called %d times, want 1", repo.deleteCalls)
			}
			if len(dispatcher.events) != 1 {
				t.Fatalf("published %d events, want 1", len(dispatcher.events))
			}
			published := dispatcher.events[0]
			if published.event.Type != event.DeleteChatUser {
				t.Fatalf("event type = %v, want %v", published.event.Type, event.DeleteChatUser)
			}
			if !containsID(published.userIDs, requesterID) {
				t.Fatalf("event recipients = %v, want self-removed user", published.userIDs)
			}
			payload, ok := published.event.Payload.(event.DeleteUserEvent)
			if !ok {
				t.Fatalf("payload type = %T, want event.DeleteUserEvent", published.event.Payload)
			}
			if payload.DeletedUserID != requesterID {
				t.Fatalf("deleted user = %v, want %v", payload.DeletedUserID, requesterID)
			}
		})
	}
}

func TestDeleteChatUserByRequester(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000100")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000101")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000102")

	tests := []struct {
		name          string
		requesterRole model.Role
		targetRole    model.Role
		wantErr       error
		wantDeleted   bool
	}{
		{name: "admin removes common", requesterRole: model.Admin, targetRole: model.Common, wantDeleted: true},
		{name: "owner removes admin", requesterRole: model.Owner, targetRole: model.Admin, wantDeleted: true},
		{name: "owner removes common", requesterRole: model.Owner, targetRole: model.Common, wantDeleted: true},
		{name: "admin cannot remove admin", requesterRole: model.Admin, targetRole: model.Admin, wantErr: errs.ErrForbidden},
		{name: "common cannot remove common", requesterRole: model.Common, targetRole: model.Common, wantErr: errs.ErrForbidden},
		{name: "admin cannot remove owner", requesterRole: model.Admin, targetRole: model.Owner, wantErr: errs.ErrForbidden},
		{name: "owner cannot remove owner", requesterRole: model.Owner, targetRole: model.Owner, wantErr: errs.ErrForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chat := model.Chat{ID: chatID, IsGroup: true}
			users := []model.User{
				{ID: requesterID, ChatID: chatID, Role: tt.requesterRole},
				{ID: targetID, ChatID: chatID, Role: tt.targetRole},
			}
			logins := map[uuid.UUID]string{
				requesterID: "requester",
				targetID:    "target",
			}
			service, repo, dispatcher := newChatUserTestService(chat, users, newFakeSSOClient(logins))

			err := service.DeleteChatUser(context.Background(), chatID, targetID, requesterID)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if repo.deleteCalls != 0 {
					t.Fatalf("DeleteChatUser was called %d times, want 0", repo.deleteCalls)
				}
				if len(dispatcher.events) != 0 {
					t.Fatalf("published %d events, want 0", len(dispatcher.events))
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.wantDeleted {
				t.Fatal("test case does not expect deletion")
			}
			if repo.deleteCalls != 1 {
				t.Fatalf("DeleteChatUser was called %d times, want 1", repo.deleteCalls)
			}
			if len(dispatcher.events) != 1 {
				t.Fatalf("published %d events, want 1", len(dispatcher.events))
			}
			published := dispatcher.events[0]
			if !containsID(published.userIDs, targetID) {
				t.Fatalf("event recipients = %v, want deleted user", published.userIDs)
			}
			payload, ok := published.event.Payload.(event.DeleteUserEvent)
			if !ok {
				t.Fatalf("payload type = %T, want event.DeleteUserEvent", published.event.Payload)
			}
			if payload.DeletedUserID != targetID {
				t.Fatalf("deleted user = %v, want %v", payload.DeletedUserID, targetID)
			}
		})
	}
}

func TestDeleteChatUserMissingChatOrRequester(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000110")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000111")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000112")

	t.Run("missing chat", func(t *testing.T) {
		service := New(newFakeUserRepository(), newFakeChatRepository(), &fakeDispatcher{}, newFakeSSOClient(nil), nil)

		err := service.DeleteChatUser(context.Background(), chatID, requesterID, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
	})

	t.Run("self-removal of absent user", func(t *testing.T) {
		chat := model.Chat{ID: chatID, IsGroup: true}
		service, repo, _ := newChatUserTestService(chat, nil, newFakeSSOClient(nil))

		err := service.DeleteChatUser(context.Background(), chatID, requesterID, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
		if repo.deleteCalls != 0 {
			t.Fatalf("DeleteChatUser was called %d times, want 0", repo.deleteCalls)
		}
	})

	t.Run("non-member requester", func(t *testing.T) {
		chat := model.Chat{ID: chatID, IsGroup: true}
		users := []model.User{{ID: targetID, ChatID: chatID, Role: model.Common}}
		service, repo, _ := newChatUserTestService(chat, users, newFakeSSOClient(nil))

		err := service.DeleteChatUser(context.Background(), chatID, targetID, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
		if repo.deleteCalls != 0 {
			t.Fatalf("DeleteChatUser was called %d times, want 0", repo.deleteCalls)
		}
	})

	t.Run("absent target", func(t *testing.T) {
		chat := model.Chat{ID: chatID, IsGroup: true}
		users := []model.User{{ID: requesterID, ChatID: chatID, Role: model.Admin}}
		service, repo, _ := newChatUserTestService(chat, users, newFakeSSOClient(nil))

		err := service.DeleteChatUser(context.Background(), chatID, targetID, requesterID)
		if !errors.Is(err, errs.ErrUserNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrUserNotFound)
		}
		if repo.deleteCalls != 0 {
			t.Fatalf("DeleteChatUser was called %d times, want 0", repo.deleteCalls)
		}
	})
}

func TestDeleteChatUserMapsRepositoryLastOwnerGuard(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000120")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000121")
	otherOwnerID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000122")

	chat := model.Chat{ID: chatID, IsGroup: true}
	users := []model.User{
		{ID: requesterID, ChatID: chatID, Role: model.Owner},
		{ID: otherOwnerID, ChatID: chatID, Role: model.Owner},
	}
	logins := map[uuid.UUID]string{
		requesterID:  "requester",
		otherOwnerID: "other-owner",
	}
	service, repo, dispatcher := newChatUserTestService(chat, users, newFakeSSOClient(logins))
	repo.deleteUserErr = repository.ErrLastOwner

	err := service.DeleteChatUser(context.Background(), chatID, requesterID, requesterID)
	if !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("error = %v, want %v", err, errs.ErrConflict)
	}
	if len(dispatcher.events) != 0 {
		t.Fatalf("published %d events, want 0", len(dispatcher.events))
	}
}

func TestAddChatUsersPublishesOneEventPerAddedUser(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000080")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000081")
	existingID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000082")
	firstNewID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000083")
	secondNewID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000084")

	chat := model.Chat{ID: chatID, IsGroup: true}
	users := []model.User{
		{ID: requesterID, ChatID: chatID, Role: model.Admin},
		{ID: existingID, ChatID: chatID, Role: model.Common},
	}
	sso := newFakeSSOClient(map[uuid.UUID]string{
		requesterID: "admin",
		existingID:  "existing",
		firstNewID:  "new1",
		secondNewID: "new2",
	})
	service, repo, dispatcher := newChatUserTestService(chat, users, sso)

	err := service.AddChatUsers(context.Background(), chatID, []string{"new1", "new2"}, requesterID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(repo.addedUserIDs) != 2 {
		t.Fatalf("added %d users, want 2", len(repo.addedUserIDs))
	}
	if len(dispatcher.events) != 2 {
		t.Fatalf("published %d events, want 2", len(dispatcher.events))
	}

	for _, published := range dispatcher.events {
		if published.event.Type != event.CreateChatUser {
			t.Fatalf("event type = %v, want %v", published.event.Type, event.CreateChatUser)
		}
		for _, userID := range []uuid.UUID{requesterID, existingID, firstNewID, secondNewID} {
			if !containsID(published.userIDs, userID) {
				t.Fatalf("event recipients = %v, missing %v", published.userIDs, userID)
			}
		}
	}
}
