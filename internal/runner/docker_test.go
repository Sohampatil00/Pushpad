package runner

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func TestBuildWithLogsStreamsOutput(t *testing.T) {
	var logs bytes.Buffer
	docker := &Docker{Stream: func(_ context.Context, writer io.Writer, _ string, _ ...string) error {
		_, _ = writer.Write([]byte("Step 1/1\n"))
		return nil
	}}
	if err := docker.BuildWithLogs(context.Background(), BuildOptions{Workspace: "/tmp/workspace", ImageRef: "pushpad/demo:deployment-1", ProjectID: "project-1", DeploymentID: "deployment-1"}, &logs); err != nil {
		t.Fatal(err)
	}
	if logs.String() != "Step 1/1\n" {
		t.Fatalf("unexpected log output: %q", logs.String())
	}
}

func TestBuildUsesArgumentArrayAndLabels(t *testing.T) {
	var command string
	docker := &Docker{Exec: func(_ context.Context, name string, args ...string) ([]byte, error) {
		command = name + " " + strings.Join(args, " ")
		return []byte("ok"), nil
	}}
	if _, err := docker.Build(context.Background(), BuildOptions{Workspace: "/tmp/workspace", ImageRef: "pushpad/demo:deployment-1", ProjectID: "project-1", DeploymentID: "deployment-1"}); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"docker build", "--file /tmp/workspace/Dockerfile", "--tag pushpad/demo:deployment-1", "io.pushpad.project_id=project-1", "io.pushpad.deployment_id=deployment-1"} {
		if !strings.Contains(command, expected) {
			t.Errorf("command %q does not contain %q", command, expected)
		}
	}
}

func TestStartAppliesResourceLimits(t *testing.T) {
	var command string
	docker := &Docker{Exec: func(_ context.Context, name string, args ...string) ([]byte, error) {
		command = name + " " + strings.Join(args, " ")
		return []byte("container-id\n"), nil
	}}
	if _, _, err := docker.Start(context.Background(), RunOptions{ImageRef: "pushpad/demo:deployment-1", ContainerName: "pushpad-deployment-1", ProjectID: "project-1", DeploymentID: "deployment-1", HostPort: 49152, ContainerPort: 8080, CPU: "1", Memory: "512m", PIDsLimit: 128}); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"--detach", "--cpus 1", "--memory 512m", "--pids-limit 128", "--cap-drop ALL", "no-new-privileges:true"} {
		if !strings.Contains(command, expected) {
			t.Errorf("command %q does not contain %q", command, expected)
		}
	}
}

func TestDockerEndpointAndNetwork(t *testing.T) {
	d := &Docker{Exec: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		return []byte("127.0.0.1:32768\n"), nil
	}}
	options := RunOptions{ContainerName: "pushpad-test", ContainerPort: 8080}
	host, port, err := d.Endpoint(context.Background(), options, "abc")
	if err != nil || host != "127.0.0.1" || port != 32768 {
		t.Fatalf("endpoint %s:%d %v", host, port, err)
	}
	d.Network = "pushpad-apps"
	host, port, err = d.Endpoint(context.Background(), options, "abc")
	if err != nil || host != "pushpad-test" || port != 8080 {
		t.Fatalf("network endpoint %s:%d %v", host, port, err)
	}
}
