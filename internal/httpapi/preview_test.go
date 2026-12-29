package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sohampatil00/Pushpad/internal/store"
)

func TestPreviewLifecycle(t *testing.T) {
	ctx := t.Context()
	repo := store.New()
	parent, err := repo.CreateProject(ctx, "owner", "pushpad.local", "main-app", 123, "example/demo", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	parent.Environment = []byte("encrypted")
	if err = repo.SaveSettings(ctx, parent); err != nil {
		t.Fatal(err)
	}
	enabled := map[string]bool{}
	handler := (&Server{Store: repo, BaseDomain: "pushpad.local", OwnerID: "owner", PreviewProjects: enabled}).Handler()
	send := func(action, assoc string, head int, accepted bool) {
		t.Helper()
		body := fmt.Sprintf(`{"number":7,"action":"%s","repository":{"id":123},"pull_request":{"author_association":"%s","base":{"ref":"main","repo":{"id":123}},"head":{"repo":{"id":%d},"sha":"%s"}}}`, action, assoc, head, strings.Repeat("a", 40))
		mac := hmac.New(sha256.New, []byte(parent.WebhookSecret))
		mac.Write([]byte(body))
		req := httptest.NewRequest("POST", "/webhooks/github/main-app", strings.NewReader(body))
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		req.Header.Set("X-GitHub-Event", "pull_request")
		req.Header.Set("X-GitHub-Delivery", action)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 202 || !strings.Contains(w.Body.String(), fmt.Sprintf(`"accepted":%t`, accepted)) {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	send("opened", "OWNER", 123, false)
	enabled[parent.ID] = true
	send("opened", "OWNER", 456, false)
	send("opened", "NONE", 123, false)
	if projects, _ := repo.ListProjects(ctx, "owner"); len(projects) != 1 {
		t.Fatal("unauthorized preview")
	}
	send("opened", "OWNER", 123, true)
	send("opened", "OWNER", 123, false)
	send("synchronize", "OWNER", 123, true)
	projects, _ := repo.ListProjects(ctx, "owner")
	if len(projects) != 2 {
		t.Fatal("expected one preview")
	}
	for _, p := range projects {
		jobs, _ := repo.ListDeployments(ctx, "owner", p.ID)
		if p.ID == parent.ID {
			if len(jobs) != 0 || p.Deleting {
				t.Fatal("parent changed")
			}
			continue
		}
		if len(p.Environment) != 0 || len(jobs) != 2 || p.Domain == parent.Domain {
			t.Fatal("preview not isolated")
		}
		req := httptest.NewRequest("PATCH", "/api/v1/projects/"+p.ID, strings.NewReader(`{"branch":"production"}`))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 409 {
			t.Fatalf("preview settings: %d", w.Code)
		}
		send("closed", "OWNER", 123, true)
		saved, _ := repo.GetProjectByID(ctx, p.ID)
		if !saved.Deleting {
			t.Fatal("close did not queue removal")
		}
		for _, job := range jobs {
			d, _ := repo.GetDeploymentByID(ctx, job.ID)
			if d.Status != "cancelled" {
				t.Fatal("job not cancelled")
			}
		}
	}
}
