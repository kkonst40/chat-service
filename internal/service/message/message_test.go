package message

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

type fakeMessageRepository struct {
	messages map[uuid.UUID]model.Message
	page     []model.Message

	getMessagesCalls int
	createCalls      int
	updateCalls      int
	deleteCalls      int

	createErr error
	updateErr error
	deleteErr error
}

func newFakeMessageRepository(messages ...model.Message) *fakeMessageRepository {
	repo := &fakeMessageRepository{
		messages: make(map[uuid.UUID]model.Message, len(messages)),
	}
	for _, message := range messages {
		repo.messages[message.ID] = message
	}

	return repo
}

func (r *fakeMessageRepository) GetMessage(_ context.Context, msgID uuid.UUID) (model.Message, error) {
	message, ok := r.messages[msgID]
	if !ok {
		return model.Message{}, repository.ErrNotFound
	}

	return message, nil
}

func (r *fakeMessageRepository) GetChatMessages(context.Context, uuid.UUID, uuid.UUID, int64) ([]model.Message, error) {
	r.getMessagesCalls++

	return r.page, nil
}

func (r *fakeMessageRepository) CreateMessage(_ context.Context, msg *model.Message) error {
	r.createCalls++
	if r.createErr != nil {
		return r.createErr
	}
	r.messages[msg.ID] = *msg

	return nil
}

func (r *fakeMessageRepository) UpdateMessage(_ context.Context, msg *model.Message) error {
	r.updateCalls++
	if r.updateErr != nil {
		return r.updateErr
	}
	r.messages[msg.ID] = *msg

	return nil
}

func (r *fakeMessageRepository) DeleteMessage(_ context.Context, msgID uuid.UUID) error {
	r.deleteCalls++
	if r.deleteErr != nil {
		return r.deleteErr
	}
	delete(r.messages, msgID)

	return nil
}

type fakeChatService struct {
	exists bool
}

func (s *fakeChatService) ChatExists(context.Context, uuid.UUID) bool {
	return s.exists
}

type fakeUserService struct {
	users  map[uuid.UUID]map[uuid.UUID]model.User
	logins map[uuid.UUID]string
}

func newFakeUserService() *fakeUserService {
	return &fakeUserService{
		users:  make(map[uuid.UUID]map[uuid.UUID]model.User),
		logins: make(map[uuid.UUID]string),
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

func (s *fakeUserService) GetUserLogins(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return s.logins, nil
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

func captureMessageAuditLogger(t *testing.T) *bytes.Buffer {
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

func messageAuditEntries(t *testing.T, buf *bytes.Buffer) []map[string]any {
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

func TestMessageModerationDeletionEmitsAuditEvent(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000620")
	msgID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000621")
	authorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000622")
	moderatorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000623")
	requestID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000624")

	t.Run("moderator deletion", func(t *testing.T) {
		buf := captureMessageAuditLogger(t)
		repo := newFakeMessageRepository(model.Message{
			ID:     msgID,
			UserID: authorID,
			ChatID: chatID,
			Text:   "hello private text",
		})
		userService := newFakeUserService()
		userService.addUser(model.User{ID: authorID, ChatID: chatID, Role: model.Common})
		userService.addUser(model.User{ID: moderatorID, ChatID: chatID, Role: model.Admin})
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		ctx := logger.ContextWithRequestID(context.Background(), requestID)
		if err := service.DeleteMessage(ctx, msgID, moderatorID); err != nil {
			t.Fatalf("DeleteMessage: %v", err)
		}

		entries := messageAuditEntries(t, buf)
		if len(entries) != 1 {
			t.Fatalf("got %d audit entries, want 1", len(entries))
		}
		entry := entries[0]
		if entry["action"] != "chat.message.deleted" {
			t.Fatalf("action = %v, want chat.message.deleted", entry["action"])
		}
		if entry["actor_id"] != moderatorID.String() {
			t.Fatalf("actor_id = %v, want %s", entry["actor_id"], moderatorID)
		}
		if entry["message_id"] != msgID.String() {
			t.Fatalf("message_id = %v, want %s", entry["message_id"], msgID)
		}
		if entry["request_id"] != requestID.String() {
			t.Fatalf("request_id = %v, want %s", entry["request_id"], requestID)
		}
		if strings.Contains(buf.String(), "hello private text") {
			t.Fatal("audit log contains message text")
		}
	})

	t.Run("author deletion is not audited", func(t *testing.T) {
		buf := captureMessageAuditLogger(t)
		repo := newFakeMessageRepository(model.Message{
			ID:     msgID,
			UserID: authorID,
			ChatID: chatID,
			Text:   "hello private text",
		})
		userService := newFakeUserService()
		userService.addUser(model.User{ID: authorID, ChatID: chatID, Role: model.Common})
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		if err := service.DeleteMessage(context.Background(), msgID, authorID); err != nil {
			t.Fatalf("DeleteMessage: %v", err)
		}

		if entries := messageAuditEntries(t, buf); len(entries) != 0 {
			t.Fatalf("got %d audit entries, want 0", len(entries))
		}
	})
}

func TestMessageAuditIsWrittenBeforeDispatcherPanic(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000625")
	msgID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000626")
	authorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000627")
	moderatorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000628")

	buf := captureMessageAuditLogger(t)

	repo := newFakeMessageRepository(model.Message{
		ID:     msgID,
		UserID: authorID,
		ChatID: chatID,
		Text:   "private message",
	})
	userService := newFakeUserService()
	userService.addUser(model.User{ID: authorID, ChatID: chatID, Role: model.Common})
	userService.addUser(model.User{ID: moderatorID, ChatID: chatID, Role: model.Admin})
	dispatcher := &fakeDispatcher{panicOnPublish: true}
	service := New(repo, &fakeChatService{exists: true}, userService, dispatcher, 4096)

	func() {
		defer func() {
			if recovered := recover(); recovered == nil {
				t.Fatal("expected dispatcher panic")
			}
		}()

		_ = service.DeleteMessage(context.Background(), msgID, moderatorID)
	}()

	entries := messageAuditEntries(t, buf)
	if len(entries) != 1 {
		t.Fatalf("got %d audit entries, want 1", len(entries))
	}
	if entries[0]["action"] != "chat.message.deleted" {
		t.Fatalf("action = %v, want chat.message.deleted", entries[0]["action"])
	}
}

func TestGetChatMessagesAccess(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000300")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000301")
	authorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000302")

	t.Run("missing chat", func(t *testing.T) {
		repo := newFakeMessageRepository()
		userService := newFakeUserService()
		service := New(repo, &fakeChatService{exists: false}, userService, &fakeDispatcher{}, 4096)

		_, err := service.GetChatMessages(context.Background(), chatID, uuid.Nil, 20, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
		if repo.getMessagesCalls != 0 {
			t.Fatalf("GetChatMessages was called %d times, want 0", repo.getMessagesCalls)
		}
	})

	t.Run("non-member", func(t *testing.T) {
		repo := newFakeMessageRepository()
		userService := newFakeUserService()
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		_, err := service.GetChatMessages(context.Background(), chatID, uuid.Nil, 20, requesterID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
		if repo.getMessagesCalls != 0 {
			t.Fatalf("GetChatMessages was called %d times, want 0", repo.getMessagesCalls)
		}
	})

	t.Run("member", func(t *testing.T) {
		repo := newFakeMessageRepository()
		repo.page = []model.Message{
			{ID: uuid.New(), UserID: authorID, ChatID: chatID, Text: "hello"},
		}
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Common})
		userService.logins[authorID] = "author"
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		messages, err := service.GetChatMessages(context.Background(), chatID, uuid.Nil, 20, requesterID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(messages) != 1 {
			t.Fatalf("got %d messages, want 1", len(messages))
		}
		if messages[0].UserName != "author" {
			t.Fatalf("user name = %q, want %q", messages[0].UserName, "author")
		}
	})
}

func TestGetChatMessagesFillsReplyAuthorName(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000330")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000331")
	authorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000332")
	replyAuthorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000333")
	replyMsgID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000334")

	repo := newFakeMessageRepository()
	repo.page = []model.Message{
		{
			ID:      uuid.New(),
			UserID:  authorID,
			ChatID:  chatID,
			Text:    "reply",
			ReplyTo: &model.MessagePreview{ID: replyMsgID, UserID: replyAuthorID, Text: "original"},
		},
	}
	userService := newFakeUserService()
	userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Common})
	userService.logins[authorID] = "author"
	userService.logins[replyAuthorID] = "reply-author"
	service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

	messages, err := service.GetChatMessages(context.Background(), chatID, uuid.Nil, 20, requesterID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(messages) != 1 || messages[0].ReplyTo == nil {
		t.Fatalf("messages = %+v", messages)
	}
	if messages[0].ReplyTo.UserName != "reply-author" {
		t.Fatalf("reply user name = %q, want %q", messages[0].ReplyTo.UserName, "reply-author")
	}
}

func TestGetChatMessagesFillsForwardedFromName(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000335")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000336")
	authorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000337")
	originalAuthorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000338")

	repo := newFakeMessageRepository()
	repo.page = []model.Message{
		{
			ID:            uuid.New(),
			UserID:        authorID,
			ChatID:        chatID,
			Text:          "forwarded",
			ForwardedFrom: &model.ForwardedFrom{UserID: originalAuthorID},
		},
	}
	userService := newFakeUserService()
	userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Common})
	userService.logins[authorID] = "author"
	userService.logins[originalAuthorID] = "original-author"
	service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

	messages, err := service.GetChatMessages(context.Background(), chatID, uuid.Nil, 20, requesterID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(messages) != 1 || messages[0].ForwardedFrom == nil {
		t.Fatalf("messages = %+v", messages)
	}
	if messages[0].ForwardedFrom.UserName != "original-author" {
		t.Fatalf("forwarded user name = %q, want %q", messages[0].ForwardedFrom.UserName, "original-author")
	}
}

func TestCreateMessageAccess(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000310")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000311")

	t.Run("missing chat", func(t *testing.T) {
		repo := newFakeMessageRepository()
		service := New(repo, &fakeChatService{exists: false}, newFakeUserService(), &fakeDispatcher{}, 4096)

		_, err := service.CreateMessage(context.Background(), requesterID, chatID, "hello", nil)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
		if repo.createCalls != 0 {
			t.Fatalf("CreateMessage was called %d times, want 0", repo.createCalls)
		}
	})

	t.Run("non-member", func(t *testing.T) {
		repo := newFakeMessageRepository()
		service := New(repo, &fakeChatService{exists: true}, newFakeUserService(), &fakeDispatcher{}, 4096)

		_, err := service.CreateMessage(context.Background(), requesterID, chatID, "hello", nil)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
		if repo.createCalls != 0 {
			t.Fatalf("CreateMessage was called %d times, want 0", repo.createCalls)
		}
	})

	t.Run("member", func(t *testing.T) {
		repo := newFakeMessageRepository()
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Common})
		userService.logins[requesterID] = "requester"
		dispatcher := &fakeDispatcher{}
		service := New(repo, &fakeChatService{exists: true}, userService, dispatcher, 4096)

		message, err := service.CreateMessage(context.Background(), requesterID, chatID, "hello", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if message == nil {
			t.Fatal("message is nil")
		}
		if repo.createCalls != 1 {
			t.Fatalf("CreateMessage was called %d times, want 1", repo.createCalls)
		}
		if len(dispatcher.events) != 1 {
			t.Fatalf("published %d events, want 1", len(dispatcher.events))
		}
		if dispatcher.events[0].event.Type != event.CreateMsg {
			t.Fatalf("event type = %v, want %v", dispatcher.events[0].event.Type, event.CreateMsg)
		}
		payload, ok := dispatcher.events[0].event.Payload.(event.CreateMsgEvent)
		if !ok {
			t.Fatalf("payload type = %T, want event.CreateMsgEvent", dispatcher.events[0].event.Payload)
		}
		if payload.MsgID != message.ID {
			t.Fatalf("event message ID = %v, want %v", payload.MsgID, message.ID)
		}
	})
}

func TestCreateMessageWithReply(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000340")
	otherChatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000341")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000342")
	targetID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000343")
	targetAuthorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000344")

	t.Run("same chat", func(t *testing.T) {
		repo := newFakeMessageRepository(model.Message{
			ID:     targetID,
			UserID: targetAuthorID,
			ChatID: chatID,
			Text:   "original",
		})
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Common})
		userService.logins[requesterID] = "requester"
		userService.logins[targetAuthorID] = "author"
		dispatcher := &fakeDispatcher{}
		service := New(repo, &fakeChatService{exists: true}, userService, dispatcher, 4096)

		message, err := service.CreateMessage(context.Background(), requesterID, chatID, "reply", &targetID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if message.ReplyToMessageID == nil || *message.ReplyToMessageID != targetID {
			t.Fatalf("reply_to_message_id = %v, want %v", message.ReplyToMessageID, targetID)
		}
		if message.ReplyTo == nil {
			t.Fatal("reply preview is nil")
		}
		if message.ReplyTo.ID != targetID || message.ReplyTo.UserID != targetAuthorID ||
			message.ReplyTo.UserName != "author" || message.ReplyTo.Text != "original" {
			t.Fatalf("reply preview = %+v", message.ReplyTo)
		}
		if len(dispatcher.events) != 1 {
			t.Fatalf("published %d events, want 1", len(dispatcher.events))
		}
		payload, ok := dispatcher.events[0].event.Payload.(event.CreateMsgEvent)
		if !ok {
			t.Fatalf("payload type = %T, want event.CreateMsgEvent", dispatcher.events[0].event.Payload)
		}
		if payload.ReplyTo == nil || payload.ReplyTo.MsgID != targetID ||
			payload.ReplyTo.UserName != "author" || payload.ReplyTo.Text != "original" {
			t.Fatalf("event reply = %+v", payload.ReplyTo)
		}
	})

	t.Run("other chat", func(t *testing.T) {
		repo := newFakeMessageRepository(model.Message{
			ID:     targetID,
			UserID: targetAuthorID,
			ChatID: otherChatID,
			Text:   "original",
		})
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Common})
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		_, err := service.CreateMessage(context.Background(), requesterID, chatID, "reply", &targetID)
		if !errors.Is(err, errs.ErrMsgNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrMsgNotFound)
		}
		if repo.createCalls != 0 {
			t.Fatalf("CreateMessage was called %d times, want 0", repo.createCalls)
		}
	})

	t.Run("missing target", func(t *testing.T) {
		repo := newFakeMessageRepository()
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: model.Common})
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		_, err := service.CreateMessage(context.Background(), requesterID, chatID, "reply", &targetID)
		if !errors.Is(err, errs.ErrMsgNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrMsgNotFound)
		}
		if repo.createCalls != 0 {
			t.Fatalf("CreateMessage was called %d times, want 0", repo.createCalls)
		}
	})
}

func TestForwardMessage(t *testing.T) {
	sourceChatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000350")
	targetChatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000351")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000352")
	sourceAuthorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000353")
	sourceMessageID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000354")

	repo := newFakeMessageRepository(model.Message{
		ID:     sourceMessageID,
		UserID: sourceAuthorID,
		ChatID: sourceChatID,
		Text:   "original",
	})
	userService := newFakeUserService()
	userService.addUser(model.User{ID: requesterID, ChatID: sourceChatID, Role: model.Common})
	userService.addUser(model.User{ID: requesterID, ChatID: targetChatID, Role: model.Common})
	userService.logins[requesterID] = "requester"
	userService.logins[sourceAuthorID] = "author"
	dispatcher := &fakeDispatcher{}
	service := New(repo, &fakeChatService{exists: true}, userService, dispatcher, 4096)

	message, err := service.ForwardMessage(context.Background(), requesterID, targetChatID, sourceMessageID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if message.UserID != requesterID || message.ChatID != targetChatID || message.Text != "original" {
		t.Fatalf("forwarded message = %+v", message)
	}
	if message.ForwardedFrom == nil ||
		message.ForwardedFrom.UserID != sourceAuthorID ||
		message.ForwardedFrom.UserName != "author" {
		t.Fatalf("forwarded from = %+v", message.ForwardedFrom)
	}
	if message.ReplyTo != nil {
		t.Fatalf("forwarded message unexpectedly has reply: %+v", message.ReplyTo)
	}
	if repo.createCalls != 1 {
		t.Fatalf("CreateMessage was called %d times, want 1", repo.createCalls)
	}
	if len(dispatcher.events) != 1 {
		t.Fatalf("published %d events, want 1", len(dispatcher.events))
	}
	payload, ok := dispatcher.events[0].event.Payload.(event.CreateMsgEvent)
	if !ok {
		t.Fatalf("payload type = %T, want event.CreateMsgEvent", dispatcher.events[0].event.Payload)
	}
	if payload.ForwardedFrom == nil ||
		payload.ForwardedFrom.UserID != sourceAuthorID ||
		payload.ForwardedFrom.UserName != "author" {
		t.Fatalf("event forwarded from = %+v", payload.ForwardedFrom)
	}
}

func TestForwardMessagePreservesOriginalSender(t *testing.T) {
	sourceChatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000360")
	targetChatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000361")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000362")
	forwarderID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000363")
	originalAuthorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000364")
	sourceMessageID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000365")

	repo := newFakeMessageRepository(model.Message{
		ID:            sourceMessageID,
		UserID:        forwarderID,
		ChatID:        sourceChatID,
		Text:          "already forwarded",
		ForwardedFrom: &model.ForwardedFrom{UserID: originalAuthorID, UserName: "original"},
	})
	userService := newFakeUserService()
	userService.addUser(model.User{ID: requesterID, ChatID: sourceChatID, Role: model.Common})
	userService.addUser(model.User{ID: requesterID, ChatID: targetChatID, Role: model.Common})
	userService.logins[requesterID] = "requester"
	userService.logins[originalAuthorID] = "original"
	service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

	message, err := service.ForwardMessage(context.Background(), requesterID, targetChatID, sourceMessageID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if message.ForwardedFrom == nil ||
		message.ForwardedFrom.UserID != originalAuthorID ||
		message.ForwardedFrom.UserName != "original" {
		t.Fatalf("forwarded from = %+v", message.ForwardedFrom)
	}
}

func TestForwardMessageAccess(t *testing.T) {
	sourceChatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000370")
	targetChatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000371")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000372")
	sourceAuthorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000373")
	sourceMessageID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000374")

	t.Run("not a target chat member", func(t *testing.T) {
		repo := newFakeMessageRepository(model.Message{
			ID: sourceMessageID, UserID: sourceAuthorID, ChatID: sourceChatID, Text: "original",
		})
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: sourceChatID, Role: model.Common})
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		_, err := service.ForwardMessage(context.Background(), requesterID, targetChatID, sourceMessageID)
		if !errors.Is(err, errs.ErrChatNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrChatNotFound)
		}
		if repo.createCalls != 0 {
			t.Fatalf("CreateMessage was called %d times, want 0", repo.createCalls)
		}
	})

	t.Run("not a source chat member", func(t *testing.T) {
		repo := newFakeMessageRepository(model.Message{
			ID: sourceMessageID, UserID: sourceAuthorID, ChatID: sourceChatID, Text: "original",
		})
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: targetChatID, Role: model.Common})
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		_, err := service.ForwardMessage(context.Background(), requesterID, targetChatID, sourceMessageID)
		if !errors.Is(err, errs.ErrMsgNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrMsgNotFound)
		}
		if repo.createCalls != 0 {
			t.Fatalf("CreateMessage was called %d times, want 0", repo.createCalls)
		}
	})

	t.Run("missing source message", func(t *testing.T) {
		repo := newFakeMessageRepository()
		userService := newFakeUserService()
		userService.addUser(model.User{ID: requesterID, ChatID: targetChatID, Role: model.Common})
		service := New(repo, &fakeChatService{exists: true}, userService, &fakeDispatcher{}, 4096)

		_, err := service.ForwardMessage(context.Background(), requesterID, targetChatID, sourceMessageID)
		if !errors.Is(err, errs.ErrMsgNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrMsgNotFound)
		}
		if repo.createCalls != 0 {
			t.Fatalf("CreateMessage was called %d times, want 0", repo.createCalls)
		}
	})
}

func TestUpdateForwardedMessageForbidden(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000380")
	msgID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000381")
	authorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000382")

	repo := newFakeMessageRepository(model.Message{
		ID:            msgID,
		UserID:        authorID,
		ChatID:        chatID,
		Text:          "forwarded",
		ForwardedFrom: &model.ForwardedFrom{UserID: uuid.New(), UserName: "original"},
	})
	service := New(repo, &fakeChatService{exists: true}, newFakeUserService(), &fakeDispatcher{}, 4096)

	err := service.UpdateMessage(context.Background(), msgID, "edited", authorID)
	if !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("error = %v, want %v", err, errs.ErrForbidden)
	}
	if repo.updateCalls != 0 {
		t.Fatalf("UpdateMessage was called %d times, want 0", repo.updateCalls)
	}
}

func TestDeleteMessageAccess(t *testing.T) {
	chatID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000320")
	msgID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000321")
	authorID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000322")
	requesterID := uuid.MustParse("018f95a6-8d28-7000-8000-000000000323")

	tests := []struct {
		name              string
		requesterRole     model.Role
		authorRole        model.Role
		requesterInChat   bool
		authorInChat      bool
		requesterIsAuthor bool
		wantErr           error
		wantDeleted       bool
	}{
		{
			name:          "requester is not in chat",
			requesterRole: model.Common,
			authorRole:    model.Common,
			authorInChat:  true,
			wantErr:       errs.ErrChatNotFound,
		},
		{
			name:            "author is not in chat",
			requesterRole:   model.Admin,
			requesterInChat: true,
			wantErr:         errs.ErrUserNotFound,
		},
		{
			name:            "requester has insufficient role",
			requesterRole:   model.Common,
			authorRole:      model.Admin,
			requesterInChat: true,
			authorInChat:    true,
			wantErr:         errs.ErrForbidden,
		},
		{
			name:            "requester role is equal to author role",
			requesterRole:   model.Admin,
			authorRole:      model.Admin,
			requesterInChat: true,
			authorInChat:    true,
			wantErr:         errs.ErrForbidden,
		},
		{
			name:            "moderator deletes another user message",
			requesterRole:   model.Admin,
			authorRole:      model.Common,
			requesterInChat: true,
			authorInChat:    true,
			wantDeleted:     true,
		},
		{
			name:              "author deletes own message",
			requesterRole:     model.Common,
			authorRole:        model.Common,
			requesterIsAuthor: true,
			wantDeleted:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			author := authorID
			if tt.requesterIsAuthor {
				author = requesterID
			}
			repo := newFakeMessageRepository(model.Message{
				ID:     msgID,
				UserID: author,
				ChatID: chatID,
				Text:   "hello",
			})
			userService := newFakeUserService()
			if tt.requesterInChat {
				userService.addUser(model.User{ID: requesterID, ChatID: chatID, Role: tt.requesterRole})
			}
			if tt.authorInChat {
				userService.addUser(model.User{ID: author, ChatID: chatID, Role: tt.authorRole})
			}
			dispatcher := &fakeDispatcher{}
			service := New(repo, &fakeChatService{exists: true}, userService, dispatcher, 4096)

			err := service.DeleteMessage(context.Background(), msgID, requesterID)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				if repo.deleteCalls != 0 {
					t.Fatalf("DeleteMessage was called %d times, want 0", repo.deleteCalls)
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
				t.Fatalf("DeleteMessage was called %d times, want 1", repo.deleteCalls)
			}
		})
	}

	t.Run("missing message", func(t *testing.T) {
		repo := newFakeMessageRepository()
		service := New(repo, &fakeChatService{exists: true}, newFakeUserService(), &fakeDispatcher{}, 4096)

		err := service.DeleteMessage(context.Background(), msgID, requesterID)
		if !errors.Is(err, errs.ErrMsgNotFound) {
			t.Fatalf("error = %v, want %v", err, errs.ErrMsgNotFound)
		}
		if repo.deleteCalls != 0 {
			t.Fatalf("DeleteMessage was called %d times, want 0", repo.deleteCalls)
		}
	})
}
