package usershttp

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/transport/http/middleware"
	"users-api/internal/core/transport/http/request"
	"users-api/internal/core/transport/http/response"
	"users-api/internal/features/users/service"
)

type ProfileUpdater interface {
	ProfileReader
	UpdateOwnProfile(context.Context, uuid.UUID, service.UpdateProfileInput) (domain.User, error)
}

func RegisterUpdateProfileRoute(router gin.IRoutes, updater ProfileUpdater, requireAccess gin.HandlerFunc, logger *slog.Logger) {
	router.PATCH("/profile/my", requireAccess, func(c *gin.Context) {
		updateOwnProfile(c, updater, logger)
	})
}

func updateOwnProfile(c *gin.Context, updater ProfileUpdater, logger *slog.Logger) {
	ctx := c.Request.Context()
	id, ok := middleware.CurrentUserID(ctx)
	if !ok {
		response.AbortUnauthorized(c)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, request.MaxJSONBodyBytes)
	var input service.UpdateProfileInput
	err := request.DecodeObject(c.Request.Body,
		request.JSONField{Name: "age", Destination: &input.Age, Type: "integer"},
		request.JSONField{Name: "description", Destination: &input.Description, Type: "string"},
	)
	if err != nil {
		// Invalid input bypasses the UPDATE that normally checks whether the user is active.
		if _, activeErr := updater.ReadOwnProfile(ctx, id); activeErr != nil {
			err = activeErr
		}
		writeProfileResult(c, domain.User{}, err, logger)
		return
	}
	user, err := updater.UpdateOwnProfile(ctx, id, input)
	writeProfileResult(c, user, err, logger)
}
