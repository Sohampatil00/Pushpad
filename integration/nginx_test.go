//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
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
	runDocker(t, cli, "run", "--rm", "-d", "--name", proxy, "--network", network, "-p", "127.0.0.1::80",
		"-v", mainConfig+":/etc/nginx/nginx.conf:ro", "-v", configDir+":/etc/nginx/conf.d:ro", "nginx:1.27-alpine")
	t.Cleanup(func() { _, _ = exec.Command(cli, "rm", "-f", proxy).CombinedOutput() })
	docker := runner.NewDocker()
	docker.Network = network
	nginx := router.NewNginx(configDir, "/etc/nginx/nginx.conf")
	nginx.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, cli, append([]string{"exec", proxy, name}, args...)...).CombinedOutput()
	}
	const domain = "integration.pushpad.local"
	proxyURL := fmt.Sprintf("http://127.0.0.1:%d/", publishedPort(t, cli, proxy, "80/tcp"))
	client := &http.Client{Timeout: 3 * time.Second}
	fetch := func(host, header string) (string, error) {
		if header == "" {
			output, err := exec.CommandContext(ctx, cli, "exec", proxy, "wget", "-T", "3", "-qO-", "http://"+host+"/").CombinedOutput()
			return strings.TrimSpace(string(output)), err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, proxyURL, nil)
		if err != nil {
			return "", err
		}
		req.Host = header
		req.Close = true
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		want := http.StatusOK
		if header != domain {
			want = http.StatusNotFound
		}
		if resp.StatusCode != want {
			return "", fmt.Errorf("Host %s returned %d, want %d", header, resp.StatusCode, want)
		}
		output, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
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
	if _, err := fetch("127.0.0.1", "wrong.pushpad.local"); err != nil {
		t.Fatal(err)
	}
}
