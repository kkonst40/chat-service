package eventbus

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"
)

// The SSO service is the producer of these events. The descriptive contract
// lives in docs/user-events.md; chat-service keeps its own consumer-side
// representation so it does not depend on an external Go module.
const (
	topicUserEvents      = "user-events"
	currentSchemaVersion = 1
)

type eventType string

const (
	eventTypeLoginUpdate         eventType = "LOGIN_UPDATE"
	eventTypeSessionInvalidation eventType = "SESSION_INVALIDATION"
)

var (
	errMalformedEnvelope        = errors.New("malformed event envelope")
	errUnsupportedEventType     = errors.New("unsupported event type")
	errUnsupportedSchemaVersion = errors.New("unsupported event schema version")
	errInvalidPayload           = errors.New("invalid event payload")
)

type eventEnvelope struct {
	ID            uuid.UUID       `json:"id"`
	Type          eventType       `json:"type"`
	SchemaVersion int             `json:"schema_version"`
	OccurredAt    time.Time       `json:"occurred_at"`
	Payload       json.RawMessage `json:"payload"`
}

type loginUpdatePayload struct {
	UserID uuid.UUID `json:"user_id"`
	Login  string    `json:"login"`
}

type sessionInvalidationPayload struct {
	SessionID uuid.UUID `json:"session_id"`
	TTLDays   int       `json:"ttl_days"`
}

func (e eventEnvelope) validate() error {
	switch {
	case e.ID == uuid.Nil():
		return fmt.Errorf("%w: id is empty", errMalformedEnvelope)
	case e.Type == "":
		return fmt.Errorf("%w: type is empty", errMalformedEnvelope)
	case e.SchemaVersion == 0:
		return fmt.Errorf("%w: schema_version is empty", errMalformedEnvelope)
	case e.OccurredAt.IsZero():
		return fmt.Errorf("%w: occurred_at is empty", errMalformedEnvelope)
	case len(e.Payload) == 0:
		return fmt.Errorf("%w: payload is empty", errInvalidPayload)
	case !json.Valid(e.Payload):
		return fmt.Errorf("%w: payload is not valid JSON", errInvalidPayload)
	}

	if e.SchemaVersion != currentSchemaVersion {
		return fmt.Errorf(
			"%w: got %d, want %d",
			errUnsupportedSchemaVersion,
			e.SchemaVersion,
			currentSchemaVersion,
		)
	}

	switch e.Type {
	case eventTypeLoginUpdate:
		var payload loginUpdatePayload
		if err := e.payloadAs(&payload); err != nil {
			return err
		}
		if payload.UserID == uuid.Nil() {
			return fmt.Errorf("%w: user_id is empty", errInvalidPayload)
		}
		if strings.TrimSpace(payload.Login) == "" {
			return fmt.Errorf("%w: login is empty", errInvalidPayload)
		}

	case eventTypeSessionInvalidation:
		var payload sessionInvalidationPayload
		if err := e.payloadAs(&payload); err != nil {
			return err
		}
		if payload.SessionID == uuid.Nil() {
			return fmt.Errorf("%w: session_id is empty", errInvalidPayload)
		}
		if payload.TTLDays <= 0 {
			return fmt.Errorf("%w: ttl_days must be positive", errInvalidPayload)
		}

	default:
		return fmt.Errorf("%w: %q", errUnsupportedEventType, e.Type)
	}

	return nil
}

func (e eventEnvelope) payloadAs(dst any) error {
	if len(e.Payload) == 0 {
		return fmt.Errorf("%w: payload is empty", errInvalidPayload)
	}

	if err := json.Unmarshal(e.Payload, dst); err != nil {
		return fmt.Errorf("%w: %w", errInvalidPayload, err)
	}

	return nil
}

func decodeEvent(data []byte) (eventEnvelope, error) {
	var envelope eventEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return eventEnvelope{}, fmt.Errorf("%w: %w", errMalformedEnvelope, err)
	}

	if err := envelope.validate(); err != nil {
		return eventEnvelope{}, err
	}

	return envelope, nil
}
