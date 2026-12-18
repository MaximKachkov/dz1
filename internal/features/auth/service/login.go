package service

import (
	"context"
	"errors"
	"fmt"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

type LoginInput struct {
	Login    string
	Password string
}

func (s *Service) Login(ctx context.Context, input LoginInput) (Tokens, error) {
	login := normalizeLogin(input.Login)
	if !domain.IsNormalizedLogin(login) || len(input.Password) > maxPasswordBytes {
		return Tokens{}, domainerr.ErrInvalidCredentials
	}

	userID, passwordHash, err := s.store.FindActiveCredentials(ctx, login)
	userNotFound := errors.Is(err, domainerr.ErrUserNotFound)
	switch {
	case userNotFound:
		if err := s.passwords.CompareUnknown(input.Password); err != nil {
			return Tokens{}, fmt.Errorf("check dummy password: %w", err)
		}
		return Tokens{}, domainerr.ErrInvalidCredentials
	case err != nil:
		return Tokens{}, fmt.Errorf("look up login credentials: %w", err)
	}
	matches, err := s.passwords.Compare(passwordHash, input.Password)
	if err == nil && !matches {
		return Tokens{}, domainerr.ErrInvalidCredentials
	}
	if err != nil {
		return Tokens{}, fmt.Errorf("check password: %w", err)
	}

	tokens, session, err := s.tokens.Issue(userID)
	if err != nil {
		return Tokens{}, err
	}
	if err := s.store.CreateSession(ctx, userID, session); err != nil {
		if errors.Is(err, domainerr.ErrUserNotFound) {
			return Tokens{}, domainerr.ErrInvalidCredentials
		}
		return Tokens{}, fmt.Errorf("save login session: %w", err)
	}
	return tokens, nil
}
