//go:build integration

package integration

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/health"
	"github.com/Sohampatil00/Pushpad/internal/runner"
)

func TestDockerRunner(t *testing.T) {
	_ = requireDocker(t)
	repoRoot, err := filepath.Abs(filepath.Join(".."))
	if err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(repoRoot, "examples", "demo-app")
	if _, err := os.Stat(filepath.Join(workspace, "Dockerfile")); err != nil {
		t.Fatal(err)
	}

	docker := runner.NewDocker()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	imageRef := "pushpad/integration-demo:latest"
	options := runner.RunOptions{ImageRef: imageRef, ContainerName: "pushpad-integration-demo", ProjectID: "integration", DeploymentID: "integration", HostPort: 49153, ContainerPort: 8080, CPU: "1", Memory: "256m", PIDsLimit: 128, HealthPath: "/"}
	defer docker.Cleanup(context.Background(), options, "pushpad-integration-demo")

	var logs bytes.Buffer
	if err := docker.BuildWithLogs(ctx, runner.BuildOptions{Workspace: workspace, ImageRef: imageRef, ProjectID: "integration", DeploymentID: "integration"}, &logs); err != nil {
		t.Fatalf("docker build failed: %v\n%s", err, logs.String())
	}
	containerID, output, err := docker.Start(ctx, options)
	if err != nil {
		t.Fatalf("docker start failed: %v\n%s", err, output)
	}
	if strings.TrimSpace(containerID) == "" {
		t.Fatal("docker start returned an empty container ID")
	}
	if err := (&health.Checker{Interval: 250 * time.Millisecond}).Check(ctx, options.HostPort, options.HealthPath, 30*time.Second); err != nil {
		t.Fatal(err)
	}
}
