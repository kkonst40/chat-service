package user

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	errs "github.com/kkonst40/chat-service/internal/domain/errors"
	"github.com/kkonst40/chat-service/internal/domain/event"
	"github.com/kkonst40/chat-service/internal/domain/model"
	"github.com/kkonst40/chat-service/internal/repository"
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

type publishedEvent struct {
	event   event.Event
	userIDs []uuid.UUID
}

type fakeDispatcher struct {
	events []publishedEvent
}

func (d *fakeDispatcher) Publish(e event.Event, userIDs ...uuid.UUID) {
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
			service := New(repo, nil, nil, nil)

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
	service := New(repo, nil, nil, nil)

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
	service := New(repo, nil, nil, nil)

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
	service := New(repo, nil, nil, nil)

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
	service := New(repo, nil, nil, nil)

	err := service.UpdateUserRole(context.Background(), chatID, targetID, model.Admin, requesterID)
	if !errors.Is(err, errs.ErrUserNotFound) {
		t.Fatalf("error = %v, want %v", err, errs.ErrUserNotFound)
	}
	if repo.updateRoleCall != 0 {
		t.Fatalf("UpdateUserRole was called %d times, want 0", repo.updateRoleCall)
	}
}
