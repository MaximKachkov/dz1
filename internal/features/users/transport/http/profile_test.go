package usershttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
	"users-api/internal/core/transport/http/middleware"
)

type profileReaderFunc func(context.Context, uuid.UUID) (domain.User, error)

func (f profileReaderFunc) ReadOwnProfile(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return f(ctx, id)
}

func TestOwnProfileMapsErrors(t *testing.T) {
	userID := uuid.New()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tt := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"user not found", fmt.Errorf("read profile: %w", domainerr.ErrUserNotFound), http.StatusUnauthorized, "unauthorized"},
		{"unexpected", errors.New("private database detail"), http.StatusInternalServerError, "internal_error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			requireAccess := middleware.RequireAccess(func(string) (uuid.UUID, error) { return userID, nil })
			reader := profileReaderFunc(func(_ context.Context, id uuid.UUID) (domain.User, error) {
				if id != userID {
					t.Fatalf("profile user ID = %s, want %s", id, userID)
				}
				return domain.User{}, tt.err
			})
			RegisterRoutes(router, reader, requireAccess, logger)

			req := httptest.NewRequest(http.MethodGet, "/profile/my", nil)
			req.Header.Set("Authorization", "Bearer verified-by-stub")
			resp := httptest.NewRecorder()
			router.ServeHTTP(resp, req)
			if resp.Code != tt.status {
				t.Fatalf("status = %d, want %d: %s", resp.Code, tt.status, resp.Body)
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
			if body.Error.Code != tt.code || body.Error.Message == "" || body.Error.Message == tt.err.Error() {
				t.Fatalf("unexpected API error: %s", resp.Body)
			}
		})
	}
}
