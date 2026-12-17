package service

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

// Missing users use a dummy bcrypt hash with bcrypt.DefaultCost (10).
const dummyPasswordHash = "$2a$10$0ViizhPzqLFp6.tDCmLbuenHX2cJ26m0i5t6D4OUVi6vTv1l2Lv.y"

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
		passwordHash = dummyPasswordHash
	case err != nil:
		return Tokens{}, fmt.Errorf("look up login credentials: %w", err)
	}
	err = bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(input.Password))
	if userNotFound || errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return Tokens{}, domainerr.ErrInvalidCredentials
	}
	if err != nil {
		return Tokens{}, fmt.Errorf("check password: %w", err)
	}

	tokens, session, err := s.issueTokens(userID)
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
