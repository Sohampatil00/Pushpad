//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/router"
	"github.com/Sohampatil00/Pushpad/internal/runner"
)

// Builds two independent candidates and verifies real Nginx Host routing.
func TestDockerNginxPromotion(t *testing.T) {
	cli := requireDocker(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	network := "pushpad-it-" + suffix
	runDocker(t, cli, "network", "create", network)
	t.Cleanup(func() { _, _ = exec.Command(cli, "network", "rm", network).CombinedOutput() })
	proxy := "pushpad-it-proxy-" + suffix
	configDir := t.TempDir()
	mainConfig, err := filepath.Abs(filepath.Join("..", "deploy", "nginx", "nginx.conf"))
	if err != nil {
		t.Fatal(err)
	}
	runDocker(t, cli, "run", "--rm", "-d", "--name", proxy, "--network", network,
		"-v", mainConfig+":/etc/nginx/nginx.conf:ro", "-v", configDir+":/etc/nginx/conf.d:ro", "nginx:1.27-alpine")
	t.Cleanup(func() { _, _ = exec.Command(cli, "rm", "-f", proxy).CombinedOutput() })
	docker := runner.NewDocker()
	docker.Network = network
	nginx := router.NewNginx(configDir, "/etc/nginx/nginx.conf")
	nginx.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, cli, append([]string{"exec", proxy, name}, args...)...).CombinedOutput()
	}
	const domain = "integration.pushpad.local"
	fetch := func(host, header string) (string, error) {
		args := []string{"exec", proxy, "wget", "-qO-"}
		if header != "" {
			args = append(args, "--header", "Host: "+header)
		}
		args = append(args, "http://"+host+"/")
		output, err := exec.CommandContext(ctx, cli, args...).CombinedOutput()
		return strings.TrimSpace(string(output)), err
	}
	waitFor := func(host, header, expected string) {
		t.Helper()
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) && ctx.Err() == nil {
			if output, err := fetch(host, header); err == nil && output == expected {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatalf("did not receive %q from %s (Host %s)", expected, host, header)
	}
	for index, version := range []string{"first version", "second version"} {
		id := fmt.Sprintf("it-%s-%d", suffix, index)
		workspace := t.TempDir()
		for _, file := range []string{"Dockerfile", "main.go"} {
			data, err := os.ReadFile(filepath.Join("..", "examples", "demo-app", file))
			if err != nil {
				t.Fatal(err)
			}
			if file == "main.go" {
				data = bytes.ReplaceAll(data, []byte("Hello from a Pushpad deployment"), []byte(version))
			}
			if err := os.WriteFile(filepath.Join(workspace, file), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		options := runner.RunOptions{ImageRef: "pushpad/integration:" + id, ContainerName: "pushpad-" + id, ProjectID: "integration", DeploymentID: id, ContainerPort: 8080, CPU: "1", Memory: "256m", PIDsLimit: 128, HealthPath: "/"}
		t.Cleanup(func() { _ = docker.Cleanup(context.Background(), options, options.ContainerName) })
		var logs bytes.Buffer
		if err := docker.BuildWithLogs(ctx, runner.BuildOptions{Workspace: workspace, ImageRef: options.ImageRef, ProjectID: options.ProjectID, DeploymentID: id}, &logs); err != nil {
			t.Fatalf("build: %v %s", err, logs.String())
		}
		container, output, err := docker.Start(ctx, options)
		if err != nil {
			t.Fatalf("start: %v %s", err, output)
		}
		host, port, err := docker.Endpoint(ctx, options, container)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(host+":8080", "", version)
		if err := nginx.PromoteEndpoint(ctx, domain, host, port); err != nil {
			t.Fatal(err)
		}
		waitFor("127.0.0.1", domain, version)
	}
	if _, err := fetch("127.0.0.1", "wrong.pushpad.local"); err == nil {
		t.Fatal("unknown hostname unexpectedly served an application")
	}
}
