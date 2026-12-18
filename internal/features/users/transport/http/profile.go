package usershttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
	"users-api/internal/core/transport/http/middleware"
	"users-api/internal/core/transport/http/request"
	"users-api/internal/core/transport/http/response"
)

type ProfileReader interface {
	ReadOwnProfile(ctx context.Context, id uuid.UUID) (domain.User, error)
}

type profileResponse struct {
	ID          uuid.UUID `json:"id"`
	Login       string    `json:"login"`
	Email       string    `json:"email"`
	Age         int       `json:"age"`
	Description string    `json:"description"`
}

func RegisterRoutes(router gin.IRoutes, reader ProfileReader, requireAccess gin.HandlerFunc, logger *slog.Logger) {
	router.GET("/profile/my", requireAccess, func(c *gin.Context) {
		readOwnProfile(c, reader, logger)
	})
}

func readOwnProfile(c *gin.Context, reader ProfileReader, logger *slog.Logger) {
	ctx := c.Request.Context()
	id, ok := middleware.CurrentUserID(ctx)
	if !ok {
		response.AbortUnauthorized(c)
		return
	}

	user, err := reader.ReadOwnProfile(ctx, id)
	writeProfileResult(c, user, err, logger)
}

func writeProfileResult(c *gin.Context, user domain.User, err error, logger *slog.Logger) {
	var validation *domainerr.ValidationError
	switch {
	case err == nil:
		c.JSON(http.StatusOK, profileResponse{
			ID: user.ID, Login: user.Login, Email: user.Email, Age: user.Age, Description: user.Description,
		})
	case errors.Is(err, domainerr.ErrUserNotFound):
		response.AbortUnauthorized(c)
	case errors.Is(err, request.ErrInvalidJSON):
		response.WriteError(c, http.StatusBadRequest, "invalid_json", "Send a valid profile JSON object.", "")
	case errors.As(err, &validation):
		response.WriteError(c, http.StatusBadRequest, "validation_error", validation.Message, validation.Field)
	default:
		logger.ErrorContext(c.Request.Context(), "own profile request failed", "method", c.Request.Method, "error", err)
		response.WriteError(c, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", "")
	}
}
