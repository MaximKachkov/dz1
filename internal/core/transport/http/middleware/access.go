package middleware

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"users-api/internal/core/transport/http/response"
)

type currentUserKey struct{}

func RequireAccess(verify func(string) (uuid.UUID, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		headers := c.Request.Header.Values("Authorization")
		if len(headers) != 1 {
			response.AbortUnauthorized(c)
			return
		}
		scheme, token, found := strings.Cut(headers[0], " ")
		if !found || !strings.EqualFold(scheme, "Bearer") {
			response.AbortUnauthorized(c)
			return
		}
		id, err := verify(strings.TrimLeft(token, " "))
		if err != nil {
			response.AbortUnauthorized(c)
			return
		}

		ctx := context.WithValue(c.Request.Context(), currentUserKey{}, id)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func CurrentUserID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(currentUserKey{}).(uuid.UUID)
	return id, ok
}
