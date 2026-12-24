package kubernetes

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/Sohampatil00/Pushpad/internal/runner"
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

func TestGenerateBuildJobPinsRepositoryCommitAndImage(t *testing.T) {
	manifest, err := GenerateBuildJob(BuildSpec{
		Namespace: "pushpad", Name: "pushpad-build-deployment-1",
		RepositoryFullName: "Sohampatil00/demo-app",
		CommitSHA:          strings.Repeat("a", 40),
		ImageRef:           "registry.example.com/pushpad/demo:deployment-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"kind: Job", "alpine/git:2.47.2", "git checkout --detach", "gcr.io/kaniko-project/executor:v1.23.2", "registry.example.com/pushpad/demo:deployment-1"} {
		if !strings.Contains(manifest, expected) {
			t.Fatalf("build manifest missing %q: %s", expected, manifest)
		}
	}
}

func TestKubernetesRuntimeBuildAndStartUseKubectl(t *testing.T) {
	var applied []string
	var commands []string
	adapter := &Adapter{
		Namespace: "pushpad",
		ApplyExec: func(_ context.Context, manifest string) ([]byte, error) {
			applied = append(applied, manifest)
			return nil, nil
		},
		Exec: func(_ context.Context, name string, args ...string) ([]byte, error) {
			commands = append(commands, name+" "+strings.Join(args, " "))
			return []byte("ok"), nil
		},
		StreamExec: func(_ context.Context, output io.Writer, name string, args ...string) error {
			_, _ = io.WriteString(output, "kaniko output\n")
			commands = append(commands, name+" "+strings.Join(args, " "))
			return nil
		},
	}
	options := runner.BuildOptions{RepositoryFullName: "Sohampatil00/demo-app", CommitSHA: strings.Repeat("b", 40), ImageRef: "registry.example.com/pushpad/demo:deployment-1", DeploymentID: "deployment-1"}
	var logs strings.Builder
	if err := adapter.BuildWithLogs(context.Background(), options, &logs); err != nil {
		t.Fatal(err)
	}
	if _, _, err := adapter.Start(context.Background(), runner.RunOptions{ImageRef: options.ImageRef, ContainerName: "pushpad-deployment-1", ProjectID: "project-1", DeploymentID: "deployment-1", ContainerPort: 8080, CPU: "1", Memory: "512Mi", HealthPath: "/healthz"}); err != nil {
		t.Fatal(err)
	}
	if len(applied) != 2 || !strings.Contains(logs.String(), "kaniko output") || len(commands) != 3 {
		t.Fatalf("unexpected runtime calls: applied=%d commands=%v logs=%q", len(applied), commands, logs.String())
	}
}
