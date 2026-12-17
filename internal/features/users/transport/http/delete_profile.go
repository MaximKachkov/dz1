package usershttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"users-api/internal/core/errors"
	"users-api/internal/core/transport/http/middleware"
	"users-api/internal/core/transport/http/response"
)

type ProfileDeleter interface {
	DeleteOwnProfile(ctx context.Context, id uuid.UUID) error
}

func RegisterDeleteProfileRoute(router gin.IRoutes, deleter ProfileDeleter, requireAccess gin.HandlerFunc, logger *slog.Logger) {
	router.DELETE("/profile/my", requireAccess, func(c *gin.Context) {
		ctx := c.Request.Context()
		id, ok := middleware.CurrentUserID(ctx)
		if !ok {
			response.AbortUnauthorized(c)
			return
		}

		err := deleter.DeleteOwnProfile(ctx, id)
		switch {
		case err == nil:
			c.Status(http.StatusNoContent)
		case errors.Is(err, domainerr.ErrUserNotFound):
			response.AbortUnauthorized(c)
		default:
			logger.ErrorContext(ctx, "delete own profile failed", "error", err)
			response.WriteError(c, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", "")
		}
	})
}
