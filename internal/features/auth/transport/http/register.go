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

type Registrar interface {
	Register(context.Context, service.RegisterInput) (service.Tokens, error)
}

func RegisterRoutes(router gin.IRoutes, registrar Registrar, logger *slog.Logger) {
	router.POST("/auth/register", func(c *gin.Context) {
		register(c, registrar, logger)
	})
}

func register(c *gin.Context, registrar Registrar, logger *slog.Logger) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, request.MaxJSONBodyBytes)
	input, err := decodeRegistration(c.Request.Body)
	var tokens service.Tokens
	if err == nil {
		tokens, err = registrar.Register(c.Request.Context(), input)
	}

	var validation *domainerr.ValidationError
	switch {
	case err == nil:
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusCreated, tokens)
	case errors.Is(err, request.ErrInvalidJSON):
		response.WriteError(c, http.StatusBadRequest, "invalid_json", "Send a valid registration JSON object.", "")
	case errors.As(err, &validation):
		response.WriteError(c, http.StatusBadRequest, "validation_error", validation.Message, validation.Field)
	case errors.Is(err, domainerr.ErrLoginTaken):
		response.WriteError(c, http.StatusConflict, "login_taken", "Login is already taken.", "login")
	case errors.Is(err, domainerr.ErrEmailTaken):
		response.WriteError(c, http.StatusConflict, "email_taken", "Email is already taken.", "email")
	default:
		logger.ErrorContext(c.Request.Context(), "registration failed", "error", err)
		response.WriteError(c, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", "")
	}
}

func decodeRegistration(body io.Reader) (service.RegisterInput, error) {
	var input service.RegisterInput
	err := request.DecodeObject(body,
		request.JSONField{Name: "login", Destination: &input.Login, Type: "string"},
		request.JSONField{Name: "email", Destination: &input.Email, Type: "string"},
		request.JSONField{Name: "password", Destination: &input.Password, Type: "string"},
		request.JSONField{Name: "age", Destination: &input.Age, Type: "integer"},
		request.JSONField{Name: "description", Destination: &input.Description, Type: "string"},
	)
	if err != nil {
		return service.RegisterInput{}, err
	}
	return input, nil
}
