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

func TestIndependentLoginsWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testpostgres.NewSchema(t, ctx)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	const refreshSecret = "integration-refresh-secret"
	router := newRouter(pool, token.Settings{
		AccessSecret: "integration-access-secret", RefreshSecret: refreshSecret,
		AccessTTL: time.Minute, RefreshTTL: time.Hour,
	}, slog.Default())

	password := " " + strings.Repeat("界", 23) + "  " // Exactly 72 UTF-8 bytes, including spaces.
	registration := registerForProfile(t, router,
		`{"login":"Alice","email":"alice@example.com","password":"`+password+`","age":25}`)
	userID := tokenSubject(t, registration.AccessToken)

	var pairs []authservice.Tokens
	seenAccess := map[string]bool{registration.AccessToken: true}
	seenRefresh := map[string]bool{registration.RefreshToken: true}
	for _, login := range []string{"  ALICE  ", " Alice"} {
		pair := readTokenPair(t, postLogin(t, router, login, password))
		if seenAccess[pair.AccessToken] || seenRefresh[pair.RefreshToken] {
			t.Fatal("login reused a previously issued token")
		}
		var access jwt.RegisteredClaims
		if _, _, err := jwt.NewParser().ParseUnverified(pair.AccessToken, &access); err != nil {
			t.Fatal(err)
		}
		if access.ID == "" {
			t.Fatal("access token needs an ID to distinguish logins in the same second")
		}
		seenAccess[pair.AccessToken], seenRefresh[pair.RefreshToken] = true, true
		pairs = append(pairs, pair)
	}

	for _, pair := range pairs {
		profile := getOwnProfile(router, "Bearer "+pair.AccessToken)
		if profile.Code != http.StatusOK {
			t.Fatalf("login access cannot open profile: HTTP %d: %s", profile.Code, profile.Body)
		}
		var own struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(profile.Body.Bytes(), &own); err != nil {
			t.Fatal(err)
		}
		if own.ID != userID {
			t.Fatal("login access opened a different user's profile")
		}
	}

	for _, tt := range []struct{ body, code, message, field string }{
		{`{"login":`, "invalid_json", "Send a valid login JSON object.", ""},
		{`{"password":"long password"}`, "validation_error", "This field is required.", "login"},
		{`{"login":"alice"}`, "validation_error", "This field is required.", "password"},
		{`{"login":"alice","password":null}`, "validation_error", "Use a JSON string.", "password"},
		{`{"login":123,"password":"long password"}`, "validation_error", "Use a JSON string.", "login"},
	} {
		t.Run(tt.body, func(t *testing.T) {
			res := postLoginJSON(router, tt.body)
			requireAuthError(t, res, http.StatusBadRequest, tt.code, tt.message, tt.field)
		})
	}

	for _, tt := range []struct {
		name, login, password string
	}{
		{"wrong password", "alice", "wrong password"},
		{"unknown login", "nobody", password},
		{"trimmed password", "alice", strings.TrimSpace(password)},
		{"password longer than 72 bytes", "alice", password + "x"},
		{"empty credentials", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requireAuthError(t, postLogin(t, router, tt.login, tt.password),
				http.StatusUnauthorized, "invalid_credentials", "Invalid login or password.", "")
		})
	}
	t.Run("session write fails", func(t *testing.T) {
		if _, err := pool.Exec(ctx, "ALTER TABLE sessions ADD CONSTRAINT reject_login_sessions CHECK (false) NOT VALID"); err != nil {
			t.Fatal(err)
		}
		requireAuthError(t, postLogin(t, router, "alice", password),
			http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", "")
	})
	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() WHERE id = $1", userID); err != nil {
		t.Fatal(err)
	}
	requireAuthError(t, postLogin(t, router, "alice", password),
		http.StatusUnauthorized, "invalid_credentials", "Invalid login or password.", "")

	var sessions int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE user_id = $1", userID).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if sessions != 3 {
		t.Fatalf("expected registration session and two login sessions, got %d sessions", sessions)
	}
	for _, pair := range append(pairs, registration) {
		var refresh jwt.RegisteredClaims
		_, err := jwt.ParseWithClaims(pair.RefreshToken, &refresh, func(*jwt.Token) (any, error) {
			return []byte(refreshSecret), nil
		}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
		if err != nil {
			t.Fatal(err)
		}
		if refresh.ID == "" || refresh.Subject != userID {
			t.Fatal("refresh token does not identify the session and user")
		}
		var hash []byte
		var expiry time.Time
		if err := pool.QueryRow(ctx, "SELECT refresh_hash, expires_at FROM sessions WHERE id = $1 AND user_id = $2",
			refresh.ID, userID).Scan(&hash, &expiry); err != nil {
			t.Fatalf("read persisted session: %v", err)
		}
		wantHash := sha256.Sum256([]byte(pair.RefreshToken))
		if string(hash) != string(wantHash[:]) || !expiry.Equal(refresh.ExpiresAt.Time) {
			t.Fatal("session should store the hash and expiration of its own refresh token")
		}
	}
}

func postLogin(t *testing.T, router http.Handler, login, password string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"login": login, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	return postLoginJSON(router, string(body))
}

func postLoginJSON(router http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

func requireAuthError(t *testing.T, res *httptest.ResponseRecorder, status int, code, message, field string) {
	t.Helper()
	if res.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("auth error response can be cached")
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Field   string `json:"field"`
		} `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if res.Code != status || body.Error.Code != code || body.Error.Message != message || body.Error.Field != field {
		t.Fatalf("expected HTTP %d with code %q and field %q, received HTTP %d: %s", status, code, field, res.Code, res.Body)
	}
}
