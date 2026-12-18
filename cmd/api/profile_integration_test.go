package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"users-api/internal/core/repository/postgres"
	"users-api/internal/core/token"
	authservice "users-api/internal/features/auth/service"
	"users-api/internal/testutil/postgres"
)

func TestOwnProfileWithPostgres(t *testing.T) {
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

	alice := registerForProfile(t, router,
		`{"login":" Alice ","email":" ALICE@example.com ","password":"long password","age":25,"description":"Hello!"}`)
	bob := registerForProfile(t, router,
		`{"login":"bob","email":"bob@example.com","password":"long password","age":40}`)

	for _, user := range []struct {
		tokens      authservice.Tokens
		login       string
		email       string
		age         int
		description string
	}{
		{alice, "alice", "alice@example.com", 25, "Hello!"},
		{bob, "bob", "bob@example.com", 40, ""},
	} {
		t.Run(user.login, func(t *testing.T) {
			resp := getOwnProfile(router, "Bearer "+user.tokens.AccessToken)
			if resp.Code != http.StatusOK {
				t.Fatalf("profile returned HTTP %d: %s", resp.Code, resp.Body)
			}
			if got := resp.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
			var profile map[string]any
			if err := json.Unmarshal(resp.Body.Bytes(), &profile); err != nil {
				t.Fatal(err)
			}
			if len(profile) != 5 || profile["id"] != tokenSubject(t, user.tokens.AccessToken) ||
				profile["login"] != user.login || profile["email"] != user.email ||
				profile["age"] != float64(user.age) || profile["description"] != user.description {
				t.Fatalf("received an incorrect profile: %v", profile)
			}
		})
	}

	subject := tokenSubject(t, alice.AccessToken)
	now := time.Now()
	current := jwt.NewNumericDate(now.Add(time.Hour))
	past := jwt.NewNumericDate(now.Add(-time.Hour))
	for _, tt := range []struct {
		name   string
		header string
	}{
		{"missing", ""},
		{"malformed header", "Bearer"},
		{"tab after scheme", "Bearer\t" + alice.AccessToken},
		{"wrong scheme", "Basic " + alice.AccessToken},
		{"malformed JWT", "Bearer invalid"},
		{"refresh JWT", "Bearer " + alice.RefreshToken},
		{"wrong signing key", bearerJWT(t, jwt.SigningMethodHS256, settings.RefreshSecret, subject, "access", current)},
		{"wrong token type", bearerJWT(t, jwt.SigningMethodHS256, settings.AccessSecret, subject, "refresh", current)},
		{"wrong algorithm", bearerJWT(t, jwt.SigningMethodHS384, settings.AccessSecret, subject, "access", current)},
		{"expired", bearerJWT(t, jwt.SigningMethodHS256, settings.AccessSecret, subject, "access", past)},
		{"missing expiry", bearerJWT(t, jwt.SigningMethodHS256, settings.AccessSecret, subject, "access", nil)},
		{"missing subject", bearerJWT(t, jwt.SigningMethodHS256, settings.AccessSecret, "", "access", current)},
		{"invalid subject", bearerJWT(t, jwt.SigningMethodHS256, settings.AccessSecret, "invalid", "access", current)},
		{"zero subject", bearerJWT(t, jwt.SigningMethodHS256, settings.AccessSecret, uuid.Nil.String(), "access", current)},
		{"unknown user", bearerJWT(t, jwt.SigningMethodHS256, settings.AccessSecret, uuid.NewString(), "access", current)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requireUnauthorizedProfile(t, getOwnProfile(router, tt.header))
		})
	}

	t.Run("deleted user", func(t *testing.T) {
		if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() WHERE id = $1", subject); err != nil {
			t.Fatal(err)
		}
		requireUnauthorizedProfile(t, getOwnProfile(router, "Bearer "+alice.AccessToken))
	})
}

func registerForProfile(t *testing.T, router http.Handler, body string) authservice.Tokens {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	if resp.Code != http.StatusCreated {
		t.Fatalf("registration returned HTTP %d: %s", resp.Code, resp.Body)
	}
	var tokens authservice.Tokens
	if err := json.Unmarshal(resp.Body.Bytes(), &tokens); err != nil {
		t.Fatal(err)
	}
	return tokens
}

func getOwnProfile(router http.Handler, authorization string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/profile/my", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	return resp
}

func requireUnauthorizedProfile(t *testing.T, resp *httptest.ResponseRecorder) {
	t.Helper()
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("profile returned HTTP %d, want 401: %s", resp.Code, resp.Body)
	}
	if got := resp.Header().Get("WWW-Authenticate"); got != "Bearer" {
		t.Fatalf("WWW-Authenticate = %q, want Bearer", got)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "unauthorized" || body.Error.Message == "" {
		t.Fatalf("expected the common unauthorized error: %s", resp.Body)
	}
}

func tokenSubject(t *testing.T, raw string) string {
	t.Helper()
	var claims jwt.RegisteredClaims
	if _, _, err := jwt.NewParser().ParseUnverified(raw, &claims); err != nil {
		t.Fatal(err)
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil || id == uuid.Nil {
		t.Fatal("registration token should identify its user with a UUID")
	}
	return claims.Subject
}

func bearerJWT(t *testing.T, method jwt.SigningMethod, secret, subject, purpose string, expiresAt *jwt.NumericDate) string {
	t.Helper()
	claims := struct {
		jwt.RegisteredClaims
		Type string `json:"type"`
	}{RegisteredClaims: jwt.RegisteredClaims{Subject: subject, ExpiresAt: expiresAt}, Type: purpose}
	token, err := jwt.NewWithClaims(method, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return "Bearer " + token
}
