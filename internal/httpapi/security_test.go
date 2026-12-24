package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCSRFRejectsAuthenticatedMutation(t *testing.T) {
	handler := csrfProtected(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/projects", nil)
	request.AddCookie(&http.Cookie{Name: "pushpad_session", Value: "session"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected CSRF rejection, got %d", response.Code)
	}
}

func TestCSRFAllowsMatchingToken(t *testing.T) {
	handler := csrfProtected(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/projects", nil)
	request.AddCookie(&http.Cookie{Name: "pushpad_session", Value: "session"})
	request.AddCookie(&http.Cookie{Name: "pushpad_csrf", Value: "csrf-token"})
	request.Header.Set("X-CSRF-Token", "csrf-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("expected CSRF success, got %d", response.Code)
	}
}
