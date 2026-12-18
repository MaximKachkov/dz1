package service

import (
	"context"

	"fmt"
)

func (s *Service) Logout(ctx context.Context, raw string) error {
	userID, sessionID, err := s.tokens.VerifyRefreshToken(raw)
	if err != nil {
		return err
	}
	if err := s.store.DeleteSession(ctx, userID, sessionID, s.tokens.HashRefresh(raw)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}
