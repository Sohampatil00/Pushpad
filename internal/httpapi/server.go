package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Sohampatil00/Pushpad/internal/store"
)

type Server struct {
	Store      store.Repository
	OwnerID    string
	BaseDomain string
	Logger     *slog.Logger
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.health)
	mux.HandleFunc("/readyz", s.ready)
	mux.HandleFunc("/api/v1/projects", s.projects)
	mux.HandleFunc("/api/v1/projects/", s.projectRoutes)
	mux.HandleFunc("/api/v1/deployments/", s.deploymentRoutes)
	return requestLogging(mux, s.Logger)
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
	switch r.Method {
	case http.MethodGet:
		projects, err := s.Store.ListProjects(r.Context(), s.OwnerID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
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
		if input.Name == "" || input.RepositoryID == 0 || input.RepositoryFullName == "" {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "name, repository_id, and repository_full_name are required")
			return
		}
		project, err := s.Store.CreateProject(r.Context(), s.OwnerID, s.BaseDomain, input.Name, input.RepositoryID, input.RepositoryFullName, input.Branch, input.HealthPath)
		if err != nil {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, project)
	default:
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	}
}

func (s *Server) projectRoutes(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/projects/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
		return
	}
	projectID := parts[0]
	if len(parts) == 1 && r.Method == http.MethodGet {
		project, err := s.Store.GetProject(r.Context(), s.OwnerID, projectID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "PROJECT_NOT_FOUND", "project was not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, project)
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
			input.SourceEventID = "manual-" + r.Header.Get("X-Request-ID")
		}
		deployment, err := s.Store.CreateDeployment(r.Context(), s.OwnerID, projectID, input.CommitSHA, input.SourceEventID)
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
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/deployments/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" || r.Method != http.MethodGet {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
		return
	}
	deploymentID := parts[0]
	deployment, err := s.Store.GetDeployment(r.Context(), s.OwnerID, deploymentID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "DEPLOYMENT_NOT_FOUND", "deployment was not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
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
	if len(parts) != 1 {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
		return
	}
	writeJSON(w, http.StatusOK, deployment)
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(target)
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
