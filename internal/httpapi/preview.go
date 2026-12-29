package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/Sohampatil00/Pushpad/internal/store"
)

// A colon cannot occur in a Git branch. The reserved value also binds cleanup
// to the original project UUID, even if an operator later reuses its slug.
const previewPrefix = "preview:"

var previewSHA = regexp.MustCompile("^[a-f0-9]{40}$")

// Called only after signature verification against the parent webhook secret.
func (s *Server) preview(w http.ResponseWriter, r *http.Request, parent store.Project, body []byte) {
	type repo struct{ ID int64 }
	type ref struct {
		Repo     repo
		Ref, SHA string
	}
	var event struct {
		Action     string
		Number     int64
		Repository repo
		PR         struct {
			Base, Head  ref
			Association string `json:"author_association"`
		} `json:"pull_request"`
	}
	delivery := r.Header.Get("X-GitHub-Delivery")
	if json.Unmarshal(body, &event) != nil || event.Number < 1 || delivery == "" || len(delivery) > 255 {
		writeError(w, 400, "INVALID_PREVIEW", "Invalid pull request or delivery ID")
		return
	}
	pr := event.PR
	if event.Repository.ID != parent.RepositoryID || pr.Base.Repo.ID != parent.RepositoryID || pr.Head.Repo.ID != parent.RepositoryID || pr.Base.Ref != parent.Branch ||
		(pr.Association != "OWNER" && pr.Association != "MEMBER" && pr.Association != "COLLABORATOR") {
		writeJSON(w, 202, map[string]any{"accepted": false, "reason": "untrusted source or different target"})
		return
	}
	closing := event.Action == "closed"
	if !closing && event.Action != "opened" && event.Action != "reopened" && event.Action != "synchronize" {
		writeJSON(w, 202, map[string]any{"accepted": false, "reason": "action ignored"})
		return
	}
	if !closing && !previewSHA.MatchString(pr.Head.SHA) {
		writeError(w, 400, "INVALID_PREVIEW", "Invalid head SHA")
		return
	}
	marker := fmt.Sprintf("%s%s:%d", previewPrefix, parent.ID, event.Number)
	hash := sha256.Sum256([]byte(marker))
	slug := fmt.Sprintf("pr-%d-%x", event.Number, hash[:10])
	ctx := r.Context()
	p, err := s.Store.GetProjectBySlug(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		if closing {
			writeJSON(w, 202, map[string]any{"accepted": false, "reason": "already removed"})
			return
		}
		p, err = s.Store.CreateProject(ctx, parent.OwnerID, s.BaseDomain, slug, parent.RepositoryID, parent.RepositoryFullName, marker, parent.HealthPath)
		if err != nil {
			p, err = s.Store.GetProjectBySlug(ctx, slug)
		}
	}
	if err != nil || p.OwnerID != parent.OwnerID || p.RepositoryID != parent.RepositoryID || p.RepositoryFullName != parent.RepositoryFullName || p.Branch != marker || len(p.Environment) > 0 {
		writeError(w, 409, "PREVIEW_CONFLICT", "Preview identity conflict")
		return
	}
	if closing {
		if !p.Deleting {
			jobs, err := s.Store.ListDeployments(ctx, p.OwnerID, p.ID)
			if err != nil {
				writeError(w, 503, "PREVIEW_BUSY", "Retry close delivery")
				return
			}
			for _, job := range jobs {
				switch job.Status {
				case "queued", "building", "starting", "health_checking":
					_, _ = s.Store.CancelDeployment(ctx, p.OwnerID, job.ID)
				}
			}
			p.Deleting = true
			if err := s.Store.SaveSettings(ctx, p); err != nil {
				writeError(w, 409, "PREVIEW_BUSY", "Retry close after promotion")
				return
			}
		}
		writeJSON(w, 202, map[string]any{"accepted": true, "removal_pending": true})
		return
	}
	job, err := s.Store.CreateDeployment(ctx, p.OwnerID, p.ID, pr.Head.SHA, delivery)
	if errors.Is(err, store.ErrDuplicateEvent) {
		writeJSON(w, 202, map[string]any{"accepted": false, "reason": "delivery already processed"})
		return
	}
	if err != nil {
		writeError(w, 409, "PREVIEW_BUSY", "Could not queue preview")
		return
	}
	writeJSON(w, 202, map[string]any{"accepted": true, "deployment_id": job.ID, "domain": p.Domain})
}
