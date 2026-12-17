package response

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func WriteError(c *gin.Context, status int, code, message, field string) {
	c.JSON(status, gin.H{"error": apiError{Code: code, Message: message, Field: field}})
}

func AbortUnauthorized(c *gin.Context) {
	c.Abort()
	c.Header("WWW-Authenticate", "Bearer")
	WriteError(c, http.StatusUnauthorized, "unauthorized", "A valid access token is required.", "")
}
