package model

import "uuid"

// UserInfo describes a user account returned by the external identity service.
type UserInfo struct {
	ID    uuid.UUID
	Login string
}
