package domain

import "github.com/google/uuid"

type User struct {
	ID           uuid.UUID
	Login        string
	Email        string
	PasswordHash string
	Age          int
	Description  string
}
