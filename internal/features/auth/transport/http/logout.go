package authhttp

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

type LogoutService interface {
	Logout(context.Context, string) error
}

func RegisterLogoutRoute(router gin.IRoutes, service LogoutService, logger *slog.Logger) {
	router.POST("/auth/logout", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		raw, err := readRefresh(c)
		if err == nil {
			err = service.Logout(c.Request.Context(), raw)
		}
		if err != nil {
			writeRefreshError(c, logger, "logout failed", err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}
