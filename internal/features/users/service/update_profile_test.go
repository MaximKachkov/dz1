package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

type updateProfileStore struct {
	called  bool
	findErr error
}

func (s *updateProfileStore) DeleteActiveProfile(context.Context, uuid.UUID) error {
	panic("unexpected profile deletion during update")
}

func (s *updateProfileStore) FindActiveUser(context.Context, uuid.UUID) (domain.User, error) {
	return domain.User{}, s.findErr
}

func (s *updateProfileStore) UpdateActiveProfile(context.Context, uuid.UUID, *int, *string) (domain.User, error) {
	s.called = true
	return domain.User{}, nil
}

func TestUpdateOwnProfileRejectsInactiveUserBeforeReturningValidationError(t *testing.T) {
	store := &updateProfileStore{findErr: domainerr.ErrUserNotFound}
	_, err := NewService(store).UpdateOwnProfile(context.Background(), uuid.New(), UpdateProfileInput{})
	if !errors.Is(err, domainerr.ErrUserNotFound) || store.called {
		t.Fatalf("want user not found before a write, got %v, wrote: %t", err, store.called)
	}
}

func TestUpdateOwnProfileValidation(t *testing.T) {
	underage, minAge, maxAge, overage := 0, 1, 130, 131
	empty := ""
	maxDescription := strings.Repeat("ё", 1000)
	longDescription := maxDescription + "ё"
	nulDescription := "a\x00b"
	for _, tt := range []struct {
		name      string
		input     UpdateProfileInput
		wantError bool
		field     string
	}{
		{"empty update", UpdateProfileInput{}, true, ""},
		{"age below minimum", UpdateProfileInput{Age: &underage}, true, "age"},
		{"minimum age", UpdateProfileInput{Age: &minAge}, false, ""},
		{"maximum age", UpdateProfileInput{Age: &maxAge}, false, ""},
		{"age above maximum", UpdateProfileInput{Age: &overage}, true, "age"},
		{"empty description", UpdateProfileInput{Description: &empty}, false, ""},
		{"1000 Unicode characters", UpdateProfileInput{Description: &maxDescription}, false, ""},
		{"1001 Unicode characters", UpdateProfileInput{Description: &longDescription}, true, "description"},
		{"description with NUL", UpdateProfileInput{Description: &nulDescription}, true, "description"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			store := &updateProfileStore{}
			_, err := NewService(store).UpdateOwnProfile(context.Background(), uuid.New(), tt.input)
			if tt.wantError {
				var validation *domainerr.ValidationError
				if !errors.As(err, &validation) || validation.Field != tt.field || store.called {
					t.Fatalf("want validation error for %q before a write, got %v, wrote: %t", tt.field, err, store.called)
				}
			} else if err != nil || !store.called {
				t.Fatalf("want a successful write, got %v, wrote: %t", err, store.called)
			}
		})
	}
}
