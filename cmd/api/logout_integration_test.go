package main

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"users-api/internal/core/repository/postgres"
	authservice "users-api/internal/features/auth/service"
	"users-api/internal/testutil/postgres"
)

func TestLogoutWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testpostgres.NewSchema(t, ctx)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	settings := authservice.TokenSettings{
		AccessSecret: "integration-access-secret", RefreshSecret: "integration-refresh-secret",
		AccessTTL: time.Minute, RefreshTTL: time.Hour,
	}
	router := newRouter(pool, settings, slog.Default())
	initial := registerForProfile(t, router,
		`{"login":"alice","email":"alice@example.com","password":"secret 123","age":25}`)
	sibling := readTokenPair(t, postLogin(t, router, "alice", "secret 123"))
	rotated := readTokenPair(t, postRefresh(router, initial.RefreshToken))
	requireInvalidRefresh(t, postLogout(router, initial.RefreshToken))
	requireLoggedOut(t, postLogout(router, rotated.RefreshToken))
	var exists bool
	sessionID := readRefreshClaims(t, rotated.RefreshToken, settings.RefreshSecret).SessionID
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM sessions WHERE id = $1)", sessionID).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("logged-out session still exists")
	}
	requireInvalidRefresh(t, postLogout(router, rotated.RefreshToken))
	requireInvalidRefresh(t, postRefresh(router, rotated.RefreshToken))
	if res := getOwnProfile(router, "Bearer "+rotated.AccessToken); res.Code != http.StatusOK {
		t.Fatalf("access after logout: got HTTP %d, want 200", res.Code)
	}
	readTokenPair(t, postRefresh(router, sibling.RefreshToken))

	t.Run("logout before the first refresh", func(t *testing.T) {
		pair := readTokenPair(t, postLogin(t, router, "alice", "secret 123"))
		requireLoggedOut(t, postLogout(router, pair.RefreshToken))
		requireInvalidRefresh(t, postRefresh(router, pair.RefreshToken))
	})

	t.Run("invalid request", func(t *testing.T) {
		for _, tt := range []struct{ body, code, message, field string }{
			{`{"refresh_token":`, "invalid_json", "Send a valid refresh JSON object.", ""},
			{`{"refresh_token":"token","extra":true}`, "invalid_json", "Send a valid refresh JSON object.", ""},
			{`{}`, "validation_error", "This field is required.", "refresh_token"},
			{`{"refresh_token":123}`, "validation_error", "Use a JSON string.", "refresh_token"},
		} {
			requireAuthError(t, postLogoutJSON(router, tt.body), http.StatusBadRequest, tt.code, tt.message, tt.field)
		}
		requireInvalidRefresh(t, postLogout(router, "not-a-jwt"))
		requireInvalidRefresh(t, postLogout(router, initial.AccessToken))
	})

	t.Run("expired credentials", func(t *testing.T) {
		pair := readTokenPair(t, postLogin(t, router, "alice", "secret 123"))
		claims := readRefreshClaims(t, pair.RefreshToken, settings.RefreshSecret)
		liveExpiry := claims.ExpiresAt.Time
		pastExpiry := time.Now().Add(-time.Minute)
		if _, err := pool.Exec(ctx, "UPDATE sessions SET expires_at = $1 WHERE id = $2", pastExpiry, claims.ID); err != nil {
			t.Fatal(err)
		}
		requireInvalidRefresh(t, postLogout(router, pair.RefreshToken))
		claims.ExpiresAt = jwt.NewNumericDate(pastExpiry)
		expiredJWT := signRefreshClaims(t, jwt.SigningMethodHS256, claims, settings.RefreshSecret)
		hash := sha256.Sum256([]byte(expiredJWT))
		if _, err := pool.Exec(ctx, "UPDATE sessions SET refresh_hash = $1, expires_at = $2 WHERE id = $3",
			hash[:], liveExpiry, claims.ID); err != nil {
			t.Fatal(err)
		}
		requireInvalidRefresh(t, postLogout(router, expiredJWT))
	})

	t.Run("logout competes with refresh", func(t *testing.T) {
		pair := readTokenPair(t, postLogin(t, router, "alice", "secret 123"))
		start := make(chan struct{})
		logoutResult := make(chan *httptest.ResponseRecorder, 1)
		refreshResult := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			<-start
			logoutResult <- postLogout(router, pair.RefreshToken)
		}()
		go func() {
			<-start
			refreshResult <- postRefresh(router, pair.RefreshToken)
		}()
		close(start)
		logout, refresh := <-logoutResult, <-refreshResult
		if logout.Code == http.StatusNoContent {
			requireLoggedOut(t, logout)
			requireInvalidRefresh(t, refresh)
			return
		}
		requireInvalidRefresh(t, logout)
		next := readTokenPair(t, refresh)
		readTokenPair(t, postRefresh(router, next.RefreshToken))
	})
}

func requireLoggedOut(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	if res.Code != http.StatusNoContent || res.Body.Len() != 0 || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected empty HTTP 204 with no-store, got HTTP %d, body %q, Cache-Control %q",
			res.Code, res.Body, res.Header().Get("Cache-Control"))
	}
}

func requireInvalidRefresh(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	requireAuthError(t, res, http.StatusUnauthorized, "invalid_refresh_token", "A valid refresh token is required.", "")
}

func postLogout(router http.Handler, token string) *httptest.ResponseRecorder {
	return postLogoutJSON(router, `{"refresh_token":"`+token+`"}`)
}

func postLogoutJSON(router http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}
