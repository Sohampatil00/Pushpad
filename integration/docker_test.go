//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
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
	id := fmt.Sprintf("integration-%d", time.Now().UnixNano())
	imageRef := "pushpad/integration-demo:" + id
	options := runner.RunOptions{ImageRef: imageRef, ContainerName: "pushpad-" + id, ProjectID: "integration", DeploymentID: id, HostPort: 0, ContainerPort: 8080, CPU: "1", Memory: "256m", PIDsLimit: 128, HealthPath: "/"}
	defer docker.Cleanup(context.Background(), options, options.ContainerName)

	var logs bytes.Buffer
	if err := docker.BuildWithLogs(ctx, runner.BuildOptions{Workspace: workspace, ImageRef: imageRef, ProjectID: "integration", DeploymentID: id}, &logs); err != nil {
		t.Fatalf("docker build failed: %v\n%s", err, logs.String())
	}
	containerID, output, err := docker.Start(ctx, options)
	if err != nil {
		t.Fatalf("docker start failed: %v\n%s", err, output)
	}
	if strings.TrimSpace(containerID) == "" {
		t.Fatal("docker start returned an empty container ID")
	}
	host, port, err := docker.Endpoint(ctx, options, containerID)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&health.Checker{Interval: 250 * time.Millisecond}).CheckHost(ctx, host, port, options.HealthPath, 30*time.Second); err != nil {
		t.Fatal(err)
	}
}
