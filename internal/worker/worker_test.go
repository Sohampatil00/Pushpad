package worker

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/runner"
	"github.com/Sohampatil00/Pushpad/internal/store"
)

type fakeCheckout struct{}

func (fakeCheckout) Checkout(context.Context, string, string, string) error { return nil }

type fakeRuntime struct{ buildErr error }

func (r *fakeRuntime) BuildWithLogs(_ context.Context, _ runner.BuildOptions, logs io.Writer) error {
	_, _ = io.WriteString(logs, "build output")
	return r.buildErr
}

func TestRunOnceRetriesTransientFailure(t *testing.T) {
	s := store.New()
	deployment := createQueuedDeployment(t, s)
	service := New(s, fakeCheckout{}, &fakeRuntime{buildErr: errors.New("connection refused")}, fakeHealth{})
	service.MaxAttempts = 3
	processed, err := service.RunOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	result, err := s.GetDeploymentByID(context.Background(), deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "queued" {
		t.Fatalf("expected queued retry, got %s", result.Status)
	}
}
func (*fakeRuntime) Start(context.Context, runner.RunOptions) (string, []byte, error) {
	return "container-1", nil, nil
}

type fakeHealth struct{}

func (fakeHealth) Check(context.Context, int, string, time.Duration) error { return nil }

func createQueuedDeployment(t *testing.T, s *store.Store) store.Deployment {
	t.Helper()
	project, err := s.CreateProject(context.Background(), "local-user", "pushpad.local", "demo-app", 1, "soham/demo-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	deployment, err := s.CreateDeployment(context.Background(), "local-user", project.ID, strings.Repeat("a", 40), "delivery-1")
	if err != nil {
		t.Fatal(err)
	}
	return deployment
}

func TestRunOncePromotesSuccessfulDeployment(t *testing.T) {
	s := store.New()
	deployment := createQueuedDeployment(t, s)
	service := New(s, fakeCheckout{}, &fakeRuntime{}, fakeHealth{})
	service.Lease = time.Minute
	processed, err := service.RunOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	result, err := s.GetDeploymentByID(context.Background(), deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "promoted" || result.ContainerID == nil {
		t.Fatalf("unexpected deployment: %+v", result)
	}
	logs, err := s.Logs(context.Background(), deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].Message != "build output" {
		t.Fatalf("unexpected logs: %+v", logs)
	}
}

func TestRunOnceMarksFailedBuild(t *testing.T) {
	s := store.New()
	deployment := createQueuedDeployment(t, s)
	service := New(s, fakeCheckout{}, &fakeRuntime{buildErr: errors.New("docker build failed")}, fakeHealth{})
	processed, err := service.RunOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	result, err := s.GetDeploymentByID(context.Background(), deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "failed" || result.FailureCode == nil {
		t.Fatalf("unexpected failed deployment: %+v", result)
	}
}
