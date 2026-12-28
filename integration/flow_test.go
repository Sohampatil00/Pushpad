package integration

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/httpapi"
	"github.com/Sohampatil00/Pushpad/internal/runner"
	platformruntime "github.com/Sohampatil00/Pushpad/internal/runtime"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"github.com/Sohampatil00/Pushpad/internal/worker"
)

type fakeCheckout struct{ calls int }

func (f *fakeCheckout) Checkout(context.Context, string, string, string) error {
	f.calls++
	return nil
}

type fakeRuntime struct {
	builds   int
	starts   int
	options  runner.RunOptions
	buildErr error
}

func (f *fakeRuntime) BuildWithLogs(_ context.Context, options runner.BuildOptions, logs io.Writer) error {
	f.builds++
	_, err := io.WriteString(logs, "build started\nbuild complete\n")
	if err != nil {
		return err
	}
	return f.buildErr
}

func (f *fakeRuntime) Start(_ context.Context, options runner.RunOptions) (string, []byte, error) {
	f.starts++
	f.options = options
	return "fake-container", []byte("fake-container\n"), nil
}

type fakeHealth struct{ checks int }

func (f *fakeHealth) Check(context.Context, int, string, time.Duration) error {
	f.checks++
	return nil
}

var _ platformruntime.Runtime = (*fakeRuntime)(nil)

type fakeRouter struct{ promotions int }

func (r *fakeRouter) Promote(context.Context, string, int) error { r.promotions++; return nil }

func TestSignedPushFailureAndRollback(t *testing.T) {
	ctx := context.Background()
	repo := store.New()
	project, err := repo.CreateProject(ctx, "local-user", "pushpad.local", "webhook-integration", 123, "soham/demo", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	handler := (&httpapi.Server{Store: repo, OwnerID: "local-user", BaseDomain: "pushpad.local"}).Handler()
	push := func(sha, event string) string {
		t.Helper()
		body := `{"ref":"refs/heads/main","after":"` + sha + `","repository":{"id":123}}`
		mac := hmac.New(sha256.New, []byte(project.WebhookSecret))
		_, _ = mac.Write([]byte(body))
		req := httptest.NewRequest(http.MethodPost, "/webhooks/github/"+project.Slug, strings.NewReader(body))
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		req.Header.Set("X-GitHub-Delivery", event)
		req.Header.Set("X-GitHub-Event", "push")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusAccepted {
			t.Fatalf("webhook: %d %s", response.Code, response.Body)
		}
		var result struct {
			DeploymentID string `json:"deployment_id"`
		}
		decodeBody(t, response.Body.Bytes(), &result)
		return result.DeploymentID
	}
	runtime := &fakeRuntime{}
	routing := &fakeRouter{}
	service := worker.New(repo, &fakeCheckout{}, runtime, &fakeHealth{})
	service.Router = routing
	run := func() {
		t.Helper()
		ok, err := service.RunOnce(ctx)
		if !ok || err != nil {
			t.Fatalf("worker: %v %v", ok, err)
		}
	}
	first := push(strings.Repeat("a", 40), "push-1")
	run()
	if first == "" || push(strings.Repeat("a", 40), "push-1") != "" {
		t.Fatal("webhook deduplication failed")
	}
	runtime.buildErr = errors.New("invalid Dockerfile")
	bad := push(strings.Repeat("b", 40), "push-2")
	run()
	failed, err := repo.GetDeploymentByID(ctx, bad)
	active, _ := repo.GetProjectByID(ctx, project.ID)
	if err != nil || failed.Status != "failed" || active.ActiveDeploymentID == nil || *active.ActiveDeploymentID != first || routing.promotions != 1 {
		t.Fatalf("failed candidate changed route: %+v %+v", failed, active)
	}
	runtime.buildErr = nil
	second := push(strings.Repeat("c", 40), "push-3")
	run()
	response := doJSON(t, handler, http.MethodPost, "/api/v1/deployments/"+first+"/rollback", "{}")
	if response.Code != http.StatusAccepted {
		t.Fatalf("rollback: %d %s", response.Code, response.Body)
	}
	var rollback store.Deployment
	decodeBody(t, response.Body.Bytes(), &rollback)
	run()
	active, _ = repo.GetProjectByID(ctx, project.ID)
	previous, _ := repo.GetDeploymentByID(ctx, second)
	if active.ActiveDeploymentID == nil || *active.ActiveDeploymentID != rollback.ID || previous.Status != "superseded" || rollback.CommitSHA != strings.Repeat("a", 40) || routing.promotions != 3 {
		t.Fatalf("rollback failed: %+v %+v %+v", active, previous, rollback)
	}
}

func TestDeploymentLifecycleAcrossHTTPAndWorker(t *testing.T) {
	ctx := context.Background()
	repo := store.New()
	server := &httpapi.Server{Store: repo, OwnerID: "local-user", BaseDomain: "pushpad.local"}
	handler := server.Handler()

	projectResponse := doJSON(t, handler, http.MethodPost, "/api/v1/projects", `{"name":"integration-app","repository_id":123,"repository_full_name":"soham/integration-app","branch":"main","health_path":"/"}`)
	if projectResponse.Code != http.StatusCreated {
		t.Fatalf("create project status = %d, body = %s", projectResponse.Code, projectResponse.Body.String())
	}
	var project store.Project
	decodeBody(t, projectResponse.Body.Bytes(), &project)

	deploymentResponse := doJSON(t, handler, http.MethodPost, "/api/v1/projects/"+project.ID+"/deployments", `{"commit_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","source_event_id":"integration-1"}`)
	if deploymentResponse.Code != http.StatusCreated {
		t.Fatalf("create deployment status = %d, body = %s", deploymentResponse.Code, deploymentResponse.Body.String())
	}
	var deployment store.Deployment
	decodeBody(t, deploymentResponse.Body.Bytes(), &deployment)

	checkout := &fakeCheckout{}
	runtime := &fakeRuntime{}
	health := &fakeHealth{}
	service := worker.New(repo, checkout, runtime, health)
	service.Lease = time.Minute
	processed, err := service.RunOnce(ctx)
	if err != nil || !processed {
		t.Fatalf("worker RunOnce = (%v, %v)", processed, err)
	}
	if checkout.calls != 1 || runtime.builds != 1 || runtime.starts != 1 || health.checks != 1 {
		t.Fatalf("unexpected execution counts: checkout=%d build=%d start=%d health=%d", checkout.calls, runtime.builds, runtime.starts, health.checks)
	}

	stored, err := repo.GetDeployment(ctx, "local-user", deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "promoted" || stored.ContainerID == nil || *stored.ContainerID != "fake-container" {
		t.Fatalf("unexpected promoted deployment: %+v", stored)
	}
	logs, err := repo.Logs(ctx, deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || !strings.Contains(logs[0].Message, "build started") || !strings.Contains(logs[0].Message, "build complete") {
		t.Fatalf("unexpected deployment logs: %+v", logs)
	}

	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, httptest.NewRequest(http.MethodGet, "/api/v1/deployments/"+deployment.ID, nil))
	if getResponse.Code != http.StatusOK || !strings.Contains(getResponse.Body.String(), `"status":"promoted"`) {
		t.Fatalf("deployment API response = %d %s", getResponse.Code, getResponse.Body.String())
	}

	streamResponse := httptest.NewRecorder()
	handler.ServeHTTP(streamResponse, httptest.NewRequest(http.MethodGet, "/api/v1/deployments/"+deployment.ID+"/logs/stream", nil))
	streamBody := streamResponse.Body.String()
	if streamResponse.Code != http.StatusOK || !strings.Contains(streamBody, "event: log") || !strings.Contains(streamBody, "event: deployment") {
		t.Fatalf("unexpected SSE response: %d %s", streamResponse.Code, streamBody)
	}
}

func TestQueuedDeploymentCancellationStopsWorker(t *testing.T) {
	repo := store.New()
	server := &httpapi.Server{Store: repo, OwnerID: "local-user", BaseDomain: "pushpad.local"}
	project, err := repo.CreateProject(context.Background(), "local-user", "pushpad.local", "cancel-integration", 321, "soham/cancel-integration", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	deployment, err := repo.CreateDeployment(context.Background(), "local-user", project.ID, strings.Repeat("b", 40), "integration-cancel-1")
	if err != nil {
		t.Fatal(err)
	}
	response := doJSON(t, server.Handler(), http.MethodPost, "/api/v1/deployments/"+deployment.ID+"/cancel", `{}`)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"status":"cancelled"`) {
		t.Fatalf("cancel response = %d %s", response.Code, response.Body.String())
	}
	runtime := &fakeRuntime{}
	processed, err := worker.New(repo, &fakeCheckout{}, runtime, &fakeHealth{}).RunOnce(context.Background())
	if err != nil || processed || runtime.starts != 0 {
		t.Fatalf("cancelled deployment was processed: processed=%v err=%v starts=%d", processed, err, runtime.starts)
	}
}

func doJSON(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func decodeBody(t *testing.T, body []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(body, target); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, body)
	}
}
