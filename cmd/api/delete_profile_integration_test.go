package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"users-api/internal/core/repository/postgres"
	"users-api/internal/core/token"
	authservice "users-api/internal/features/auth/service"
	"users-api/internal/testutil/postgres"
)

func TestDeleteOwnProfileWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testpostgres.NewSchema(t, ctx)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	router := newRouter(pool, token.Settings{
		AccessSecret: "integration-access-secret", RefreshSecret: "integration-refresh-secret",
		AccessTTL: time.Minute, RefreshTTL: time.Hour,
	}, slog.Default())
	owner := registerForProfile(t, router,
		`{"login":"alice","email":"alice@example.com","password":"long password","age":25}`)
	sibling := readTokenPair(t, postLogin(t, router, "alice", "long password"))
	observer := registerForProfile(t, router,
		`{"login":"observer","email":"observer@example.com","password":"long password","age":29}`)
	ownerID := tokenSubject(t, owner.AccessToken)
	authorization := "Bearer " + owner.AccessToken

	requireAliceVisible := func(wantCount int) {
		t.Helper()
		res := getUsers(router, "Bearer "+observer.AccessToken, "?q=alice")
		var page struct {
			Users []struct{ Login string }
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &page) != nil ||
			page.Users == nil || len(page.Users) != wantCount || (wantCount == 1 && page.Users[0].Login != "alice") {
			t.Fatalf("expected %d matching profiles, got HTTP %d: %s", wantCount, res.Code, res.Body)
		}
	}
	requireOwnerState := func(wantDeleted bool, wantSessions int) {
		t.Helper()
		var deleted bool
		var sessions int
		err := pool.QueryRow(ctx, `
SELECT deleted_at IS NOT NULL, (SELECT count(*) FROM sessions WHERE user_id = users.id)
FROM users WHERE id = $1
`, ownerID).Scan(&deleted, &sessions)
		if err != nil {
			t.Fatal(err)
		}
		if deleted != wantDeleted || sessions != wantSessions {
			t.Fatalf("deleted = %v and sessions = %d, want %v and %d", deleted, sessions, wantDeleted, wantSessions)
		}
	}
	requireUnauthorizedProfile(t, deleteOwnProfile(ctx, router, ""))
	requireUnauthorizedProfile(t, deleteOwnProfile(ctx, router, "Bearer "+owner.RefreshToken))
	requireAliceVisible(1)
	requireOwnerState(false, 2)

	// Force a failure when deleting sessions after updating the user.
	if _, err := pool.Exec(ctx, `
CREATE FUNCTION reject_session_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'session deletion rejected by test';
END;
$$;
CREATE TRIGGER reject_session_delete BEFORE DELETE ON sessions
FOR EACH STATEMENT EXECUTE FUNCTION reject_session_delete();
`); err != nil {
		t.Fatal(err)
	}
	requireAuthError(t, deleteOwnProfile(ctx, router, authorization), http.StatusInternalServerError,
		"internal_error", "An unexpected error occurred.", "")
	requireOwnerState(false, 2)
	requireAliceVisible(1)
	if _, err := pool.Exec(ctx, "DROP TRIGGER reject_session_delete ON sessions"); err != nil {
		t.Fatal(err)
	}

	if res := deleteOwnProfile(ctx, router, authorization); res.Code != http.StatusNoContent ||
		res.Body.Len() != 0 || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected empty HTTP 204 with no-store, got HTTP %d: %s", res.Code, res.Body)
	}
	requireOwnerState(true, 0)
	requireAliceVisible(0)
	readTokenPair(t, postRefresh(router, observer.RefreshToken))
	requireAuthError(t, postLogin(t, router, "alice", "long password"), http.StatusUnauthorized,
		"invalid_credentials", "Invalid login or password.", "")
	for _, pair := range []authservice.Tokens{owner, sibling} {
		bearer := "Bearer " + pair.AccessToken
		requireUnauthorizedProfile(t, getOwnProfile(router, bearer))
		requireUnauthorizedProfile(t, patchOwnProfile(router, bearer, `{"age":30}`))
		requireUnauthorizedProfile(t, deleteOwnProfile(ctx, router, bearer))
		requireUnauthorizedProfile(t, getUsers(router, bearer, ""))
		requireInvalidRefresh(t, postRefresh(router, pair.RefreshToken))
		requireInvalidRefresh(t, postLogout(router, pair.RefreshToken))
	}
	for _, conflict := range []struct{ body, field, message string }{
		{`{"login":"ALICE","email":"new@example.com","password":"long password","age":30}`,
			"login", "Login is already taken."},
		{`{"login":"new","email":"ALICE@example.com","password":"long password","age":30}`,
			"email", "Email is already taken."},
	} {
		req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(conflict.body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		var body struct {
			Error struct{ Code, Message, Field string }
		}
		if res.Code != http.StatusConflict || json.Unmarshal(res.Body.Bytes(), &body) != nil ||
			body.Error.Code != conflict.field+"_taken" || body.Error.Message != conflict.message || body.Error.Field != conflict.field {
			t.Fatalf("expected conflict for %s, got HTTP %d: %s", conflict.field, res.Code, res.Body)
		}
	}
}

func TestDeleteOwnProfileWaitsForLoginWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testpostgres.NewSchema(t, ctx)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	router := newRouter(pool, token.Settings{
		AccessSecret: "integration-access-secret", RefreshSecret: "integration-refresh-secret",
		AccessTTL: time.Minute, RefreshTTL: time.Hour,
	}, slog.Default())
	owner := registerForProfile(t, router,
		`{"login":"alice","email":"alice@example.com","password":"long password","age":25}`)
	ownerID := tokenSubject(t, owner.AccessToken)

	// Pause the real login at insertion, after it has locked the user row.
	if _, err := pool.Exec(ctx, `
CREATE FUNCTION pause_login_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(TG_ARGV[0]::bigint);
    RETURN NEW;
END;
$$;
`); err != nil {
		t.Fatal(err)
	}
	gate, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(ctx)
	var gatePID int32
	if err := gate.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&gatePID); err != nil {
		t.Fatal(err)
	}
	if _, err := gate.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(gatePID)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, fmt.Sprintf(`
CREATE TRIGGER pause_login_insert BEFORE INSERT ON sessions
FOR EACH ROW EXECUTE FUNCTION pause_login_insert('%d');
`, gatePID)); err != nil {
		t.Fatal(err)
	}

	loggedIn := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/auth/login",
			strings.NewReader(`{"login":"alice","password":"long password"}`)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		loggedIn <- res
	}()
	loginPID := waitForBlockedRequest(t, ctx, pool, gatePID, loggedIn)
	deleted := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		deleted <- deleteOwnProfile(ctx, router, "Bearer "+owner.AccessToken)
	}()
	waitForBlockedRequest(t, ctx, pool, loginPID, deleted)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var newPair authservice.Tokens
	select {
	case res := <-loggedIn:
		newPair = readTokenPair(t, res)
	case <-ctx.Done():
		t.Fatal("login did not finish after releasing the insertion gate")
	}
	select {
	case res := <-deleted:
		if res.Code != http.StatusNoContent {
			t.Fatalf("delete returned HTTP %d: %s", res.Code, res.Body)
		}
	case <-ctx.Done():
		t.Fatal("deletion did not finish after the login committed")
	}
	var sessions int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE user_id = $1", ownerID).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 {
		t.Fatalf("deletion left %d sessions", sessions)
	}
	requireUnauthorizedProfile(t, getOwnProfile(router, "Bearer "+newPair.AccessToken))
	requireInvalidRefresh(t, postRefresh(router, newPair.RefreshToken))
}

func waitForBlockedRequest(t *testing.T, ctx context.Context, pool *pgxpool.Pool, blockerPID int32, finished <-chan *httptest.ResponseRecorder) int32 {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case res := <-finished:
			t.Fatalf("request completed before its lock was released: HTTP %d: %s", res.Code, res.Body)
		case <-ctx.Done():
			t.Fatal("request did not wait on the expected lock")
		case <-ticker.C:
			var waitingPID int32
			if err := pool.QueryRow(ctx, `
SELECT COALESCE(min(pid), 0)
FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
`, blockerPID).Scan(&waitingPID); err != nil {
				t.Fatal(err)
			}
			if waitingPID != 0 {
				return waitingPID
			}
		}
	}
}

func deleteOwnProfile(ctx context.Context, router http.Handler, authorization string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodDelete, "/profile/my", nil).WithContext(ctx)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}
