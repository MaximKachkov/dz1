package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

func (s *Store) IsActiveUser(ctx context.Context, id uuid.UUID) (bool, error) {
	const query = `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND deleted_at IS NULL)`
	var active bool
	if err := s.pool.QueryRow(ctx, query, id).Scan(&active); err != nil {
		return false, fmt.Errorf("check whether user is active: %w", err)
	}
	return active, nil
}

func (s *Store) SearchActiveUsers(ctx context.Context, requester uuid.UUID, prefix, after string, limit int) ([]domain.PublicProfile, error) {
	// The same snapshot checks the requester and reads the results. The left join
	// retains a row for an active requester when the page has no matches.
	const query = `
SELECT page.id, page.login, page.age, page.description
FROM users AS requester
LEFT JOIN (
    SELECT id, login, age, description
    FROM users
    WHERE deleted_at IS NULL
      AND starts_with(login, $2)
      AND login COLLATE "C" > $3
    ORDER BY login COLLATE "C"
    LIMIT $4
) AS page ON TRUE
WHERE requester.id = $1 AND requester.deleted_at IS NULL
ORDER BY page.login COLLATE "C"
`
	rows, err := s.pool.Query(ctx, query, requester, prefix, after, limit)
	if err != nil {
		return nil, fmt.Errorf("query active users: %w", err)
	}
	defer rows.Close()

	users := make([]domain.PublicProfile, 0, limit)
	requesterActive := false
	for rows.Next() {
		requesterActive = true
		var id *uuid.UUID
		var login, description *string
		var age *int
		if err := rows.Scan(&id, &login, &age, &description); err != nil {
			return nil, fmt.Errorf("scan public profile: %w", err)
		}
		if id != nil {
			users = append(users, domain.PublicProfile{ID: *id, Login: *login, Age: *age, Description: *description})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read active users: %w", err)
	}
	if !requesterActive {
		return nil, domainerr.ErrUserNotFound
	}
	return users, nil
}
