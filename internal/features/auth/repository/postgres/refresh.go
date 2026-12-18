package postgres

import (
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

const lockCurrentSession = `
WITH active_user AS (
    SELECT id FROM users WHERE id = $1 AND deleted_at IS NULL FOR SHARE
), current_session AS (
    SELECT sessions.id, sessions.expires_at
    FROM sessions
    JOIN active_user ON sessions.user_id = active_user.id
    WHERE sessions.id = $2 AND sessions.refresh_hash = $3
    FOR UPDATE OF sessions
)
`

func (s *Store) RotateSession(ctx context.Context, userID uuid.UUID, oldHash [sha256.Size]byte, session domain.Session) error {
	const query = lockCurrentSession + `
UPDATE sessions
SET refresh_hash = $4, expires_at = $5
FROM current_session
WHERE sessions.id = current_session.id
  AND LEAST(current_session.expires_at, $5) > clock_timestamp()
`
	result, err := s.pool.Exec(ctx, query, userID, session.ID, oldHash[:], session.RefreshHash[:], session.ExpiresAt)
	if err != nil {
		return fmt.Errorf("update session refresh: %w", err)
	}
	if result.RowsAffected() == 0 {
		return domainerr.ErrInvalidRefreshToken
	}
	return nil
}
