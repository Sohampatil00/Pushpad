package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/auth"
	"github.com/Sohampatil00/Pushpad/internal/github"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"github.com/Sohampatil00/Pushpad/web"
)

type Server struct {
	Viewers         Viewers
	PreviewProjects map[string]bool
	Vault           *auth.Service
	Store           store.Repository
	OwnerID         string
	BaseDomain      string
	Logger          *slog.Logger
	Auth            *auth.Service
	WebhookBaseURL  string
	SecureCookies   bool
	startedAt       time.Time
}

func (s *Server) Handler() http.Handler {
	if s.startedAt.IsZero() {
		s.startedAt = time.Now()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.health)
	mux.HandleFunc("/readyz", s.ready)
	mux.HandleFunc("/metrics", s.metrics)
	mux.HandleFunc("/api/v1/projects", s.projects)
	mux.HandleFunc("/api/v1/projects/", s.projectRoutes)
	mux.HandleFunc("/api/v1/deployments/", s.deploymentRoutes)
	mux.HandleFunc("/webhooks/github/", s.githubWebhook)
	mux.HandleFunc("/auth/github/start", s.githubStart)
	mux.HandleFunc("/auth/github/callback", s.githubCallback)
	mux.HandleFunc("/auth/logout", s.logout)
	mux.HandleFunc("/me", s.me)
	mux.HandleFunc("/api/v1/repositories", s.repositories)
	mux.Handle("/", web.Handler())
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Auth != nil && strings.HasPrefix(r.URL.Path, "/api/v1/") {
			session, ok := s.Auth.SessionFromRequest(r)
			if !ok {
				writeError(w, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED", "GitHub login is required")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, session.UserID))
		}
		mux.ServeHTTP(w, r)
	})
	return requestLogging(rateLimited(csrfProtected(protected)), s.Logger)
}

func (s *Server) metrics(w http.ResponseWriter, _ *http.Request) {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	started := s.startedAt
	if started.IsZero() {
		started = time.Now()
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintf(w, "# HELP pushpad_process_uptime_seconds API process uptime in seconds.\n# TYPE pushpad_process_uptime_seconds gauge\npushpad_process_uptime_seconds %.0f\n", time.Since(started).Seconds())
	fmt.Fprintf(w, "# HELP pushpad_go_memory_alloc_bytes Go heap bytes currently allocated.\n# TYPE pushpad_go_memory_alloc_bytes gauge\npushpad_go_memory_alloc_bytes %d\n", memory.Alloc)
	fmt.Fprintf(w, "# HELP pushpad_go_goroutines Number of goroutines.\n# TYPE pushpad_go_goroutines gauge\npushpad_go_goroutines %d\n", runtime.NumGoroutine())
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "DATABASE_UNAVAILABLE", "database is not ready")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) projects(w http.ResponseWriter, r *http.Request) {
	ownerID := s.currentOwner(r)
	switch r.Method {
	case http.MethodGet:
		projects, err := s.Store.ListProjects(r.Context(), ownerID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		for id := range s.Viewers[ownerID] {
			p, e := s.Store.GetProjectByID(r.Context(), id)
			if e == nil && p.OwnerID != ownerID {
				p.ReadOnly = true
				projects = append(projects, p)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"projects": projects})
	case http.MethodPost:
		var input struct {
			Name               string `json:"name"`
			RepositoryID       int64  `json:"repository_id"`
			RepositoryFullName string `json:"repository_full_name"`
			Branch             string `json:"branch"`
			HealthPath         string `json:"health_path"`
		}
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		if strings.HasPrefix(input.Branch, previewPrefix) || input.Name == "" || input.RepositoryID == 0 || input.RepositoryFullName == "" {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "name, repository_id, and repository_full_name are required")
			return
		}
		if s.Auth != nil {
			repos, _, err := s.Auth.Repositories(r.Context(), r)
			if err != nil {
				writeError(w, http.StatusBadGateway, "GITHUB_API_FAILED", "could not verify repository access")
				return
			}
			allowed := false
			for _, repo := range repos {
				if repo.ID == input.RepositoryID && strings.EqualFold(repo.FullName, input.RepositoryFullName) {
					allowed = true
					break
				}
			}
			if !allowed {
				writeError(w, http.StatusForbidden, "REPOSITORY_FORBIDDEN", "repository is not accessible")
				return
			}
		}
		project, err := s.Store.CreateProject(r.Context(), ownerID, s.BaseDomain, input.Name, input.RepositoryID, input.RepositoryFullName, input.Branch, input.HealthPath)
		if err != nil {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		if s.Auth != nil && s.Auth.HasSession(r) {
			callbackURL := strings.TrimRight(s.WebhookBaseURL, "/") + "/" + project.Slug
			if err := s.Auth.RegisterWebhook(r.Context(), r, project.RepositoryFullName, callbackURL, project.WebhookSecret); err != nil {
				writeError(w, http.StatusBadGateway, "WEBHOOK_REGISTRATION_FAILED", "project created but GitHub webhook registration failed")
				return
			}
		}
		writeJSON(w, http.StatusCreated, project)
	default:
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	}
}

func (s *Server) projectRoutes(w http.ResponseWriter, r *http.Request) {
	ownerID := s.currentOwner(r)
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/projects/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
		return
	}
	projectID := parts[0]
	if r.Method == http.MethodGet {
		ownerID = s.readScope(r.Context(), ownerID, projectID)
	}
	if len(parts) == 1 && (r.Method == "PATCH" || r.Method == "DELETE") {
		p, err := s.Store.GetProject(r.Context(), ownerID, projectID)
		if err != nil {
			writeError(w, 404, "PROJECT_NOT_FOUND", "project not found")
			return
		}
		if r.Method == "DELETE" {
			p.Deleting = true
		} else {
			var in struct {
				Name        *string
				Branch      *string
				Health      *string `json:"health_path"`
				Environment map[string]string
			}
			if decodeJSON(r, &in) != nil {
				writeError(w, 400, "INVALID_JSON", "invalid settings")
				return
			}
			if strings.HasPrefix(p.Branch, previewPrefix) || (in.Branch != nil && strings.HasPrefix(*in.Branch, previewPrefix)) {
				writeError(w, 409, "PREVIEW_SETTINGS", "Preview settings are managed by the parent project")
				return
			}
			if in.Name != nil {
				p.Name = *in.Name
			}
			if in.Branch != nil {
				p.Branch = *in.Branch
			}
			if in.Health != nil {
				p.HealthPath = *in.Health
			}
			if in.Environment != nil {
				p.Environment, err = s.Vault.SealEnvironment(p.ID, in.Environment)
				if err != nil {
					writeError(w, 400, "INVALID_ENV", err.Error())
					return
				}
			}
		}
		if err = s.Store.SaveSettings(r.Context(), p); err != nil {
			writeError(w, 409, "CONFLICT", "check settings and finish active jobs before deletion")
			return
		}
		if p.Deleting {
			writeJSON(w, 202, p)
		} else {
			writeJSON(w, 200, p)
		}
		return
	}
	if len(parts) == 2 && parts[1] == "webhook" && r.Method == http.MethodPost {
		project, err := s.Store.GetProject(r.Context(), ownerID, projectID)
		if err != nil {
			writeError(w, http.StatusNotFound, "PROJECT_NOT_FOUND", "project was not found")
			return
		}
		if s.Auth == nil {
			writeError(w, http.StatusNotImplemented, "OAUTH_NOT_CONFIGURED", "GitHub OAuth is not configured")
			return
		}
		if strings.HasPrefix(project.Branch, previewPrefix) {
			writeError(w, 409, "PREVIEW_SETTINGS", "Preview webhooks are managed by the parent project")
			return
		}
		callback := strings.TrimRight(s.WebhookBaseURL, "/") + "/" + project.Slug
		if err := s.Auth.RegisterWebhook(r.Context(), r, project.RepositoryFullName, callback, project.WebhookSecret); err != nil {
			writeError(w, http.StatusBadGateway, "WEBHOOK_REGISTRATION_FAILED", "could not register GitHub webhook")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"registered": true})
		return
	}
	if len(parts) == 1 && r.Method == http.MethodGet {
		project, err := s.Store.GetProject(r.Context(), ownerID, projectID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "PROJECT_NOT_FOUND", "project was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		project.ReadOnly = ownerID != s.currentOwner(r)
		writeJSON(w, http.StatusOK, project)
		return
	}
	if len(parts) == 2 && parts[1] == "deployments" && r.Method == http.MethodGet {
		deploymentsList, err := s.Store.ListDeployments(r.Context(), ownerID, projectID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "PROJECT_NOT_FOUND", "project was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deployments": deploymentsList})
		return
	}
	if len(parts) == 2 && parts[1] == "metrics" && r.Method == http.MethodGet {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		metrics, err := s.Store.Metrics(r.Context(), ownerID, projectID, limit)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "PROJECT_NOT_FOUND", "project was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"metrics": metrics})
		return
	}
	if len(parts) == 2 && parts[1] == "deployments" && r.Method == http.MethodPost {
		var input struct {
			CommitSHA     string `json:"commit_sha"`
			SourceEventID string `json:"source_event_id"`
		}
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
			return
		}
		if input.SourceEventID == "" {
			token, err := auth.RandomToken(16)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not generate event ID")
				return
			}
			input.SourceEventID = "manual-" + token
		}
		deployment, err := s.Store.CreateDeployment(r.Context(), ownerID, projectID, input.CommitSHA, input.SourceEventID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "PROJECT_NOT_FOUND", "project was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, deployment)
		return
	}
	writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
}

func (s *Server) deploymentRoutes(w http.ResponseWriter, r *http.Request) {
	ownerID := s.currentOwner(r)
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/deployments/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
		return
	}
	deploymentID := parts[0]
	if len(parts) == 2 && parts[1] == "rollback" && r.Method == http.MethodPost {
		deployment, err := s.Store.RequestRollback(r.Context(), ownerID, deploymentID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "DEPLOYMENT_NOT_FOUND", "deployment was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "ROLLBACK_NOT_ALLOWED", err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, deployment)
		return
	}
	if len(parts) == 2 && parts[1] == "cancel" && r.Method == http.MethodPost {
		deployment, err := s.Store.CancelDeployment(r.Context(), ownerID, deploymentID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "DEPLOYMENT_NOT_FOUND", "deployment was not found")
			return
		}
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, "CANCELLATION_NOT_ALLOWED", "deployment has already reached the promotion gate or finished")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, deployment)
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	if len(s.Viewers[ownerID]) > 0 {
		if d, e := s.Store.GetDeploymentByID(r.Context(), deploymentID); e == nil {
			ownerID = s.readScope(r.Context(), ownerID, d.ProjectID)
		}
	}
	deployment, err := s.Store.GetDeployment(r.Context(), ownerID, deploymentID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "DEPLOYMENT_NOT_FOUND", "deployment was not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if len(parts) == 2 && parts[1] == "runtime-logs" {
		logs, e := s.Store.RuntimeLogs(r.Context(), deployment.ID)
		if e != nil {
			writeError(w, 500, "LOG_ERROR", "runtime logs unavailable")
			return
		}
		writeJSON(w, 200, map[string]string{"logs": logs})
		return
	}
	if len(parts) == 2 && parts[1] == "logs" {
		logs, err := s.Store.Logs(r.Context(), deploymentID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "DEPLOYMENT_NOT_FOUND", "deployment was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
		return
	}
	if len(parts) == 3 && parts[1] == "logs" && parts[2] == "stream" {
		s.streamLogs(w, r, ownerID, deploymentID)
		return
	}
	if len(parts) != 1 {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
		return
	}
	writeJSON(w, http.StatusOK, deployment)
}

func (s *Server) streamLogs(w http.ResponseWriter, r *http.Request, ownerID, deploymentID string) {
	if _, err := s.Store.GetDeployment(r.Context(), ownerID, deploymentID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "DEPLOYMENT_NOT_FOUND", "deployment was not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "SSE_UNSUPPORTED", "streaming is not supported")
		return
	}
	lastSequence := int64(0)
	if value := r.Header.Get("Last-Event-ID"); value != "" {
		lastSequence, _ = strconv.ParseInt(value, 10, 64)
	}
	if value := r.URL.Query().Get("after"); value != "" {
		lastSequence, _ = strconv.ParseInt(value, 10, 64)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		logs, err := s.Store.Logs(r.Context(), deploymentID)
		if err != nil {
			return
		}
		for _, entry := range logs {
			if entry.SequenceNo <= lastSequence {
				continue
			}
			payload, _ := json.Marshal(entry)
			fmt.Fprintf(w, "id: %d\nevent: log\ndata: %s\n\n", entry.SequenceNo, payload)
			lastSequence = entry.SequenceNo
			flusher.Flush()
		}
		deployment, err := s.Store.GetDeployment(r.Context(), ownerID, deploymentID)
		if err != nil {
			return
		}
		if isTerminalDeployment(deployment.Status) {
			fmt.Fprintf(w, "event: deployment\ndata: {\"status\":%q}\n\n", deployment.Status)
			flusher.Flush()
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}

func isTerminalDeployment(status string) bool {
	switch status {
	case "promoted", "superseded", "failed", "cancelled", "rolled_back":
		return true
	}
	return false
}

func (s *Server) githubWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	slug := strings.Trim(strings.TrimPrefix(r.URL.Path, "/webhooks/github/"), "/")
	if slug == "" {
		writeError(w, http.StatusNotFound, "PROJECT_NOT_FOUND", "project was not found")
		return
	}
	project, err := s.Store.GetProjectBySlug(r.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "PROJECT_NOT_FOUND", "project was not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "could not read webhook body")
		return
	}
	defer r.Body.Close()
	if !github.VerifyWebhookSignature(project.WebhookSecret, body, r.Header.Get("X-Hub-Signature-256")) {
		writeError(w, http.StatusUnauthorized, "INVALID_WEBHOOK_SIGNATURE", "webhook signature is invalid")
		return
	}
	if r.Header.Get("X-GitHub-Event") == "pull_request" && s.PreviewProjects[project.ID] && !project.Deleting && !strings.HasPrefix(project.Branch, previewPrefix) {
		s.preview(w, r, project, body)
		return
	}
	if r.Header.Get("X-GitHub-Event") != "push" || strings.HasPrefix(project.Branch, previewPrefix) {
		writeJSON(w, http.StatusAccepted, map[string]any{"accepted": false, "reason": "event ignored"})
		return
	}
	deliveryID := r.Header.Get("X-GitHub-Delivery")
	if deliveryID == "" {
		writeError(w, http.StatusBadRequest, "MISSING_DELIVERY_ID", "GitHub delivery ID is required")
		return
	}
	event, err := github.ParsePushEvent(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_WEBHOOK_PAYLOAD", "webhook payload is invalid")
		return
	}
	if event.Repository.ID != project.RepositoryID {
		writeError(w, http.StatusForbidden, "REPOSITORY_MISMATCH", "webhook repository does not match project")
		return
	}
	if event.Ref != "refs/heads/"+project.Branch || event.After == strings.Repeat("0", 40) {
		writeJSON(w, http.StatusAccepted, map[string]any{"accepted": false, "reason": "branch ignored"})
		return
	}
	deployment, err := s.Store.CreateDeployment(r.Context(), project.OwnerID, project.ID, event.After, deliveryID)
	if errors.Is(err, store.ErrDuplicateEvent) {
		writeJSON(w, http.StatusAccepted, map[string]any{"accepted": false, "reason": "delivery already processed"})
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "DEPLOYMENT_NOT_CREATED", err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"accepted": true, "deployment_id": deployment.ID})
}

func (s *Server) currentOwner(r *http.Request) string {
	if s.Auth != nil {
		id, _ := r.Context().Value(principalKey{}).(string)
		return id
	}
	return s.OwnerID
}

func (s *Server) githubStart(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		writeError(w, http.StatusNotImplemented, "OAUTH_NOT_CONFIGURED", "GitHub OAuth is not configured")
		return
	}
	state, authorizationURL, err := s.Auth.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "OAUTH_START_FAILED", "could not start GitHub OAuth")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "pushpad_oauth_state", Value: state, Path: "/auth/github/callback", HttpOnly: true, Secure: s.SecureCookies, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	http.Redirect(w, r, authorizationURL, http.StatusFound)
}

func (s *Server) githubCallback(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		writeError(w, http.StatusNotImplemented, "OAUTH_NOT_CONFIGURED", "GitHub OAuth is not configured")
		return
	}
	if oauthError := r.URL.Query().Get("error"); oauthError != "" {
		writeError(w, http.StatusUnauthorized, "OAUTH_DENIED", "GitHub OAuth was denied")
		return
	}
	state := r.URL.Query().Get("state")
	cookie, cookieErr := r.Cookie("pushpad_oauth_state")
	if cookieErr != nil || state == "" || cookie.Value != state {
		writeError(w, http.StatusUnauthorized, "OAUTH_STATE_MISMATCH", "OAuth browser state is invalid")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "pushpad_oauth_state", Path: "/auth/github/callback", MaxAge: -1, HttpOnly: true, Secure: s.SecureCookies})
	sessionToken, _, err := s.Auth.Complete(r.Context(), state, r.URL.Query().Get("code"))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "OAUTH_CALLBACK_FAILED", "GitHub OAuth callback failed")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: auth.SessionCookie, Value: sessionToken, Path: "/", HttpOnly: true, Secure: s.SecureCookies, SameSite: http.SameSiteLaxMode, MaxAge: 86400})
	csrfToken, _ := auth.RandomToken(32)
	http.SetCookie(w, &http.Cookie{Name: "pushpad_csrf", Value: csrfToken, Path: "/", HttpOnly: false, Secure: s.SecureCookies, SameSite: http.SameSiteLaxMode, MaxAge: 86400})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
		return
	}
	if s.Auth != nil {
		s.Auth.Logout(r)
	}
	http.SetCookie(w, &http.Cookie{Name: auth.SessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.SecureCookies, MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: "pushpad_csrf", Value: "", Path: "/", Secure: s.SecureCookies, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"logged_out": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false, "local_mode": true})
		return
	}
	session, ok := s.Auth.SessionFromRequest(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "user_id": session.UserID})
}

func (s *Server) repositories(w http.ResponseWriter, r *http.Request) {
	if s.Auth == nil {
		writeError(w, http.StatusNotImplemented, "OAUTH_NOT_CONFIGURED", "GitHub OAuth is not configured")
		return
	}
	repositories, authenticated, err := s.Auth.Repositories(r.Context(), r)
	if !authenticated {
		writeError(w, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED", "GitHub login is required")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "GITHUB_API_FAILED", "could not list GitHub repositories")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repositories": repositories})
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		return fmt.Errorf("request body is too large")
	}
	return json.Unmarshal(data, target)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func requestLogging(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if logger != nil {
			logger.Info("request", "method", r.Method, "path", r.URL.Path)
		}
	})
}
