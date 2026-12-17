package service

import (
	"context"
	"crypto/sha256"

	"github.com/google/uuid"

	"users-api/internal/core/domain"
)

type Store interface {
	CreateUserAndSession(ctx context.Context, user domain.User, session domain.Session) error
	FindActiveCredentials(ctx context.Context, login string) (userID uuid.UUID, passwordHash string, err error)
	CreateSession(ctx context.Context, userID uuid.UUID, session domain.Session) error
	RotateSession(ctx context.Context, userID uuid.UUID, oldHash [sha256.Size]byte, session domain.Session) error
	DeleteSession(ctx context.Context, userID, sessionID uuid.UUID, hash [sha256.Size]byte) error
}

type Service struct {
	store  Store
	tokens TokenSettings
}

func NewService(store Store, tokens TokenSettings) *Service {
	return &Service{store: store, tokens: tokens}
}
