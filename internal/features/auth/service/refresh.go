package service

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/google/uuid"

	"users-api/internal/core/errors"
)

func (s *Service) Refresh(ctx context.Context, raw string) (Tokens, error) {
	userID, sessionID, err := s.verifyRefreshToken(raw)
	if err != nil {
		return Tokens{}, err
	}

	refreshID, err := uuid.NewRandom()
	if err != nil {
		return Tokens{}, fmt.Errorf("generate refresh token ID: %w", err)
	}
	tokens, session, err := s.issueTokenPair(userID, sessionID, refreshID)
	if err != nil {
		return Tokens{}, err
	}
	if err := s.store.RotateSession(ctx, userID, sha256.Sum256([]byte(raw)), session); err != nil {
		return Tokens{}, fmt.Errorf("rotate session: %w", err)
	}
	return tokens, nil
}

func (s *Service) verifyRefreshToken(raw string) (userID, sessionID uuid.UUID, err error) {
	claims, err := verifyToken(raw, s.tokens.RefreshSecret, refreshTokenType)
	if err != nil {
		return uuid.Nil, uuid.Nil, domainerr.ErrInvalidRefreshToken
	}
	userID, err = tokenUUID(claims.Subject)
	if err != nil {
		return uuid.Nil, uuid.Nil, domainerr.ErrInvalidRefreshToken
	}
	sessionID, err = claims.refreshSessionID()
	if err != nil {
		return uuid.Nil, uuid.Nil, domainerr.ErrInvalidRefreshToken
	}
	return userID, sessionID, nil
}

func (claims tokenClaims) refreshSessionID() (uuid.UUID, error) {
	// Refresh tokens issued before the first rotation carry the session ID in jti.
	if claims.SessionID == "" {
		return tokenUUID(claims.ID)
	}
	return tokenUUID(claims.SessionID)
}
