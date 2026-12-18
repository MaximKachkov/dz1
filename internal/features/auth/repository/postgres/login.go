package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

func (s *Store) FindActiveCredentials(ctx context.Context, login string) (uuid.UUID, string, error) {
	const query = `SELECT id, password_hash FROM users WHERE login = $1 AND deleted_at IS NULL`
	var userID uuid.UUID
	var passwordHash string
	if err := s.pool.QueryRow(ctx, query, login).Scan(&userID, &passwordHash); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, "", domainerr.ErrUserNotFound
		}
		return uuid.Nil, "", fmt.Errorf("select login credentials: %w", err)
	}
	return userID, passwordHash, nil
}

func (s *Store) CreateSession(ctx context.Context, userID uuid.UUID, session domain.Session) error {
	const query = `
INSERT INTO sessions (id, user_id, refresh_hash, expires_at)
SELECT $2, id, $3, $4
FROM users
WHERE id = $1 AND deleted_at IS NULL
FOR UPDATE
`
	// Recheck activity under a row lock because bcrypt runs after the credential lookup.
	result, err := s.pool.Exec(ctx, query, userID, session.ID, session.RefreshHash[:], session.ExpiresAt)
	if err != nil {
		return fmt.Errorf("insert login session: %w", err)
	}
	if result.RowsAffected() == 0 {
		return domainerr.ErrUserNotFound
	}
	return nil
}
