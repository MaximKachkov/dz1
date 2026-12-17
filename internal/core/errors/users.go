package domainerr

import "errors"

var (
	ErrLoginTaken          = errors.New("login is already taken")
	ErrEmailTaken          = errors.New("email is already taken")
	ErrUserNotFound        = errors.New("active user not found")
	ErrInvalidCredentials  = errors.New("invalid login or password")
	ErrInvalidRefreshToken = errors.New("invalid refresh token")
)

type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}
