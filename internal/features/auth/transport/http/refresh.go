package authhttp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"users-api/internal/core/errors"
	"users-api/internal/core/transport/http/request"
	"users-api/internal/core/transport/http/response"
	"users-api/internal/features/auth/service"
)

type Refresher interface {
	Refresh(context.Context, string) (service.Tokens, error)
}

func RegisterRefreshRoute(router gin.IRoutes, refresher Refresher, logger *slog.Logger) {
	router.POST("/auth/refresh", func(c *gin.Context) {
		refresh(c, refresher, logger)
	})
}

func refresh(c *gin.Context, refresher Refresher, logger *slog.Logger) {
	c.Header("Cache-Control", "no-store")
	raw, err := readRefresh(c)
	var tokens service.Tokens
	if err == nil {
		tokens, err = refresher.Refresh(c.Request.Context(), raw)
	}

	if err == nil {
		c.JSON(http.StatusOK, tokens)
		return
	}
	writeRefreshError(c, logger, "refresh failed", err)
}

func readRefresh(c *gin.Context) (string, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, request.MaxJSONBodyBytes)
	return decodeRefresh(c.Request.Body)
}

func writeRefreshError(c *gin.Context, logger *slog.Logger, message string, err error) {
	var validation *domainerr.ValidationError
	switch {
	case errors.Is(err, request.ErrInvalidJSON):
		response.WriteError(c, http.StatusBadRequest, "invalid_json", "Send a valid refresh JSON object.", "")
	case errors.As(err, &validation):
		response.WriteError(c, http.StatusBadRequest, "validation_error", validation.Message, validation.Field)
	case errors.Is(err, domainerr.ErrInvalidRefreshToken):
		response.WriteError(c, http.StatusUnauthorized, "invalid_refresh_token", "A valid refresh token is required.", "")
	default:
		logger.ErrorContext(c.Request.Context(), message, "error", err)
		response.WriteError(c, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", "")
	}
}

func decodeRefresh(body io.Reader) (string, error) {
	var token *string
	if err := request.DecodeObject(body, request.JSONField{Name: "refresh_token", Destination: &token, Type: "string"}); err != nil {
		return "", err
	}
	if token == nil {
		return "", &domainerr.ValidationError{Field: "refresh_token", Message: "This field is required."}
	}
	return *token, nil
}
