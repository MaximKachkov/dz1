package postgres

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/google/uuid"

	"users-api/internal/core/errors"
)

func (s *Store) DeleteSession(ctx context.Context, userID, sessionID uuid.UUID, hash [sha256.Size]byte) error {
	const query = lockCurrentSession + `
DELETE FROM sessions
USING current_session
WHERE sessions.id = current_session.id
  AND current_session.expires_at > clock_timestamp()
`
	result, err := s.pool.Exec(ctx, query, userID, sessionID, hash[:])
	if err != nil {
		return fmt.Errorf("delete session row: %w", err)
	}
	if result.RowsAffected() == 0 {
		return domainerr.ErrInvalidRefreshToken
	}
	return nil
}
