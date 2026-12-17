package service

import (
	"context"

	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

type UpdateProfileInput struct {
	Age         *int
	Description *string
}

func (s *Service) UpdateOwnProfile(ctx context.Context, id uuid.UUID, input UpdateProfileInput) (domain.User, error) {
	if err := input.validate(); err != nil {
		if _, activeErr := s.store.FindActiveUser(ctx, id); activeErr != nil {
			return domain.User{}, activeErr
		}
		return domain.User{}, err
	}
	return s.store.UpdateActiveProfile(ctx, id, input.Age, input.Description)
}

func (input UpdateProfileInput) validate() error {
	if input.Age == nil && input.Description == nil {
		return &domainerr.ValidationError{Message: "Provide age or description."}
	}
	if input.Age != nil {
		if err := domain.ValidateAge(*input.Age); err != nil {
			return err
		}
	}
	if input.Description != nil {
		if err := domain.ValidateDescription(*input.Description); err != nil {
			return err
		}
	}
	return nil
}
