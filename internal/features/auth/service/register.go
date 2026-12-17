package service

import (
	"context"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

const maxPasswordBytes = 72

type RegisterInput struct {
	Login       string
	Email       string
	Password    string
	Age         int
	Description string
}

func (s *Service) Register(ctx context.Context, input RegisterInput) (Tokens, error) {
	input, err := normalizeRegistration(input)
	if err != nil {
		return Tokens{}, err
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return Tokens{}, fmt.Errorf("hash password: %w", err)
	}
	userID, err := uuid.NewRandom()
	if err != nil {
		return Tokens{}, fmt.Errorf("generate user ID: %w", err)
	}
	tokens, session, err := s.issueTokens(userID)
	if err != nil {
		return Tokens{}, err
	}

	user := domain.User{
		ID: userID, Login: input.Login, Email: input.Email, PasswordHash: string(passwordHash),
		Age: input.Age, Description: input.Description,
	}
	if err := s.store.CreateUserAndSession(ctx, user, session); err != nil {
		return Tokens{}, fmt.Errorf("register user: %w", err)
	}
	return tokens, nil
}

func normalizeLogin(login string) string {
	return strings.ToLower(strings.TrimSpace(login))
}

func normalizeRegistration(input RegisterInput) (RegisterInput, error) {
	input.Login = normalizeLogin(input.Login)
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))

	if !domain.IsNormalizedLogin(input.Login) {
		return RegisterInput{}, &domainerr.ValidationError{Field: "login", Message: "Use 3 to 32 characters from a-z, 0-9 and _."}
	}
	address, err := mail.ParseAddress(input.Email)
	if err != nil || address.Address != input.Email || len(input.Email) > 254 {
		return RegisterInput{}, &domainerr.ValidationError{Field: "email", Message: "Enter a valid email address of at most 254 UTF-8 bytes."}
	}
	if utf8.RuneCountInString(input.Password) < 8 || len(input.Password) > maxPasswordBytes {
		return RegisterInput{}, &domainerr.ValidationError{Field: "password", Message: "Use at least 8 characters and at most 72 UTF-8 bytes."}
	}
	if err := domain.ValidateAge(input.Age); err != nil {
		return RegisterInput{}, err
	}
	if err := domain.ValidateDescription(input.Description); err != nil {
		return RegisterInput{}, err
	}
	return input, nil
}
