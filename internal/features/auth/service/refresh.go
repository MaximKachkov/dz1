package service

import (
	"context"
	"fmt"
)

func (s *Service) Refresh(ctx context.Context, raw string) (Tokens, error) {
	userID, sessionID, err := s.tokens.VerifyRefreshToken(raw)
	if err != nil {
		return Tokens{}, err
	}
	tokens, session, err := s.tokens.Rotate(userID, sessionID)
	if err != nil {
		return Tokens{}, err
	}
	if err := s.store.RotateSession(ctx, userID, s.tokens.HashRefresh(raw), session); err != nil {
		return Tokens{}, fmt.Errorf("rotate session: %w", err)
	}
	return tokens, nil
}
