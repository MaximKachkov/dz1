package domain

import (
	"crypto/sha256"
	"time"

	"github.com/google/uuid"
)

type Session struct {
	ID          uuid.UUID
	RefreshHash [sha256.Size]byte
	ExpiresAt   time.Time
}
