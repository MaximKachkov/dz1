package main

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"users-api/internal/core/repository/postgres"
	"users-api/internal/core/token"
	authpostgres "users-api/internal/features/auth/repository/postgres"
	"users-api/internal/testutil/postgres"
)

func TestSessionCleanupWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testpostgres.NewSchema(t, ctx)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	settings := token.Settings{
		AccessSecret: "integration-access-secret", RefreshSecret: "integration-refresh-secret",
		AccessTTL: time.Minute, RefreshTTL: time.Hour,
	}
	router := newRouter(pool, settings, slog.Default())
	first := registerForProfile(t, router,
		`{"login":"alice","email":"alice@example.com","password":"secret 123","age":25}`)
	second := readTokenPair(t, postLogin(t, router, "alice", "secret 123"))
	expire := func(raw string) {
		t.Helper()
		claims := readRefreshClaims(t, raw, settings.RefreshSecret)
		sessionID := claims.ID
		if claims.SessionID != "" {
			sessionID = claims.SessionID
		}
		if _, err := pool.Exec(ctx, "UPDATE sessions SET expires_at = statement_timestamp() WHERE id = $1", sessionID); err != nil {
			t.Fatal(err)
		}
	}
	expire(first.RefreshToken)
	store := authpostgres.NewStore(pool)
	done := make(chan struct{})
	cleaned := make(chan error, 1)
	go func() {
		defer close(done)
		cleanExpiredSessions(ctx, slog.Default(), 100*time.Millisecond, func(cleanupCtx context.Context) error {
			err := store.DeleteExpiredSessions(cleanupCtx)
			select {
			case cleaned <- err:
			case <-cleanupCtx.Done():
			}
			return err
		})
	}()
	defer func() {
		cancel()
		<-done
	}()
	awaitCleanup := func(want int) {
		t.Helper()
		for {
			select {
			case err := <-cleaned:
				if err != nil {
					t.Fatal(err)
				}
				var count int
				if err := pool.QueryRow(ctx, "SELECT count(*) FROM sessions").Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count == want {
					return
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %d sessions: %v", want, ctx.Err())
			}
		}
	}
	awaitCleanup(1)
	if res := postRefresh(router, first.RefreshToken); res.Code != http.StatusUnauthorized {
		t.Fatalf("expired session returned HTTP %d", res.Code)
	}
	res := postRefresh(router, second.RefreshToken)
	if res.Code != http.StatusOK {
		t.Fatalf("active session returned HTTP %d", res.Code)
	}
	rotated := readTokenPair(t, res)
	expire(rotated.RefreshToken)
	awaitCleanup(0)
}
