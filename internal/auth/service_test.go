package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sohampatil00/Pushpad/internal/github"
	"github.com/Sohampatil00/Pushpad/internal/store"
)

type fakeProvider struct{}

func (fakeProvider) AuthorizationURL(state string) string {
	return "https://github.test/authorize?state=" + state
}
func (fakeProvider) ExchangeCode(context.Context, string) (string, error) { return "token-1", nil }
func (fakeProvider) GetUser(context.Context, string) (github.User, error) {
	return github.User{ID: 42, Login: "soham", AvatarURL: "avatar"}, nil
}
func (fakeProvider) ListRepositories(context.Context, string) ([]github.Repository, error) {
	return []github.Repository{{ID: 1, FullName: "soham/demo-app"}}, nil
}
func (fakeProvider) CreateWebhook(context.Context, string, string, string, string) error { return nil }

func TestOAuthStateIsConsumedAndSessionCreated(t *testing.T) {
	service := New(fakeProvider{}, store.New())
	state, authorizationURL, err := service.Begin()
	if err != nil || !strings.Contains(authorizationURL, state) {
		t.Fatalf("state start failed: %v %s", err, authorizationURL)
	}
	sessionToken, user, err := service.Complete(context.Background(), state, "code")
	if err != nil || sessionToken == "" || user.Login != "soham" {
		t.Fatalf("completion failed: %v", err)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(&http.Cookie{Name: SessionCookie, Value: sessionToken})
	if session, ok := service.SessionFromRequest(request); !ok || session.UserID == "" {
		t.Fatal("session was not created")
	}
	if _, _, err := service.Complete(context.Background(), state, "code"); err == nil {
		t.Fatal("OAuth state was reusable")
	}
}

func TestSessionSurvivesServiceRecreationAndEncryptsToken(t *testing.T) {
	repository := store.New()
	first := NewWithEncryptionKey(fakeProvider{}, repository, "test-encryption-secret")
	state, _, err := first.Begin()
	if err != nil {
		t.Fatal(err)
	}
	sessionToken, _, err := first.Complete(context.Background(), state, "code")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.AddCookie(&http.Cookie{Name: SessionCookie, Value: sessionToken})
	second := NewWithEncryptionKey(fakeProvider{}, repository, "test-encryption-secret")
	session, ok := second.SessionFromRequest(request)
	if !ok || session.GitHubToken != "token-1" {
		t.Fatalf("persistent session failed: %+v", session)
	}
	ciphertext, err := repository.GetOAuthToken(context.Background(), session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if string(ciphertext) == "token-1" {
		t.Fatal("OAuth token was stored in plaintext")
	}
	second.Logout(request)
	if second.HasSession(request) {
		t.Fatal("logout did not revoke session")
	}
}
