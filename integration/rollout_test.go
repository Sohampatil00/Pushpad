//go:build rollout

package integration

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	k "github.com/Sohampatil00/Pushpad/internal/kubernetes"
	"github.com/Sohampatil00/Pushpad/internal/runner"
)

func TestKindRollout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	output, err := exec.CommandContext(ctx, "kubectl", "config", "current-context").CombinedOutput()
	if err != nil || strings.TrimSpace(string(output)) != "kind-pushpad-ci" {
		t.Fatal("requires the disposable kind-pushpad-ci context")
	}
	const ns = "pushpad-rollout"
	if out, err := exec.CommandContext(ctx, "kubectl", "create", "namespace", ns).CombinedOutput(); err != nil {
		t.Fatalf("create test namespace: %s %v", out, err)
	}
	defer func() {
		if t.Failed() {
			out, _ := exec.CommandContext(ctx, "kubectl", "get", "events", "-n", ns).CombinedOutput()
			t.Logf("events: %s", out)
		}
		if err := exec.CommandContext(ctx, "kubectl", "delete", "namespace", ns, "--wait=false").Run(); err != nil {
			t.Error(err)
		}
	}()
	a := k.New()
	a.Namespace = ns
	opts := runner.RunOptions{ImageRef: "pushpad-demo:ci", ContainerName: "pushpad-demo", ProjectID: "fixture", DeploymentID: "demo", ContainerPort: 8080, CPU: "100m", Memory: "64Mi", HealthPath: "/", Environment: map[string]string{"PORT": "8080"}}
	id, out, err := a.Start(ctx, opts)
	if err != nil {
		t.Fatalf("rollout failed: %v %s", err, out)
	}
	router := k.NewIngressRouter(ns)
	const domain = "demo.pushpad.test"
	if err := router.PromoteDeployment(ctx, domain, opts.DeploymentID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		body, err := exec.CommandContext(ctx, "kubectl", "get", "--request-timeout=5s", "--raw", "/api/v1/namespaces/"+ns+"/services/http:pushpad-demo:http/proxy/").CombinedOutput()
		if err == nil && strings.TrimSpace(string(body)) == "Hello from a Pushpad deployment" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("service response: %s %v", body, err)
		}
		time.Sleep(time.Second)
	}
	if err := router.Remove(ctx, domain); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx, opts, id); err != nil {
		t.Fatal(err)
	}
}
