package service

import (
	"context"

	"github.com/google/uuid"

	"users-api/internal/core/domain"
)

type ProfileStore interface {
	FindActiveUser(ctx context.Context, id uuid.UUID) (domain.User, error)
	UpdateActiveProfile(ctx context.Context, id uuid.UUID, age *int, description *string) (domain.User, error)
	DeleteActiveProfile(ctx context.Context, id uuid.UUID) error
}

type Service struct {
	store ProfileStore
}

func NewService(store ProfileStore) *Service {
	return &Service{store: store}
}

func (s *Service) ReadOwnProfile(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return s.store.FindActiveUser(ctx, id)
}

func (s *Service) DeleteOwnProfile(ctx context.Context, id uuid.UUID) error {
	return s.store.DeleteActiveProfile(ctx, id)
}
