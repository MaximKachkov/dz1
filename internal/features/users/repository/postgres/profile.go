package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

type Store struct {
	pool               *pgxpool.Pool
	deleteUserSessions func(context.Context, pgx.Tx, uuid.UUID) error
}

func NewStore(pool *pgxpool.Pool, deleteUserSessions func(context.Context, pgx.Tx, uuid.UUID) error) *Store {
	return &Store{pool: pool, deleteUserSessions: deleteUserSessions}
}

func (s *Store) FindActiveUser(ctx context.Context, id uuid.UUID) (domain.User, error) {
	const query = `
SELECT id, login, email, age, description
FROM users
WHERE id = $1 AND deleted_at IS NULL
`
	return scanProfile(s.pool.QueryRow(ctx, query, id), "select active user")
}

func (s *Store) UpdateActiveProfile(ctx context.Context, id uuid.UUID, age *int, description *string) (domain.User, error) {
	const query = `
UPDATE users
SET age = COALESCE($2, age),
    description = COALESCE($3, description)
WHERE id = $1 AND deleted_at IS NULL
RETURNING id, login, email, age, description
`
	return scanProfile(s.pool.QueryRow(ctx, query, id, age, description), "update active profile")
}

func (s *Store) DeleteActiveProfile(ctx context.Context, id uuid.UUID) error {
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `
UPDATE users SET deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL
`, id)
		if err != nil {
			return fmt.Errorf("mark user deleted: %w", err)
		}
		if result.RowsAffected() == 0 {
			return domainerr.ErrUserNotFound
		}

		// A new statement snapshot sees sessions committed while the UPDATE waited on the user lock.
		return s.deleteUserSessions(ctx, tx, id)
	})
	if err != nil {
		return fmt.Errorf("delete active profile: %w", err)
	}
	return nil
}

func scanProfile(row pgx.Row, operation string) (domain.User, error) {
	var user domain.User
	err := row.Scan(&user.ID, &user.Login, &user.Email, &user.Age, &user.Description)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domainerr.ErrUserNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("%s: %w", operation, err)
	}
	return user, nil
}
