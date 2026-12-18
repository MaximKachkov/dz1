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

type Authenticator interface {
	Login(context.Context, service.LoginInput) (service.Tokens, error)
}

func RegisterLoginRoute(router gin.IRoutes, authenticator Authenticator, logger *slog.Logger) {
	router.POST("/auth/login", func(c *gin.Context) {
		login(c, authenticator, logger)
	})
}

func login(c *gin.Context, authenticator Authenticator, logger *slog.Logger) {
	c.Header("Cache-Control", "no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, request.MaxJSONBodyBytes)
	input, err := decodeLogin(c.Request.Body)
	var tokens service.Tokens
	if err == nil {
		tokens, err = authenticator.Login(c.Request.Context(), input)
	}

	var validation *domainerr.ValidationError
	switch {
	case err == nil:
		c.JSON(http.StatusOK, tokens)
	case errors.Is(err, request.ErrInvalidJSON):
		response.WriteError(c, http.StatusBadRequest, "invalid_json", "Send a valid login JSON object.", "")
	case errors.As(err, &validation):
		response.WriteError(c, http.StatusBadRequest, "validation_error", validation.Message, validation.Field)
	case errors.Is(err, domainerr.ErrInvalidCredentials):
		response.WriteError(c, http.StatusUnauthorized, "invalid_credentials", "Invalid login or password.", "")
	default:
		logger.ErrorContext(c.Request.Context(), "login failed", "error", err)
		response.WriteError(c, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", "")
	}
}

func decodeLogin(body io.Reader) (service.LoginInput, error) {
	var login, password *string
	err := request.DecodeObject(body,
		request.JSONField{Name: "login", Destination: &login, Type: "string"},
		request.JSONField{Name: "password", Destination: &password, Type: "string"},
	)
	if err != nil {
		return service.LoginInput{}, err
	}
	if login == nil {
		return service.LoginInput{}, &domainerr.ValidationError{Field: "login", Message: "This field is required."}
	}
	if password == nil {
		return service.LoginInput{}, &domainerr.ValidationError{Field: "password", Message: "This field is required."}
	}
	return service.LoginInput{Login: *login, Password: *password}, nil
}
