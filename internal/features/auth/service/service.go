package service

import (
	"context"
	"crypto/sha256"

	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/token"
)

type Store interface {
	CreateUserAndSession(ctx context.Context, user domain.User, session domain.Session) error
	FindActiveCredentials(ctx context.Context, login string) (userID uuid.UUID, passwordHash string, err error)
	CreateSession(ctx context.Context, userID uuid.UUID, session domain.Session) error
	RotateSession(ctx context.Context, userID uuid.UUID, oldHash [sha256.Size]byte, session domain.Session) error
	DeleteSession(ctx context.Context, userID, sessionID uuid.UUID, hash [sha256.Size]byte) error
}

type TokenManager interface {
	Issue(userID uuid.UUID) (token.Tokens, domain.Session, error)
	Rotate(userID, sessionID uuid.UUID) (token.Tokens, domain.Session, error)
	VerifyRefreshToken(raw string) (userID, sessionID uuid.UUID, err error)
	HashRefresh(raw string) [sha256.Size]byte
}
type PasswordHasher interface {
	Hash(plain string) (string, error)
	Compare(hash, plain string) (bool, error)
	CompareUnknown(plain string) error
}
type Tokens = token.Tokens

type Service struct {
	store     Store
	tokens    TokenManager
	passwords PasswordHasher
}

func NewService(store Store, tokens TokenManager, passwords PasswordHasher) *Service {
	return &Service{store: store, tokens: tokens, passwords: passwords}
}
