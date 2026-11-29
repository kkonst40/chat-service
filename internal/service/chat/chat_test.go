package chat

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

type fakeChatRepository struct {
	chats map[uuid.UUID]model.Chat

	updateNameCalls int
	updateNameErr   error
	deleteChatCalls int
	deleteChatErr   error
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

func (r *fakeChatRepository) GetUserChats(context.Context, uuid.UUID, model.ChatFilter) ([]model.Chat, error) {
	return nil, nil
}

func (r *fakeChatRepository) CreateGroupChat(context.Context, *model.Chat, uuid.UUID, []uuid.UUID) error {
	return nil
}

func (r *fakeChatRepository) CreatePersonalChat(context.Context, *model.Chat, uuid.UUID, uuid.UUID) error {
	return nil
}

func (r *fakeChatRepository) UpdateChatName(context.Context, uuid.UUID, string) error {
	r.updateNameCalls++

	return r.updateNameErr
}

func (r *fakeChatRepository) DeleteChat(context.Context, uuid.UUID) error {
	r.deleteChatCalls++

	return r.deleteChatErr
}

func (r *fakeChatRepository) DeletePersonalChat(context.Context, uuid.UUID, uuid.UUID) error {
	return nil
}

func (r *fakeChatRepository) ChatExists(_ context.Context, chatID uuid.UUID) (bool, error) {
	_, ok := r.chats[chatID]

	return ok, nil
}

type fakeUserService struct {
	users   map[uuid.UUID]map[uuid.UUID]model.User
	logins  map[uuid.UUID]string
	userIDs map[string]uuid.UUID
}

func newFakeUserService() *fakeUserService {
	return &fakeUserService{
		users:   make(map[uuid.UUID]map[uuid.UUID]model.User),
		logins:  make(map[uuid.UUID]string),
		userIDs: make(map[string]uuid.UUID),
	}
}

func (s *fakeUserService) addUser(user model.User) {
	if _, ok := s.users[user.ChatID]; !ok {
		s.users[user.ChatID] = make(map[uuid.UUID]model.User)
	}
	s.users[user.ChatID][user.ID] = user
}

func (s *fakeUserService) GetChatUser(_ context.Context, chatID, userID uuid.UUID) (model.User, error) {
	chatUsers, ok := s.users[chatID]
	if !ok {
		return model.User{}, repository.ErrNotFound
	}

	user, ok := chatUsers[userID]
	if !ok {
		return model.User{}, repository.ErrNotFound
	}

	return user, nil
}

func (s *fakeUserService) GetChatUserIDs(_ context.Context, chatID uuid.UUID) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(s.users[chatID]))
	for userID := range s.users[chatID] {
		ids = append(ids, userID)
	}

	return ids, nil
}

func (s *fakeUserService) GetUserIDs(context.Context, []string) (map[string]uuid.UUID, error) {
	return s.userIDs, nil
}

func (s *fakeUserService) GetUserLogins(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return s.logins, nil
}

func (s *fakeUserService) GetPersonalChatsInterlocutors(context.Context, uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	return map[uuid.UUID]uuid.UUID{}, nil
}

func (s *fakeUserService) AddChatUsers(context.Context, uuid.UUID, []string, uuid.UUID) error {
	return nil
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

func captureAuditLogger(t *testing.T) *bytes.Buffer {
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

func auditEntries(t *testing.T, buf *bytes.Buffer) []map[string]any {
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

func TestChatMutationsEmitAuditEvents(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000600")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000601")
	memberID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000602")
	requestID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000603")

	t.Run("create group chat", func(t *testing.T) {
		buf := captureAuditLogger(t)
		repo := newFakeChatRepository()
		userService := newFakeUserService()
		userService.userIDs["alice"] = memberID
		service := New(repo, userService, &fakeDispatcher{})

		ctx := logger.ContextWithRequestID(context.Background(), requestID)
		_, err := service.CreateGroupChat(ctx, "secret group name", []string{"alice"}, requesterID)
		if err != nil {
			t.Fatalf("CreateGroupChat: %v", err)
		}

		entries := auditEntries(t, buf)
		if len(entries) != 1 {
			t.Fatalf("got %d audit entries, want 1", len(entries))
		}
		entry := entries[0]
		if entry["action"] != "chat.created" {
			t.Fatalf("action = %v, want chat.created", entry["action"])
		}
		if entry["actor_id"] != requesterID.String() {
			t.Fatalf("actor_id = %v, want %s", entry["actor_id"], requesterID)
		}
		if entry["request_id"] != requestID.String() {
			t.Fatalf("request_id = %v, want %s", entry["request_id"], requestID)
		}
		if strings.Contains(buf.String(), "secret group name") || strings.Contains(buf.String(), "alice") {
			t.Fatal("audit log contains PII")
		}
	})

	t.Run("create personal chat", func(t *testing.T) {
		buf := captureAuditLogger(t)
		repo := newFakeChatRepository()
		userService := newFakeUserService()
		userService.userIDs["alice"] = memberID
		service := New(repo, userService, &fakeDispatcher{})

		_, err := service.CreatePersonalChat(context.Background(), requesterID, "alice")
		if err != nil {
			t.Fatalf("CreatePersonalChat: %v", err)
		}

		entries := auditEntries(t, buf)
		if len(entries) != 1 {
			t.Fatalf("got %d audit entries, want 1", len(entries))
		}
		if entries[0]["action"] != "chat.created" {
			t.Fatalf("action = %v, want chat.created", entries[0]["action"])
		}
		if entries[0]["target_id"] != memberID.String() {
			t.Fatalf("target_id = %v, want %s", entries[0]["target_id"], memberID)
		}
		if strings.Contains(buf.String(), "alice") {
			t.Fatal("audit log contains login")
		}
	})

	t.Run("rename and delete chat", func(t *testing.T) {
		buf := captureAuditLogger(t)
		repo := newFakeChatRepository(model.Chat{ID: chatID, IsGroup: true})
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Owner})
		service := New(repo, userService, &fakeDispatcher{})

		if err := service.UpdateChatName(context.Background(), chatID, "new secret name", requesterID); err != nil {
			t.Fatalf("UpdateChatName: %v", err)
		}
		if err := service.DeleteChat(context.Background(), chatID, requesterID); err != nil {
			t.Fatalf("DeleteChat: %v", err)
		}

		entries := auditEntries(t, buf)
		if len(entries) != 2 {
			t.Fatalf("got %d audit entries, want 2", len(entries))
		}
		if entries[0]["action"] != "chat.renamed" {
			t.Fatalf("first action = %v, want chat.renamed", entries[0]["action"])
		}
		if entries[1]["action"] != "chat.deleted" {
			t.Fatalf("second action = %v, want chat.deleted", entries[1]["action"])
		}
		if strings.Contains(buf.String(), "new secret name") {
			t.Fatal("audit log contains chat name")
		}
	})
}

func TestChatAuditIsWrittenBeforeDispatcherPanic(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000604")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000605")

	buf := captureAuditLogger(t)

	repo := newFakeChatRepository(model.Chat{ID: chatID, IsGroup: true})
	userService := newFakeUserService()
	userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Admin})
	dispatcher := &fakeDispatcher{panicOnPublish: true}
	service := New(repo, userService, dispatcher)

	func() {
		defer func() {
			if recovered := recover(); recovered == nil {
				t.Fatal("expected dispatcher panic")
			}
		}()

		_ = service.UpdateChatName(context.Background(), chatID, "secret chat name", requesterID)
	}()

	entries := auditEntries(t, buf)
	if len(entries) != 1 {
		t.Fatalf("got %d audit entries, want 1", len(entries))
	}
	if entries[0]["action"] != "chat.renamed" {
		t.Fatalf("action = %v, want chat.renamed", entries[0]["action"])
	}
	if strings.Contains(buf.String(), "secret chat name") {
		t.Fatal("audit log contains chat name")
	}
}

func TestUpdateChatNameAccess(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000200")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000201")

	tests := []struct {
		name        string
		chatExists  bool
		isMember    bool
		role        model.Role
		wantErr     error
		wantUpdated bool
	}{
		{name: "missing chat", chatExists: false, wantErr: errs.ErrChatNotFound},
		{name: "non-member", chatExists: true, wantErr: errs.ErrChatNotFound},
		{name: "common member", chatExists: true, isMember: true, role: model.Common, wantErr: errs.ErrForbidden},
		{name: "admin member", chatExists: true, isMember: true, role: model.Admin, wantUpdated: true},
		{name: "owner member", chatExists: true, isMember: true, role: model.Owner, wantUpdated: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var chats []model.Chat
			if tt.chatExists {
				chats = append(chats, model.Chat{ID: chatID, IsGroup: true})
			}
			repo := newFakeChatRepository(chats...)
			userService := newFakeUserService()
			if tt.isMember {
				userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: tt.role})
			}
			service := New(repo, userService, &fakeDispatcher{})

			err := service.UpdateChatName(context.Background(), chatID, "new name", requesterID)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if repo.updateNameCalls != 0 {
					t.Fatalf("UpdateChatName was called %d times, want 0", repo.updateNameCalls)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.wantUpdated {
				t.Fatal("test case does not expect an update")
			}
			if repo.updateNameCalls != 1 {
				t.Fatalf("UpdateChatName was called %d times, want 1", repo.updateNameCalls)
			}
		})
	}
}

func TestDeleteChatAccess(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000210")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000211")
	otherID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000212")

	tests := []struct {
		name        string
		chatExists  bool
		isMember    bool
		role        model.Role
		wantErr     error
		wantDeleted bool
	}{
		{name: "missing chat", chatExists: false, wantErr: errs.ErrChatNotFound},
		{name: "non-member", chatExists: true, wantErr: errs.ErrChatNotFound},
		{name: "common member", chatExists: true, isMember: true, role: model.Common, wantErr: errs.ErrForbidden},
		{name: "admin member", chatExists: true, isMember: true, role: model.Admin, wantErr: errs.ErrForbidden},
		{name: "owner member", chatExists: true, isMember: true, role: model.Owner, wantDeleted: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var chats []model.Chat
			if tt.chatExists {
				chats = append(chats, model.Chat{ID: chatID, IsGroup: true})
			}
			repo := newFakeChatRepository(chats...)
			userService := newFakeUserService()
			if tt.isMember {
				userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: tt.role})
				userService.addUser(model.User{ID: otherID, ChatID: chatID, Role: model.Common})
			}
			dispatcher := &fakeDispatcher{}
			service := New(repo, userService, dispatcher)

			err := service.DeleteChat(context.Background(), chatID, requesterID)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if repo.deleteChatCalls != 0 {
					t.Fatalf("DeleteChat was called %d times, want 0", repo.deleteChatCalls)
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
			if repo.deleteChatCalls != 1 {
				t.Fatalf("DeleteChat was called %d times, want 1", repo.deleteChatCalls)
			}
			if len(dispatcher.events) != 1 {
				t.Fatalf("published %d events, want 1", len(dispatcher.events))
			}
			if dispatcher.events[0].event.Type != event.DeleteChat {
				t.Fatalf("event type = %v, want %v", dispatcher.events[0].event.Type, event.DeleteChat)
			}
		})
	}
}
