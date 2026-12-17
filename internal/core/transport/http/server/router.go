package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/swaggest/swgui/v5emb"

	"users-api/docs"
	"users-api/internal/core/transport/http/response"
)

func NewRouter() *gin.Engine {
	router := gin.New()
	router.HandleMethodNotAllowed = true
	router.Use(gin.CustomRecovery(func(c *gin.Context, _ any) {
		c.Abort()
		response.WriteError(c, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", "")
	}))
	router.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", docs.OpenAPI)
	})
	router.GET("/swagger/*asset", gin.WrapH(v5emb.New("Users API", "/openapi.yaml", "/swagger/")))
	router.NoRoute(func(c *gin.Context) {
		response.WriteError(c, http.StatusNotFound, "route_not_found", "This route does not exist.", "")
	})
	router.NoMethod(func(c *gin.Context) {
		response.WriteError(c, http.StatusMethodNotAllowed, "method_not_allowed", "This HTTP method is unavailable for the route.", "")
	})
	return router
}
