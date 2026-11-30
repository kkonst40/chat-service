package eventbus

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
)

type fakeLoginCache struct {
	logins map[uuid.UUID]string
	setErr error
	getErr error
}

func (f *fakeLoginCache) GetUserLogins(context.Context, []uuid.UUID) (map[uuid.UUID]string, error) {
	return f.logins, f.getErr
}

func (f *fakeLoginCache) SetUserLogins(_ context.Context, logins map[uuid.UUID]string) error {
	if f.setErr != nil {
		return f.setErr
	}
	if f.logins == nil {
		f.logins = make(map[uuid.UUID]string)
	}
	for id, login := range logins {
		f.logins[id] = login
	}
	return nil
}

func newTestLoginUpdate(t *testing.T, userID uuid.UUID, login string) eventEnvelope {
	t.Helper()

	payload, err := json.Marshal(loginUpdatePayload{UserID: userID, Login: login})
	require.NoError(t, err)

	return eventEnvelope{
		ID:            uuid.New(),
		Type:          eventTypeLoginUpdate,
		SchemaVersion: currentSchemaVersion,
		OccurredAt:    time.Now().UTC(),
		Payload:       payload,
	}
}

func newTestSessionInvalidation(t *testing.T, sessionID uuid.UUID, ttlDays int) eventEnvelope {
	t.Helper()

	payload, err := json.Marshal(sessionInvalidationPayload{SessionID: sessionID, TTLDays: ttlDays})
	require.NoError(t, err)

	return eventEnvelope{
		ID:            uuid.New(),
		Type:          eventTypeSessionInvalidation,
		SchemaVersion: currentSchemaVersion,
		OccurredAt:    time.Now().UTC(),
		Payload:       payload,
	}
}

func mustMarshal(t *testing.T, envelope eventEnvelope) []byte {
	t.Helper()

	data, err := json.Marshal(envelope)
	require.NoError(t, err)
	return data
}

func TestHandleMessageLoginUpdate(t *testing.T) {
	t.Parallel()

	userID := uuid.MustParse("0197c1a2-7d3f-7c4b-9a11-3f4f6c8a2b10")
	data := mustMarshal(t, newTestLoginUpdate(t, userID, "alice"))

	cache := &fakeLoginCache{}
	consumer := &Consumer{loginCache: cache}

	require.NoError(t, consumer.handleMessage(context.Background(), data))
	require.Equal(t, "alice", cache.logins[userID])
}

func TestHandleMessageMalformedIsPoison(t *testing.T) {
	t.Parallel()

	cache := &fakeLoginCache{}
	consumer := &Consumer{loginCache: cache}

	err := consumer.handleMessage(context.Background(), []byte(`{"id":`))
	require.ErrorIs(t, err, errPoisonMessage)
}

func TestHandleMessageSessionInvalidationIsIgnored(t *testing.T) {
	t.Parallel()

	data := mustMarshal(t, newTestSessionInvalidation(t, uuid.New(), 30))

	cache := &fakeLoginCache{}
	consumer := &Consumer{loginCache: cache}

	require.NoError(t, consumer.handleMessage(context.Background(), data))
	require.Empty(t, cache.logins)
}

func TestHandleMessageCacheFailureIsTransient(t *testing.T) {
	t.Parallel()

	data := mustMarshal(t, newTestLoginUpdate(t, uuid.New(), "alice"))
	consumer := &Consumer{loginCache: &fakeLoginCache{setErr: errors.New("redis unavailable")}}

	err := consumer.handleMessage(context.Background(), data)
	require.Error(t, err)
	require.NotErrorIs(t, err, errPoisonMessage)
}
