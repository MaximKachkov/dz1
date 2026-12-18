package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"users-api/internal/core/repository/postgres"
	"users-api/internal/core/token"
	authservice "users-api/internal/features/auth/service"
	"users-api/internal/testutil/postgres"
)

func TestRefreshWithPostgres(t *testing.T) {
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
	initial := registerForProfile(t, router,
		`{"login":"alice","email":"alice@example.com","password":"secret 123","age":25}`)
	sibling := readTokenPair(t, postLogin(t, router, "alice", "secret 123"))
	legacy := readRefreshClaims(t, initial.RefreshToken, settings.RefreshSecret)
	if legacy.SessionID != "" || legacy.ID == "" {
		t.Fatal("expected a first refresh token with its session ID in jti")
	}
	// Make the legacy token close enough to expiry to observe the full TTL reset.
	legacy.ExpiresAt = jwt.NewNumericDate(time.Now().Add(5 * time.Minute))
	initial.RefreshToken = signRefreshClaims(t, jwt.SigningMethodHS256, legacy, settings.RefreshSecret)
	setSessionRefresh := func(t *testing.T, raw string, expiresAt time.Time) {
		t.Helper()
		hash := sha256.Sum256([]byte(raw))
		if _, err := pool.Exec(ctx, "UPDATE sessions SET refresh_hash = $1, expires_at = $2 WHERE id = $3",
			hash[:], expiresAt, legacy.ID); err != nil {
			t.Fatal(err)
		}
	}

	requireUnauthorized := func(t *testing.T, raw string) {
		t.Helper()
		requireAuthError(t, postRefresh(router, raw), http.StatusUnauthorized,
			"invalid_refresh_token", "A valid refresh token is required.", "")
	}
	for _, tt := range []struct {
		name   string
		method jwt.SigningMethod
		secret string
		change func(*integrationRefreshClaims)
	}{
		{"wrong signature", jwt.SigningMethodHS256, settings.AccessSecret, nil},
		{"wrong algorithm", jwt.SigningMethodHS384, settings.RefreshSecret, nil},
		{"wrong purpose", jwt.SigningMethodHS256, settings.RefreshSecret, func(c *integrationRefreshClaims) { c.Type = "access" }},
		{"expired JWT", jwt.SigningMethodHS256, settings.RefreshSecret, func(c *integrationRefreshClaims) {
			c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))
		}},
		{"missing expiry", jwt.SigningMethodHS256, settings.RefreshSecret, func(c *integrationRefreshClaims) { c.ExpiresAt = nil }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			claims := legacy
			if tt.change != nil {
				tt.change(&claims)
			}
			raw := signRefreshClaims(t, tt.method, claims, tt.secret)
			// A matching hash and live session isolate JWT validation from SQL checks.
			setSessionRefresh(t, raw, legacy.ExpiresAt.Time)
			requireUnauthorized(t, raw)
		})
	}
	setSessionRefresh(t, initial.RefreshToken, time.Now().Add(-time.Minute))
	requireUnauthorized(t, initial.RefreshToken)
	setSessionRefresh(t, initial.RefreshToken, legacy.ExpiresAt.Time)
	requireUnauthorized(t, initial.AccessToken)
	requireUnauthorized(t, "not-a-jwt")
	for _, tt := range []struct{ body, code, message, field string }{
		{`{"refresh_token":`, "invalid_json", "Send a valid refresh JSON object.", ""},
		{`{}`, "validation_error", "This field is required.", "refresh_token"},
		{`{"refresh_token":123}`, "validation_error", "Use a JSON string.", "refresh_token"},
	} {
		requireAuthError(t, postRefreshJSON(router, tt.body), http.StatusBadRequest, tt.code, tt.message, tt.field)
	}

	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			<-start
			results <- postRefresh(router, initial.RefreshToken)
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.Code != http.StatusOK {
		first, second = second, first
	}
	if first.Code != http.StatusOK || second.Code != http.StatusUnauthorized {
		t.Fatalf("parallel refresh: expected HTTP 200 and 401, got %d and %d", first.Code, second.Code)
	}
	requireAuthError(t, second, http.StatusUnauthorized, "invalid_refresh_token", "A valid refresh token is required.", "")
	next := readTokenPair(t, first)
	if next.AccessToken == initial.AccessToken || next.RefreshToken == initial.RefreshToken {
		t.Fatal("refresh reused an earlier token")
	}
	if res := getOwnProfile(router, "Bearer "+next.AccessToken); res.Code != http.StatusOK {
		t.Fatalf("refreshed access returned HTTP %d at profile endpoint", res.Code)
	}
	rotated := readRefreshClaims(t, next.RefreshToken, settings.RefreshSecret)
	if rotated.SessionID != legacy.ID || rotated.ID == "" || rotated.ID == legacy.ID {
		t.Fatal("rotated refresh must identify the same session with a new token ID")
	}
	if rotated.ExpiresAt.Time.Sub(rotated.IssuedAt.Time) != settings.RefreshTTL ||
		!rotated.ExpiresAt.After(legacy.ExpiresAt.Time) {
		t.Fatal("rotated refresh must start a new full lifetime")
	}
	var hash []byte
	var expiry time.Time
	if err := pool.QueryRow(ctx, "SELECT refresh_hash, expires_at FROM sessions WHERE id = $1", legacy.ID).
		Scan(&hash, &expiry); err != nil {
		t.Fatal(err)
	}
	wantHash := sha256.Sum256([]byte(next.RefreshToken))
	if string(hash) != string(wantHash[:]) || !expiry.Equal(rotated.ExpiresAt.Time) {
		t.Fatal("existing session should hold the winning refresh hash and expiry")
	}
	requireUnauthorized(t, initial.RefreshToken)
	latest := readTokenPair(t, postRefresh(router, next.RefreshToken))
	requireUnauthorized(t, next.RefreshToken)
	readTokenPair(t, postRefresh(router, sibling.RefreshToken))

	t.Run("replacement expires while waiting for the session", func(t *testing.T) {
		shortSettings := settings
		shortSettings.RefreshTTL = time.Second
		shortRouter := newRouter(pool, shortSettings, slog.Default())
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, "SELECT id FROM sessions WHERE id = $1 FOR UPDATE", legacy.ID); err != nil {
			t.Fatal(err)
		}
		result := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			result <- postRefresh(shortRouter, latest.RefreshToken)
		}()
		// Start the expiry wait only after the SQL call has reached the lock.
		for {
			var blocked bool
			if err := pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM pg_stat_activity
    WHERE wait_event_type = 'Lock' AND $1 = ANY(pg_blocking_pids(pid))
)
`, tx.Conn().PgConn().PID()).Scan(&blocked); err != nil {
				t.Fatal(err)
			}
			if blocked {
				break
			}
			select {
			case res := <-result:
				t.Fatalf("refresh should be blocked, got HTTP %d", res.Code)
			case <-time.After(10 * time.Millisecond):
			}
		}
		time.Sleep(shortSettings.RefreshTTL)
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		requireAuthError(t, <-result, http.StatusUnauthorized,
			"invalid_refresh_token", "A valid refresh token is required.", "")
	})
	latest = readTokenPair(t, postRefresh(router, latest.RefreshToken))

	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() WHERE id = $1", legacy.Subject); err != nil {
		t.Fatal(err)
	}
	requireUnauthorized(t, latest.RefreshToken)
}

type integrationRefreshClaims struct {
	jwt.RegisteredClaims
	Type      string `json:"type"`
	SessionID string `json:"sid,omitempty"`
}

func readRefreshClaims(t *testing.T, raw, secret string) integrationRefreshClaims {
	t.Helper()
	var claims integrationRefreshClaims
	if _, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired()); err != nil {
		t.Fatal(err)
	}
	return claims
}

func signRefreshClaims(t *testing.T, method jwt.SigningMethod, claims integrationRefreshClaims, secret string) string {
	t.Helper()
	raw, err := jwt.NewWithClaims(method, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func postRefresh(router http.Handler, token string) *httptest.ResponseRecorder {
	return postRefreshJSON(router, `{"refresh_token":"`+token+`"}`)
}

func postRefreshJSON(router http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

func readTokenPair(t *testing.T, res *httptest.ResponseRecorder) authservice.Tokens {
	t.Helper()
	if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected HTTP 200 with no-store, got HTTP %d with Cache-Control %q", res.Code, res.Header().Get("Cache-Control"))
	}
	var pair authservice.Tokens
	if err := json.Unmarshal(res.Body.Bytes(), &pair); err != nil {
		t.Fatal(err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Fatal("response returned an incomplete token pair")
	}
	return pair
}
