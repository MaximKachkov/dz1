package domain

import "github.com/google/uuid"

type PublicProfile struct {
	ID          uuid.UUID
	Login       string
	Age         int
	Description string
}
