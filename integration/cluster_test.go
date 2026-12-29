//go:build cluster

package integration

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	k "github.com/Sohampatil00/Pushpad/internal/kubernetes"
)

func TestClusterAdmission(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	check := func(manifest string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "kubectl", "apply", "--dry-run=server", "--validate=strict", "-f", "-")
		cmd.Stdin = strings.NewReader(manifest)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("admission: %v\n%s", err, out)
		}
	}
	const image = "registry.example.com/demo:1"
	check(k.GenerateBuildJob(k.BuildSpec{Namespace: "default", Name: "pushpad-build-1", RepositoryFullName: "example/demo", CommitSHA: strings.Repeat("a", 40), ImageRef: image, GitHubSecretName: "github-source", RegistrySecretName: "registry-auth"}))
	check(k.GenerateDeployment(k.DeploymentSpec{Namespace: "default", Name: "demo-app", Image: image, ProjectID: "project-1", DeploymentID: "deploy-1", ContainerPort: 8080, CPURequest: "100m", CPULimit: "1", MemoryRequest: "128Mi", MemoryLimit: "512Mi", HealthPath: "/healthz", ImagePullSecretName: "registry-auth"}))
	check(k.GenerateIngress(k.IngressSpec{Namespace: "default", Name: "demo-app", Domain: "demo.example.com", ServiceName: "demo-app", ServicePort: 8080, ClassName: "nginx"}))
}
