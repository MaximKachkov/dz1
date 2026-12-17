package service

import (
	"context"
	"crypto/sha256"
	"fmt"
)

func (s *Service) Logout(ctx context.Context, raw string) error {
	userID, sessionID, err := s.verifyRefreshToken(raw)
	if err != nil {
		return err
	}
	if err := s.store.DeleteSession(ctx, userID, sessionID, sha256.Sum256([]byte(raw))); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}
