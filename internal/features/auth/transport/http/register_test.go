package authhttp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"users-api/internal/core/errors"
	"users-api/internal/core/transport/http/server"
	auth "users-api/internal/features/auth/service"
	"users-api/internal/features/auth/transport/http"
)

func testRouter(registrar authhttp.Registrar, logger *slog.Logger) *gin.Engine {
	router := server.NewRouter()
	authhttp.RegisterRoutes(router, registrar, logger)
	return router
}

type registrarFunc func(context.Context, auth.RegisterInput) (auth.Tokens, error)

func (f registrarFunc) Register(ctx context.Context, input auth.RegisterInput) (auth.Tokens, error) {
	return f(ctx, input)
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Field   string `json:"field"`
	} `json:"error"`
}

func requireAPIError(t *testing.T, response *httptest.ResponseRecorder, status int, code, field string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d", response.Code, status)
	}
	var body errorBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code || body.Error.Field != field || body.Error.Message == "" {
		t.Fatalf("unexpected API error: %+v", body.Error)
	}
}

func TestRegisterMapsErrors(t *testing.T) {
	for _, tt := range []struct {
		name   string
		err    error
		status int
		code   string
		field  string
	}{
		{"login conflict", domainerr.ErrLoginTaken, http.StatusConflict, "login_taken", "login"},
		{"email conflict", domainerr.ErrEmailTaken, http.StatusConflict, "email_taken", "email"},
		{"validation", &domainerr.ValidationError{Field: "age", Message: "outside range"}, http.StatusBadRequest, "validation_error", "age"},
		{"unexpected", errors.New("private database detail"), http.StatusInternalServerError, "internal_error", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(`{"age":9}`))
			router := testRouter(registrarFunc(func(ctx context.Context, input auth.RegisterInput) (auth.Tokens, error) {
				if ctx != request.Context() || input.Age != 9 {
					t.Fatal("handler did not pass the request context and input through")
				}
				return auth.Tokens{}, fmt.Errorf("service: %w", tt.err)
			}), slog.New(slog.NewTextHandler(io.Discard, nil)))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			requireAPIError(t, response, tt.status, tt.code, tt.field)
			if strings.Contains(response.Body.String(), "private database detail") {
				t.Fatal("response disclosed an internal error")
			}
		})
	}
}

func TestRegisterRejectsMalformedJSON(t *testing.T) {
	for _, body := range []string{`null`, `{`, `{}{}`, `{"unknown":true}`, `{"AGE":25}`} {
		t.Run(body, func(t *testing.T) {
			router := testRouter(registrarFunc(func(context.Context, auth.RegisterInput) (auth.Tokens, error) {
				t.Fatal("malformed input reached the service")
				return auth.Tokens{}, nil
			}), slog.Default())
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(body)))
			requireAPIError(t, response, http.StatusBadRequest, "invalid_json", "")
		})
	}
}

func TestRegisterReportsInvalidJSONFieldTypes(t *testing.T) {
	for _, tt := range []struct{ body, field string }{
		{`{"age":1.5}`, "age"},
		{`{"age":"25"}`, "age"},
		{`{"email":42}`, "email"},
		{`{"description":null}`, "description"},
	} {
		t.Run(tt.body, func(t *testing.T) {
			router := testRouter(registrarFunc(func(context.Context, auth.RegisterInput) (auth.Tokens, error) {
				t.Fatal("wrong JSON field type reached the service")
				return auth.Tokens{}, nil
			}), slog.Default())
			requireAPIError(t, registerJSON(router, tt.body), http.StatusBadRequest, "validation_error", tt.field)
		})
	}
}

func TestRouterErrorsUseJSONEnvelope(t *testing.T) {
	router := testRouter(registrarFunc(func(context.Context, auth.RegisterInput) (auth.Tokens, error) {
		t.Fatal("unmatched request reached the service")
		return auth.Tokens{}, nil
	}), slog.Default())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/does-not-exist", nil))
	requireAPIError(t, response, http.StatusNotFound, "route_not_found", "")

	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/auth/register", nil))
	requireAPIError(t, response, http.StatusMethodNotAllowed, "method_not_allowed", "")
	if response.Header().Get("Allow") != http.MethodPost {
		t.Fatal("method error should advertise POST")
	}
}
