package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"users-api/internal/core/repository/postgres"
	authservice "users-api/internal/features/auth/service"
	"users-api/internal/testutil/postgres"
)

func TestUpdateOwnProfileWithPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := testpostgres.NewSchema(t, ctx)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	settings := authservice.TokenSettings{
		AccessSecret: "integration-access-secret", RefreshSecret: "integration-refresh-secret",
		AccessTTL: time.Minute, RefreshTTL: time.Hour,
	}
	router := newRouter(pool, settings, slog.Default())
	alice := registerForProfile(t, router,
		`{"login":"alice","email":"alice@example.com","password":"long password","age":25,"description":"Hello!"}`)
	bob := registerForProfile(t, router,
		`{"login":"bob","email":"bob@example.com","password":"long password","age":40,"description":"Bob's profile"}`)
	aliceAuth := "Bearer " + alice.AccessToken
	bobAuth := "Bearer " + bob.AccessToken

	type profile struct {
		ID, Login, Email, Description string
		Age                           int
	}
	readProfile := func(resp *httptest.ResponseRecorder) profile {
		t.Helper()
		if resp.Code != http.StatusOK || resp.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected profile response: HTTP %d, headers %v, body %s", resp.Code, resp.Header(), resp.Body)
		}
		var got profile
		if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	wantAlice := readProfile(getOwnProfile(router, aliceAuth))
	wantBob := readProfile(getOwnProfile(router, bobAuth))
	wantAlice.Age = 31
	if got := readProfile(patchOwnProfile(router, aliceAuth, `{"age":31}`)); got != wantAlice {
		t.Fatalf("age-only PATCH returned %+v, want %+v", got, wantAlice)
	}
	wantAlice.Description = ""
	if got := readProfile(patchOwnProfile(router, aliceAuth, `{"description":""}`)); got != wantAlice {
		t.Fatalf("clearing PATCH returned %+v, want %+v", got, wantAlice)
	}
	if got := readProfile(getOwnProfile(router, aliceAuth)); got != wantAlice {
		t.Fatalf("Alice's later GET returned %+v, want %+v", got, wantAlice)
	}
	if got := readProfile(getOwnProfile(router, bobAuth)); got != wantBob {
		t.Fatalf("Bob's later GET returned %+v, want %+v", got, wantBob)
	}

	for _, tt := range []struct{ body, code, message, field string }{
		{`{"age":`, "invalid_json", "Send a valid profile JSON object.", ""},
		{`null`, "invalid_json", "Send a valid profile JSON object.", ""},
		{`{"age":32} {}`, "invalid_json", "Send a valid profile JSON object.", ""},
		{`{"age":32}` + strings.Repeat(" ", 64<<10), "invalid_json", "Send a valid profile JSON object.", ""},
		{`{"age":32,"id":"` + wantBob.ID + `"}`, "invalid_json", "Send a valid profile JSON object.", ""},
		{`{"login":"other","email":"other@example.com","password":"password"}`, "invalid_json", "Send a valid profile JSON object.", ""},
		{`{}`, "validation_error", "Provide age or description.", ""},
		{`{"age":null}`, "validation_error", "Use a JSON integer.", "age"},
		{`{"age":1.5}`, "validation_error", "Use a JSON integer.", "age"},
		{`{"age":"31"}`, "validation_error", "Use a JSON integer.", "age"},
		{`{"description":null}`, "validation_error", "Use a JSON string.", "description"},
		{`{"description":2}`, "validation_error", "Use a JSON string.", "description"},
		{`{"age":0,"description":"must not be saved"}`, "validation_error", "Enter an integer from 1 to 130.", "age"},
		{`{"age":32,"description":"` + strings.Repeat("я", 1001) + `"}`, "validation_error", "Use up to 1000 characters without a NUL character.", "description"},
	} {
		requireAuthError(t, patchOwnProfile(router, aliceAuth, tt.body), http.StatusBadRequest, tt.code, tt.message, tt.field)
	}
	if got := readProfile(getOwnProfile(router, aliceAuth)); got != wantAlice {
		t.Fatalf("invalid requests changed Alice's profile: got %+v, want %+v", got, wantAlice)
	}

	wantAlice.Age = 33
	wantAlice.Description = "New description"
	if got := readProfile(patchOwnProfile(router, aliceAuth, `{"age":33,"description":"New description"}`)); got != wantAlice {
		t.Fatalf("PATCH with both fields returned %+v, want %+v", got, wantAlice)
	}

	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, body := range []string{`{"age":130}`, `{"description":"` + strings.Repeat("я", 1000) + `"}`} {
		go func() {
			<-start
			results <- patchOwnProfile(router, aliceAuth, body)
		}()
	}
	close(start)
	readProfile(<-results)
	readProfile(<-results)
	wantAlice.Age = 130
	wantAlice.Description = strings.Repeat("я", 1000)
	if got := readProfile(getOwnProfile(router, aliceAuth)); got != wantAlice {
		t.Fatalf("concurrent requests returned profile %+v, want %+v", got, wantAlice)
	}

	requireUnauthorizedProfile(t, patchOwnProfile(router, "", `{"age":32}`))
	requireUnauthorizedProfile(t, patchOwnProfile(router, "Bearer "+alice.RefreshToken, `{"age":32}`))
	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() WHERE id = $1", wantAlice.ID); err != nil {
		t.Fatal(err)
	}
	requireUnauthorizedProfile(t, patchOwnProfile(router, aliceAuth, `{"age":32}`))
	requireUnauthorizedProfile(t, patchOwnProfile(router, aliceAuth, `{"age":`))
	requireUnauthorizedProfile(t, patchOwnProfile(router, aliceAuth, `{"age":0}`))
}

func patchOwnProfile(router http.Handler, authorization, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPatch, "/profile/my", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	return resp
}
