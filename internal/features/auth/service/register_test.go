package service

import (
	"errors"
	"strings"
	"testing"

	"users-api/internal/core/errors"
)

func TestNormalizeRegistration(t *testing.T) {
	input := RegisterInput{
		Login: "  A_L  ", Email: "\t Alice@Example.COM ", Age: 1,
		Password: " тайна  ", Description: strings.Repeat("ё", 1000),
	}
	got, err := normalizeRegistration(input)
	if err != nil {
		t.Fatal(err)
	}
	want := input
	want.Login, want.Email = "a_l", "alice@example.com"
	if got != want {
		t.Fatal("expected only login and email to be normalized")
	}

	input.Login = strings.Repeat("A", 32)
	input.Age = 130
	input.Password = strings.Repeat("界", 24)
	input.Description = ""
	if _, err := normalizeRegistration(input); err != nil {
		t.Fatalf("expected maximum-length login and password and maximum age to be accepted: %v", err)
	}
}

func TestRegisterValidation(t *testing.T) {
	valid := RegisterInput{Login: "alice", Email: "alice@example.com", Password: "secret 1", Age: 30}
	for _, tt := range []struct {
		name   string
		field  string
		change func(*RegisterInput)
	}{
		{"short login", "login", func(i *RegisterInput) { i.Login = "ab" }},
		{"long login", "login", func(i *RegisterInput) { i.Login = strings.Repeat("a", 33) }},
		{"non-ASCII login", "login", func(i *RegisterInput) { i.Login = "абв" }},
		{"invalid email", "email", func(i *RegisterInput) { i.Email = "example" }},
		{"email display name", "email", func(i *RegisterInput) { i.Email = "Alice <alice@example.com>" }},
		{"long email", "email", func(i *RegisterInput) { i.Email = strings.Repeat("a", 3000) + "@example.com" }},
		{"short Unicode password", "password", func(i *RegisterInput) { i.Password = strings.Repeat("界", 7) }},
		{"long UTF-8 password", "password", func(i *RegisterInput) { i.Password = strings.Repeat("界", 24) + "a" }},
		{"missing or zero age", "age", func(i *RegisterInput) { i.Age = 0 }},
		{"age below minimum", "age", func(i *RegisterInput) { i.Age = -1 }},
		{"age above maximum", "age", func(i *RegisterInput) { i.Age = 131 }},
		{"long description", "description", func(i *RegisterInput) { i.Description = strings.Repeat("ё", 1001) }},
		{"NUL in description", "description", func(i *RegisterInput) { i.Description = "a\x00b" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := valid
			tt.change(&input)
			_, err := normalizeRegistration(input)
			var validation *domainerr.ValidationError
			if !errors.As(err, &validation) || validation.Field != tt.field {
				t.Fatalf("expected a validation error for %s, got %v", tt.field, err)
			}
		})
	}
}
