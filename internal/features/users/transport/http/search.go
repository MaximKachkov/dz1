package usershttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"users-api/internal/core/errors"
	"users-api/internal/core/transport/http/middleware"
	"users-api/internal/core/transport/http/response"
	"users-api/internal/features/users/service"
)

type UserSearcher interface {
	RequireActiveUser(ctx context.Context, id uuid.UUID) error
	Search(ctx context.Context, id uuid.UUID, input service.SearchInput) (service.SearchPage, error)
}

type publicProfileResponse struct {
	ID          uuid.UUID `json:"id"`
	Login       string    `json:"login"`
	Age         int       `json:"age"`
	Description string    `json:"description"`
}

type searchResponse struct {
	Users      []publicProfileResponse `json:"users"`
	NextCursor string                  `json:"next_cursor,omitempty"`
}

func RegisterSearchRoute(router gin.IRoutes, searcher UserSearcher, requireAccess gin.HandlerFunc, logger *slog.Logger) {
	router.GET("/users", requireAccess, func(c *gin.Context) {
		searchUsers(c, searcher, logger)
	})
}

func searchUsers(c *gin.Context, searcher UserSearcher, logger *slog.Logger) {
	ctx := c.Request.Context()
	id, ok := middleware.CurrentUserID(ctx)
	if !ok {
		response.AbortUnauthorized(c)
		return
	}
	input, err := parseSearchQuery(c.Request.URL.RawQuery)
	if err != nil {
		if activeErr := searcher.RequireActiveUser(ctx, id); activeErr != nil {
			err = activeErr
		}
		writeSearchError(c, err, logger)
		return
	}
	page, err := searcher.Search(ctx, id, input)
	if err != nil {
		writeSearchError(c, err, logger)
		return
	}

	result := searchResponse{
		Users:      make([]publicProfileResponse, 0, len(page.Users)),
		NextCursor: page.NextCursor,
	}
	for _, user := range page.Users {
		result.Users = append(result.Users, publicProfileResponse{
			ID: user.ID, Login: user.Login, Age: user.Age, Description: user.Description,
		})
	}
	c.JSON(http.StatusOK, result)
}

func parseSearchQuery(rawQuery string) (service.SearchInput, error) {
	params, err := url.ParseQuery(rawQuery)
	if err != nil {
		return service.SearchInput{}, &domainerr.ValidationError{Message: "Send a valid query string."}
	}
	var input service.SearchInput
	for field, values := range params {
		if len(values) != 1 {
			return service.SearchInput{}, &domainerr.ValidationError{Field: field, Message: "Provide each query parameter once."}
		}
		switch field {
		case "q":
			input.Prefix = values[0]
		case "limit":
			input.Limit = &values[0]
		case "cursor":
			input.Cursor = &values[0]
		default:
			return service.SearchInput{}, &domainerr.ValidationError{Message: "Use only q, limit, and cursor query parameters."}
		}
	}
	return input, nil
}

func writeSearchError(c *gin.Context, err error, logger *slog.Logger) {
	var validation *domainerr.ValidationError
	switch {
	case errors.Is(err, domainerr.ErrUserNotFound):
		response.AbortUnauthorized(c)
	case errors.As(err, &validation):
		response.WriteError(c, http.StatusBadRequest, "validation_error", validation.Message, validation.Field)
	default:
		logger.ErrorContext(c.Request.Context(), "user search failed", "error", err)
		response.WriteError(c, http.StatusInternalServerError, "internal_error", "An unexpected error occurred.", "")
	}
}
