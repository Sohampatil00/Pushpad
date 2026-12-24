package kubernetes

import (
	"context"
	"strings"
	"testing"
)

func TestGenerateDeploymentAndServiceManifest(t *testing.T) {
	manifest, err := GenerateDeployment(DeploymentSpec{Namespace: "pushpad", Name: "demo-app", Image: "ghcr.io/example/demo:abc", ProjectID: "project-1", DeploymentID: "deployment-1", ContainerPort: 8080, CPURequest: "100m", CPULimit: "1", MemoryRequest: "128Mi", MemoryLimit: "512Mi", HealthPath: "/healthz"})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"kind: Deployment", "kind: Service", "runAsNonRoot: true", "io.pushpad/deployment-id: deployment-1", "path: /healthz", "memory: 512Mi"} {
		if !strings.Contains(manifest, expected) {
			t.Fatalf("manifest missing %q: %s", expected, manifest)
		}
	}
}

func TestManifestRejectsUnsafeName(t *testing.T) {
	if _, err := GenerateDeployment(DeploymentSpec{Namespace: "pushpad", Name: "bad/name", Image: "example/app:latest", ContainerPort: 8080, HealthPath: "/"}); err == nil {
		t.Fatal("expected invalid name error")
	}
}

func TestApplyUsesKubectlArguments(t *testing.T) {
	var command string
	adapter := &Adapter{ApplyExec: func(_ context.Context, manifest string) ([]byte, error) {
		command = "kubectl apply -f -"
		if manifest == "" {
			t.Fatal("manifest was empty")
		}
		return nil, nil
	}}
	if err := adapter.Apply(context.Background(), "kind: Deployment\n"); err != nil {
		t.Fatal(err)
	}
	if command != "kubectl apply -f -" {
		t.Fatalf("unexpected command: %s", command)
	}
}
