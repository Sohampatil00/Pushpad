package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sohampatil00/Pushpad/internal/store"
)

func TestProjectAndDeploymentAPI(t *testing.T) {
	server := &Server{Store: store.New(), OwnerID: "local-user", BaseDomain: "pushpad.local"}
	handler := server.Handler()

	createProject := httptest.NewRequest(http.MethodPost, "/api/v1/projects", strings.NewReader(`{"name":"demo-app","repository_id":123,"repository_full_name":"soham/demo-app","branch":"main"}`))
	createProject.Header.Set("Content-Type", "application/json")
	projectResponse := httptest.NewRecorder()
	handler.ServeHTTP(projectResponse, createProject)
	if projectResponse.Code != http.StatusCreated {
		t.Fatalf("create project status = %d, body = %s", projectResponse.Code, projectResponse.Body.String())
	}
	var project store.Project
	if err := json.NewDecoder(projectResponse.Body).Decode(&project); err != nil {
		t.Fatal(err)
	}
	if project.Domain != "demo-app.pushpad.local" {
		t.Fatalf("unexpected domain: %s", project.Domain)
	}

	createDeployment := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+project.ID+"/deployments", strings.NewReader(`{"commit_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","source_event_id":"delivery-1"}`))
	createDeployment.Header.Set("Content-Type", "application/json")
	deploymentResponse := httptest.NewRecorder()
	handler.ServeHTTP(deploymentResponse, createDeployment)
	if deploymentResponse.Code != http.StatusCreated {
		t.Fatalf("create deployment status = %d, body = %s", deploymentResponse.Code, deploymentResponse.Body.String())
	}

	healthResponse := httptest.NewRecorder()
	handler.ServeHTTP(healthResponse, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if healthResponse.Code != http.StatusOK {
		t.Fatalf("health status = %d", healthResponse.Code)
	}
}

func TestProjectAuthorizationBoundary(t *testing.T) {
	server := &Server{Store: store.New(), OwnerID: "local-user", BaseDomain: "pushpad.local"}
	project, err := server.Store.CreateProject(nil, "another-user", "pushpad.local", "private-app", 123, "someone/private-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project.ID, nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("expected hidden project, got %d", response.Code)
	}
}
