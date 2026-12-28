package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sohampatil00/Pushpad/internal/auth"
	"github.com/Sohampatil00/Pushpad/internal/github"
	"github.com/Sohampatil00/Pushpad/internal/store"
)

type testOAuthProvider struct{}

func (testOAuthProvider) AuthorizationURL(state string) string {
	return "https://github.example/authorize?state=" + state
}
func (testOAuthProvider) ExchangeCode(context.Context, string) (string, error) {
	return "test-token", nil
}
func (testOAuthProvider) GetUser(context.Context, string) (github.User, error) {
	return github.User{ID: 42, Login: "developer"}, nil
}
func (testOAuthProvider) ListRepositories(context.Context, string) ([]github.Repository, error) {
	return []github.Repository{{ID: 123, FullName: "developer/demo"}}, nil
}
func (testOAuthProvider) CreateWebhook(context.Context, string, string, string, string) error {
	return nil
}

func TestOAuthBrowserFlowAndOwnerAuthorization(t *testing.T) {
	repo := store.New()
	server := &Server{Store: repo, OwnerID: "local-user", BaseDomain: "pushpad.local", Auth: auth.NewWithEncryptionKey(testOAuthProvider{}, repo, "test-key"), WebhookBaseURL: "https://example.test/webhooks/github"}
	handler := server.Handler()
	anonymous := httptest.NewRecorder()
	handler.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous API: %d", anonymous.Code)
	}
	start := httptest.NewRecorder()
	handler.ServeHTTP(start, httptest.NewRequest(http.MethodGet, "/auth/github/start", nil))
	if start.Code != http.StatusFound {
		t.Fatalf("OAuth start: %d", start.Code)
	}
	var state *http.Cookie
	for _, cookie := range start.Result().Cookies() {
		if cookie.Name == "pushpad_oauth_state" {
			state = cookie
		}
	}
	if state == nil || !state.HttpOnly {
		t.Fatal("missing browser-bound state")
	}
	path := "/auth/github/callback?code=demo&state=" + state.Value
	wrong := httptest.NewRecorder()
	handler.ServeHTTP(wrong, httptest.NewRequest(http.MethodGet, path, nil))
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("unbound callback: %d", wrong.Code)
	}
	callback := httptest.NewRequest(http.MethodGet, path, nil)
	callback.AddCookie(state)
	complete := httptest.NewRecorder()
	handler.ServeHTTP(complete, callback)
	if complete.Code != http.StatusSeeOther {
		t.Fatalf("callback: %d %s", complete.Code, complete.Body)
	}
	cookies := complete.Result().Cookies()
	var csrf string
	for _, cookie := range cookies {
		if cookie.Name == "pushpad_csrf" {
			csrf = cookie.Value
		}
	}
	makeProject := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects", strings.NewReader(body))
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		req.Header.Set("X-CSRF-Token", csrf)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response.Code
	}
	if got := makeProject(`{"name":"demo-app","repository_id":456,"repository_full_name":"other/demo"}`); got != http.StatusForbidden {
		t.Fatalf("unowned repository: %d", got)
	}
	if got := makeProject(`{"name":"demo-app","repository_id":123,"repository_full_name":"developer/demo"}`); got != http.StatusCreated {
		t.Fatalf("owned repository: %d", got)
	}
}
