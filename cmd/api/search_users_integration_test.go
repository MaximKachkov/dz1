package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"users-api/internal/core/repository/postgres"
	authservice "users-api/internal/features/auth/service"
	"users-api/internal/testutil/postgres"
)

func TestSearchUsersWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testpostgres.NewSchema(t, ctx)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	router := newRouter(pool, authservice.TokenSettings{
		AccessSecret: "integration-access-secret", RefreshSecret: "integration-refresh-secret",
		AccessTTL: time.Minute, RefreshTTL: time.Hour,
	}, slog.Default())
	caller := registerForProfile(t, router,
		`{"login":"caller","email":"caller@example.com","password":"long password","age":29}`)
	authorization := "Bearer " + caller.AccessToken
	ids := make(map[string]string)
	addUser := func(login string) {
		t.Helper()
		var id string
		err := pool.QueryRow(ctx, `INSERT INTO users (id, login, email, password_hash, age, description)
VALUES (gen_random_uuid(), $1, $2, 'unused', 30, 'hello') RETURNING id::text`, login, login+"@example.com").Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		ids[login] = id
	}
	for _, login := range []string{"al_cat", "al2dog", "al_boat", "al_dog", "al_ant", "xal_ant"} {
		addUser(login)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() WHERE login = 'al_boat'"); err != nil {
		t.Fatal(err)
	}

	readPage := func(query string, wantLogins []string, wantCursor bool) string {
		t.Helper()
		resp := getUsers(router, authorization, query)
		if resp.Code != http.StatusOK || resp.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("GET /users%s returned HTTP %d, headers %v, body %s", query, resp.Code, resp.Header(), resp.Body)
		}
		var page struct {
			Users      []map[string]any
			NextCursor *string `json:"next_cursor"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(resp.Body.Bytes(), &fields); err != nil {
			t.Fatal(err)
		}
		_, hasCursor := fields["next_cursor"]
		if page.Users == nil || hasCursor != wantCursor || (wantCursor && (page.NextCursor == nil || *page.NextCursor == "")) {
			t.Fatalf("incorrect page: %s", resp.Body)
		}
		logins := make([]string, 0, len(page.Users))
		for _, user := range page.Users {
			login, _ := user["login"].(string)
			logins = append(logins, login)
			if len(user) != 4 || user["id"] != ids[login] || user["age"] != float64(30) || user["description"] != "hello" {
				t.Fatalf("incorrect public profile: %v", user)
			}
		}
		if !slices.Equal(logins, wantLogins) {
			t.Fatalf("logins = %v, want %v", logins, wantLogins)
		}
		if page.NextCursor != nil {
			return url.QueryEscape(*page.NextCursor)
		}
		return ""
	}

	cursor := readPage("?q=AL_&limit=1", []string{"al_ant"}, true)
	// Continuation uses the saved login even after the boundary row becomes inactive.
	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() WHERE login = 'al_ant'"); err != nil {
		t.Fatal(err)
	}
	readPage("?q=al_&limit=2&cursor="+cursor, []string{"al_cat", "al_dog"}, false)
	readPage("?q=al", []string{"al2dog", "al_cat", "al_dog"}, false)
	readPage("?q=absent", nil, false)
	allCursor := readPage("?limit=1", []string{"al2dog"}, true)
	readPage("?q=&limit=1&cursor="+allCursor, []string{"al_cat"}, true)

	for _, tt := range []struct{ query, field string }{
		{"?q=al&cursor=" + cursor, "cursor"},
		{"?cursor=" + cursor, "cursor"},
		{"?q=al_&cursor=broken", "cursor"},
		{"?cursor=", "cursor"},
		{"?q=al%25", "q"},
		{"?q=" + strings.Repeat("a", 33), "q"},
		{"?limit=0", "limit"},
		{"?limit=101", "limit"},
		{"?limit=1.5", "limit"},
		{"?limit=", "limit"},
		{"?limit=1&limit=2", "limit"},
		{"?offset=10", ""},
		{"?q=%ZZ", ""},
	} {
		t.Run(tt.query, func(t *testing.T) {
			resp := getUsers(router, authorization, tt.query)
			var body struct {
				Error struct{ Code, Field, Message string }
			}
			if resp.Code != http.StatusBadRequest || json.Unmarshal(resp.Body.Bytes(), &body) != nil ||
				body.Error.Code != "validation_error" || body.Error.Field != tt.field || body.Error.Message == "" {
				t.Fatalf("expected validation error for %q, got HTTP %d: %s", tt.field, resp.Code, resp.Body)
			}
		})
	}

	wantLogins := make([]string, 21)
	for i := range wantLogins {
		login := fmt.Sprintf("page%02d", i)
		addUser(login)
		wantLogins[i] = login
	}
	cursor = readPage("?q=page", wantLogins[:20], true)
	readPage("?q=PAGE&limit=100&cursor="+cursor, wantLogins[20:], false)

	requireUnauthorizedProfile(t, getUsers(router, "", "?limit=0"))
	requireUnauthorizedProfile(t, getUsers(router, "Bearer "+caller.RefreshToken, ""))
	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() WHERE login = 'caller'"); err != nil {
		t.Fatal(err)
	}
	requireUnauthorizedProfile(t, getUsers(router, authorization, ""))
	requireUnauthorizedProfile(t, getUsers(router, authorization, "?q=%ZZ"))
	requireUnauthorizedProfile(t, getUsers(router, authorization, "?limit=0"))
}

func getUsers(router http.Handler, authorization, query string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/users"+query, nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	return resp
}
