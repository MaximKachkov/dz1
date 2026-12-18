package authhttp_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"users-api/internal/core/password"
	"users-api/internal/core/repository/postgres"
	"users-api/internal/core/token"
	authpostgres "users-api/internal/features/auth/repository/postgres"
	auth "users-api/internal/features/auth/service"
	"users-api/internal/testutil/postgres"
)

func registerJSON(router http.Handler, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestRegistrationWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testpostgres.NewSchema(t, ctx)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate an empty schema: %v", err)
	}

	const accessSecret = "integration-access-secret"
	const refreshSecret = "integration-refresh-secret"
	const accessTTL = 2 * time.Minute
	const refreshTTL = 48 * time.Hour
	service := auth.NewService(authpostgres.NewStore(pool), token.NewManager(token.Settings{
		AccessSecret: accessSecret, RefreshSecret: refreshSecret,
		AccessTTL: accessTTL, RefreshTTL: refreshTTL,
	}), password.Hasher{})
	router := testRouter(service, slog.Default())

	response := registerJSON(router, `{"login":" Alice_01 ","email":" ALICE@EXAMPLE.COM ","password":" пароль ","age":130}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("registration returned HTTP %d", response.Code)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("registration response can be cached")
	}
	var tokens auth.Tokens
	if err := json.Unmarshal(response.Body.Bytes(), &tokens); err != nil {
		t.Fatal(err)
	}
	access := requireToken(t, tokens.AccessToken, accessSecret, refreshSecret, "access", accessTTL)
	refresh := requireToken(t, tokens.RefreshToken, refreshSecret, accessSecret, "refresh", refreshTTL)
	if access.Subject != refresh.Subject || access.Subject == "" || refresh.ID == "" {
		t.Fatal("tokens have inconsistent subject or session claims")
	}

	var login, email, passwordHash, description string
	var age int
	if err := pool.QueryRow(ctx, "SELECT login, email, password_hash, age, description FROM users WHERE id = $1", access.Subject).
		Scan(&login, &email, &passwordHash, &age, &description); err != nil {
		t.Fatalf("read registered user: %v", err)
	}
	if login != "alice_01" || email != "alice@example.com" || age != 130 || description != "" {
		t.Fatal("registered user has incorrect normalized fields or defaults")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(" пароль ")); err != nil {
		t.Fatalf("stored password should match the original value without trimming: %v", err)
	}
	var refreshHash []byte
	var expiry time.Time
	if err := pool.QueryRow(ctx, "SELECT refresh_hash, expires_at FROM sessions WHERE id = $1 AND user_id = $2", refresh.ID, refresh.Subject).
		Scan(&refreshHash, &expiry); err != nil {
		t.Fatalf("read registration session: %v", err)
	}
	wantHash := sha256.Sum256([]byte(tokens.RefreshToken))
	if string(refreshHash) != string(wantHash[:]) || !expiry.Equal(refresh.ExpiresAt.Time) {
		t.Fatal("session should store the refresh digest and the token expiration")
	}

	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate an existing schema again: %v", err)
	}
	requireAPIError(t, registerJSON(router,
		`{"login":"  ALICE_01","email":"new@example.com","password":"long password","age":25}`),
		http.StatusConflict, "login_taken", "login")
	requireAPIError(t, registerJSON(router,
		`{"login":"different","email":"ALIce@example.com ","password":"long password","age":25}`),
		http.StatusConflict, "email_taken", "email")
	requireAPIError(t, registerJSON(router,
		`{"login":"different","email":"different@example.com","password":"long password"}`),
		http.StatusBadRequest, "validation_error", "age")

	// A failure during session insertion must roll back the user insert.
	if _, err := pool.Exec(ctx, "ALTER TABLE sessions ADD CONSTRAINT reject_new_sessions CHECK (false) NOT VALID"); err != nil {
		t.Fatal(err)
	}
	requireAPIError(t, registerJSON(router,
		`{"login":"different","email":"different@example.com","password":"long password","age":25}`),
		http.StatusInternalServerError, "internal_error", "")
	var users, sessions int
	if err := pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM sessions)").
		Scan(&users, &sessions); err != nil {
		t.Fatal(err)
	}
	if users != 1 || sessions != 1 {
		t.Fatalf("expected one committed user and session, got %d users and %d sessions", users, sessions)
	}
}

type tokenClaims struct {
	jwt.RegisteredClaims
	Type string `json:"type"`
}

func requireToken(t *testing.T, raw, secret, otherSecret, purpose string, ttl time.Duration) *tokenClaims {
	t.Helper()
	claims := &tokenClaims{}
	_, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil {
		t.Fatalf("%s token must be a signed, unexpired HS256 JWT: %v", purpose, err)
	}
	if claims.Type != purpose || claims.IssuedAt == nil || claims.ExpiresAt.Sub(claims.IssuedAt.Time) != ttl {
		t.Fatalf("%s token purpose or lifetime is incorrect", purpose)
	}
	_, err = jwt.Parse(raw, func(*jwt.Token) (any, error) {
		return []byte(otherSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if !errors.Is(err, jwt.ErrTokenSignatureInvalid) {
		t.Fatalf("%s token should reject the other signing secret", purpose)
	}
	return claims
}
