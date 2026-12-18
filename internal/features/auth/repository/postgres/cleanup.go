package postgres

import (
	"context"
	"fmt"
)

func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	const query = "DELETE FROM sessions WHERE expires_at <= statement_timestamp()"
	if _, err := s.pool.Exec(ctx, query); err != nil {
		return fmt.Errorf("delete expired sessions: %w", err)
	}
	return nil
}
