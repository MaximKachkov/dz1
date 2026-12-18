package service

import (
	"context"
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"users-api/internal/core/domain"
	"users-api/internal/core/errors"
)

const (
	defaultSearchLimit = 20
	maxSearchLimit     = 100
	cursorVersion      = "1:"
)

var loginPrefixPattern = regexp.MustCompile(`^[A-Za-z0-9_]*$`)

type SearchStore interface {
	IsActiveUser(ctx context.Context, id uuid.UUID) (bool, error)
	SearchActiveUsers(ctx context.Context, requester uuid.UUID, prefix, after string, limit int) ([]domain.PublicProfile, error)
}

type SearchService struct {
	store SearchStore
}

func NewSearchService(store SearchStore) *SearchService {
	return &SearchService{store: store}
}

func (s *SearchService) RequireActiveUser(ctx context.Context, id uuid.UUID) error {
	active, err := s.store.IsActiveUser(ctx, id)
	if err == nil && !active {
		return domainerr.ErrUserNotFound
	}
	return err
}

type SearchInput struct {
	Prefix string
	Limit  *string
	Cursor *string
}

type SearchPage struct {
	Users      []domain.PublicProfile
	NextCursor string
}

func (s *SearchService) Search(ctx context.Context, requester uuid.UUID, input SearchInput) (SearchPage, error) {
	prefix, after, limit, err := input.validate()
	if err != nil {
		if activeErr := s.RequireActiveUser(ctx, requester); activeErr != nil {
			return SearchPage{}, activeErr
		}
		return SearchPage{}, err
	}

	users, err := s.store.SearchActiveUsers(ctx, requester, prefix, after, limit+1)
	if err != nil {
		return SearchPage{}, err
	}
	page := SearchPage{Users: users}
	if len(users) > limit {
		page.Users = users[:limit]
		page.NextCursor = encodeCursor(prefix, users[limit-1].Login)
	}
	return page, nil
}

func (input SearchInput) validate() (string, string, int, error) {
	if len(input.Prefix) > domain.MaxLoginLength || !loginPrefixPattern.MatchString(input.Prefix) {
		return "", "", 0, &domainerr.ValidationError{Field: "q", Message: "Use up to 32 ASCII letters, digits, or underscores."}
	}
	prefix := strings.ToLower(input.Prefix)

	limit := defaultSearchLimit
	if input.Limit != nil {
		value, err := strconv.ParseUint(*input.Limit, 10, 8)
		if err != nil || value < 1 || value > maxSearchLimit {
			return "", "", 0, &domainerr.ValidationError{Field: "limit", Message: "Enter an integer from 1 to 100."}
		}
		limit = int(value)
	}

	var after string
	if input.Cursor != nil {
		var valid bool
		after, valid = decodeCursor(*input.Cursor, prefix)
		if !valid {
			return "", "", 0, &domainerr.ValidationError{Field: "cursor", Message: "Use a cursor returned for this search filter."}
		}
	}

	return prefix, after, limit, nil
}

func encodeCursor(prefix, login string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cursorVersion + prefix + ":" + login))
}

func decodeCursor(cursor, prefix string) (string, bool) {
	maxPayloadLength := len(cursorVersion) + domain.MaxLoginLength + 1 + domain.MaxLoginLength
	if len(cursor) > base64.RawURLEncoding.EncodedLen(maxPayloadLength) {
		return "", false
	}
	payload, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", false
	}
	fields, versionOK := strings.CutPrefix(string(payload), cursorVersion)
	filter, login, found := strings.Cut(fields, ":")
	if !versionOK || !found || filter != prefix || !domain.IsNormalizedLogin(login) ||
		!strings.HasPrefix(login, prefix) || encodeCursor(filter, login) != cursor {
		return "", false
	}
	return login, true
}
