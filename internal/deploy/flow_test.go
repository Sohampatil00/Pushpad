package deploy

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/runner"
)

type fakeSource struct{ checkedOut string }

func (f *fakeSource) Checkout(_ context.Context, _, _, destination string) error {
	f.checkedOut = destination
	return os.WriteFile(filepath.Join(destination, "Dockerfile"), []byte("FROM scratch\n"), 0600)
}

type fakeRuntime struct {
	built   bool
	started bool
}

func (f *fakeRuntime) BuildWithLogs(_ context.Context, _ runner.BuildOptions, logs io.Writer) error {
	f.built = true
	_, _ = io.WriteString(logs, "build complete\n")
	return nil
}
func (f *fakeRuntime) Start(_ context.Context, _ runner.RunOptions) (string, []byte, error) {
	f.started = true
	return "container-1", nil, nil
}

type fakeHealth struct{ checked bool }

func (f *fakeHealth) Check(_ context.Context, _ int, _ string, _ time.Duration) error {
	f.checked = true
	return nil
}

func TestExecuteDeploymentFlow(t *testing.T) {
	base := t.TempDir()
	source := &fakeSource{}
	runtime := &fakeRuntime{}
	health := &fakeHealth{}
	var logs bytes.Buffer
	result, err := Execute(context.Background(), Request{RepositoryFullName: "soham/demo-app", CommitSHA: strings.Repeat("a", 40), WorkspaceBase: base, ImageRef: "pushpad/demo:deployment-1", ProjectID: "project-1", DeploymentID: "deployment-1", ContainerName: "pushpad-deployment-1", HostPort: 49152, ContainerPort: 8080, CPU: "1", Memory: "512m", PIDsLimit: 128, HealthPath: "/", HealthTimeout: time.Second}, source, runtime, health, &logs)
	if err != nil {
		t.Fatal(err)
	}
	if result.ContainerID != "container-1" || !runtime.built || !runtime.started || !health.checked {
		t.Fatalf("deployment flow incomplete: %+v", result)
	}
	if logs.String() != "build complete\n" {
		t.Fatalf("unexpected logs: %q", logs.String())
	}
	if source.checkedOut == "" {
		t.Fatal("source was not checked out")
	}
	if _, err := os.Stat(source.checkedOut); !os.IsNotExist(err) {
		t.Fatal("workspace was not cleaned up")
	}
}
