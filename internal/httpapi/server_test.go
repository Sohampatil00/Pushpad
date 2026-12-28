package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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
	deploymentsResponse := httptest.NewRecorder()
	handler.ServeHTTP(deploymentsResponse, httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project.ID+"/deployments", nil))
	if deploymentsResponse.Code != http.StatusOK || !strings.Contains(deploymentsResponse.Body.String(), "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa") {
		t.Fatalf("unexpected deployment history: %d %s", deploymentsResponse.Code, deploymentsResponse.Body.String())
	}
	metricsResponse := httptest.NewRecorder()
	handler.ServeHTTP(metricsResponse, httptest.NewRequest(http.MethodGet, "/api/v1/projects/"+project.ID+"/metrics", nil))
	if metricsResponse.Code != http.StatusOK || !strings.Contains(metricsResponse.Body.String(), `"metrics"`) {
		t.Fatalf("unexpected metrics response: %d %s", metricsResponse.Code, metricsResponse.Body.String())
	}

	healthResponse := httptest.NewRecorder()
	handler.ServeHTTP(healthResponse, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if healthResponse.Code != http.StatusOK {
		t.Fatalf("health status = %d", healthResponse.Code)
	}
	deploymentID := deploymentIDFromResponse(t, deploymentResponse.Body.Bytes())
	if err := server.Store.AppendLog(nil, deploymentID, "stdout", "build complete"); err != nil {
		t.Fatal(err)
	}
	logsResponse := httptest.NewRecorder()
	handler.ServeHTTP(logsResponse, httptest.NewRequest(http.MethodGet, "/api/v1/deployments/"+deploymentID+"/logs", nil))
	if logsResponse.Code != http.StatusOK || !strings.Contains(logsResponse.Body.String(), "build complete") {
		t.Fatalf("unexpected logs response: %d %s", logsResponse.Code, logsResponse.Body.String())
	}
}

func deploymentIDFromResponse(t *testing.T, body []byte) string {
	t.Helper()
	var deployment store.Deployment
	if err := json.Unmarshal(body, &deployment); err != nil {
		t.Fatal(err)
	}
	return deployment.ID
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

func TestQueuedDeploymentCanBeCancelled(t *testing.T) {
	server := &Server{Store: store.New(), OwnerID: "local-user", BaseDomain: "pushpad.local"}
	project, err := server.Store.CreateProject(nil, "local-user", "pushpad.local", "cancel-app", 123, "soham/cancel-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	deployment, err := server.Store.CreateDeployment(nil, "local-user", project.ID, strings.Repeat("a", 40), "cancel-1")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/deployments/"+deployment.ID+"/cancel", nil)
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"cancelled"`) {
		t.Fatalf("unexpected cancellation response: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/api/v1/deployments/"+deployment.ID+"/cancel", nil)
	response = httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("expected cancellation conflict, got %d", response.Code)
	}
}

func TestDeploymentLogStreamEmitsLogsAndTerminalState(t *testing.T) {
	server := &Server{Store: store.New(), OwnerID: "local-user", BaseDomain: "pushpad.local"}
	project, err := server.Store.CreateProject(nil, "local-user", "pushpad.local", "stream-app", 123, "soham/stream-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	deployment, err := server.Store.CreateDeployment(nil, "local-user", project.ID, strings.Repeat("a", 40), "stream-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Store.AppendLog(nil, deployment.ID, "stdout", "build complete"); err != nil {
		t.Fatal(err)
	}
	if err := server.Store.UpdateDeploymentStatus(nil, deployment.ID, "building", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := server.Store.UpdateDeploymentStatus(nil, deployment.ID, "failed", "BUILD_FAILED", "failed"); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/deployments/"+deployment.ID+"/logs/stream", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "event: log") || !strings.Contains(response.Body.String(), "build complete") || !strings.Contains(response.Body.String(), `"status":"failed"`) {
		t.Fatalf("unexpected SSE response: %d %s", response.Code, response.Body.String())
	}
}

func TestPrometheusMetricsEndpoint(t *testing.T) {
	server := &Server{Store: store.New(), OwnerID: "local-user"}
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "pushpad_go_goroutines") {
		t.Fatalf("unexpected metrics response: %d %s", response.Code, response.Body.String())
	}
}

func TestGitHubWebhookVerifiesAndDeduplicates(t *testing.T) {
	server := &Server{Store: store.New(), OwnerID: "local-user", BaseDomain: "pushpad.local"}
	project, err := server.Store.CreateProject(nil, "local-user", "pushpad.local", "demo-app", 123, "soham/demo-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"ref":"refs/heads/main","after":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","repository":{"id":123}}`)
	mac := hmac.New(sha256.New, []byte(project.WebhookSecret))
	_, _ = mac.Write(body)
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/webhooks/github/demo-app", strings.NewReader(string(body)))
		req.Header.Set("X-GitHub-Event", "push")
		req.Header.Set("X-GitHub-Delivery", "delivery-123")
		req.Header.Set("X-Hub-Signature-256", signature)
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, req)
		return response
	}
	if response := request(); response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"accepted":true`) {
		t.Fatalf("unexpected webhook response: %d %s", response.Code, response.Body.String())
	}
	if response := request(); response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), "already processed") {
		t.Fatalf("unexpected duplicate response: %d %s", response.Code, response.Body.String())
	}
}

func TestGitHubWebhookRejectsInvalidSignature(t *testing.T) {
	server := &Server{Store: store.New(), OwnerID: "local-user", BaseDomain: "pushpad.local"}
	if _, err := server.Store.CreateProject(nil, "local-user", "pushpad.local", "demo-app", 123, "soham/demo-app", "main", "/"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/webhooks/github/demo-app", strings.NewReader(`{"ref":"refs/heads/main","after":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`))
	req.Header.Set("X-GitHub-Event", "push")
	req.Header.Set("X-GitHub-Delivery", "delivery-123")
	req.Header.Set("X-Hub-Signature-256", "sha256=invalid")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", response.Code)
	}
}
