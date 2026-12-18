package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) CreateUserAndSession(ctx context.Context, user domain.User, session domain.Session) error {
	const query = `
WITH new_user AS (
    INSERT INTO users (id, login, email, password_hash, age, description)
    VALUES ($1, $2, $3, $4, $5, $6)
    RETURNING id
)
INSERT INTO sessions (id, user_id, refresh_hash, expires_at)
SELECT $7, id, $8, $9 FROM new_user
`
	_, err := s.pool.Exec(ctx, query, user.ID, user.Login, user.Email, user.PasswordHash,
		user.Age, user.Description, session.ID, session.RefreshHash[:], session.ExpiresAt)
	if err == nil {
		return nil
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "users_login_unique":
			return fmt.Errorf("%w: %w", domainerr.ErrLoginTaken, err)
		case "users_email_unique":
			return fmt.Errorf("%w: %w", domainerr.ErrEmailTaken, err)
		}
	}
	return fmt.Errorf("insert user and session: %w", err)
}
