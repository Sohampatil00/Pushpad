package httpapi

import (
	"context"
	"github.com/Sohampatil00/Pushpad/internal/auth"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSettingsIsolation(t *testing.T) {
	ctx := context.Background()
	repo := store.New()
	p, err := repo.CreateProject(ctx, "a", "pushpad.local", "my-app", 1, "owner/repo", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	vault := auth.NewWithEncryptionKey(nil, repo, strings.Repeat("x", 32))
	call := func(owner, method, body string) int {
		s := Server{Store: repo, OwnerID: owner, Vault: vault}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(method, "/api/v1/projects/"+p.ID, strings.NewReader(body)))
		if strings.Contains(w.Body.String(), "sample-value") {
			t.Fatal("plaintext in response")
		}
		return w.Code
	}
	body := `{"branch":"dev","environment":{"DEMO_KEY":"sample-value"}}`
	if call("b", "PATCH", body) != 404 || call("b", "DELETE", "") != 404 || call("a", "PATCH", body) != 200 {
		t.Fatal("settings access")
	}
	saved, _ := repo.GetProjectByID(ctx, p.ID)
	env, err := vault.OpenEnvironment(p.ID, saved.Environment)
	if err != nil || env["DEMO_KEY"] != "sample-value" || saved.Branch != "dev" || strings.Contains(string(saved.Environment), "sample-value") {
		t.Fatal("settings storage")
	}
	if _, err := vault.OpenEnvironment("other", saved.Environment); err == nil {
		t.Fatal("cross-project decryption")
	}
	if call("a", "DELETE", "") != 202 {
		t.Fatal("delete")
	}
	if _, err := repo.CreateDeployment(ctx, "a", p.ID, strings.Repeat("a", 40), "late"); err != store.ErrConflict {
		t.Fatal(err)
	}
}
