package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sohampatil00/Pushpad/internal/store"
)

func TestViewerScope(t *testing.T) {
	ctx := t.Context()
	repo := store.New()
	p, err := repo.CreateProject(ctx, "owner", "pushpad.local", "shared-app", 1, "example/demo", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	d, err := repo.CreateDeployment(ctx, "owner", p.ID, strings.Repeat("a", 40), "share-test")
	if err != nil {
		t.Fatal(err)
	}
	const viewer = "00000000-0000-0000-0000-000000000002"
	grants, err := ParseViewers(p.ID + ":" + viewer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ParseViewers("wrong"); err == nil {
		t.Fatal("invalid grant accepted")
	}
	handler := (&Server{Store: repo, OwnerID: viewer, Viewers: grants}).Handler()
	project := "/api/v1/projects/" + p.ID
	job := "/api/v1/deployments/" + d.ID
	check := func(method, path, body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s %s got %d: %s", method, path, w.Code, w.Body.String())
		}
		if path == "/api/v1/projects" && !strings.Contains(w.Body.String(), `"read_only":true`) {
			t.Fatal("missing read-only indicator")
		}
	}
	check("GET", "/api/v1/projects", "", 200)
	check("GET", project+"/deployments", "", 200)
	check("GET", job+"/logs", "", 200)
	check("POST", job+"/cancel", "", 404)
	check("DELETE", project, "", 404)
	check("PATCH", project, `{"branch":"other"}`, 404)
	check("POST", project+"/deployments", `{"commit_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","source_event_id":"unauthorized"}`, 404)
	delete(grants, viewer)
	check("GET", job+"/logs", "", 404)
}
