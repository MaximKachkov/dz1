package domain

import (
	"strings"
	"unicode/utf8"

	"users-api/internal/core/errors"
)

func ValidateAge(age int) error {
	if age < 1 || age > 130 {
		return &domainerr.ValidationError{Field: "age", Message: "Enter an integer from 1 to 130."}
	}
	return nil
}

func ValidateDescription(description string) error {
	if utf8.RuneCountInString(description) > 1000 || strings.ContainsRune(description, '\x00') {
		return &domainerr.ValidationError{Field: "description", Message: "Use up to 1000 characters without a NUL character."}
	}
	return nil
}
