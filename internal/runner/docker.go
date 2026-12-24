package runner

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"regexp"
)

var safeDockerValue = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:@/-]{0,200}$`)

type Executor func(context.Context, string, ...string) ([]byte, error)
type StreamExecutor func(context.Context, io.Writer, string, ...string) error

type Docker struct {
	Exec   Executor
	Stream StreamExecutor
}

type BuildOptions struct {
	Workspace          string
	ImageRef           string
	ProjectID          string
	DeploymentID       string
	RepositoryFullName string
	CommitSHA          string
}

type RunOptions struct {
	ImageRef      string
	ContainerName string
	ProjectID     string
	DeploymentID  string
	HostPort      int
	ContainerPort int
	CPU           string
	Memory        string
	PIDsLimit     int
	HealthPath    string
}

func NewDocker() *Docker {
	return &Docker{Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}}
}

func (d *Docker) Build(ctx context.Context, options BuildOptions) ([]byte, error) {
	if err := validateValue(options.ImageRef, "image reference"); err != nil {
		return nil, err
	}
	if err := validateValue(options.ProjectID, "project ID"); err != nil {
		return nil, err
	}
	if err := validateValue(options.DeploymentID, "deployment ID"); err != nil {
		return nil, err
	}
	args := []string{"build", "--file", options.Workspace + "/Dockerfile", "--tag", options.ImageRef, "--label", "io.pushpad.project_id=" + options.ProjectID, "--label", "io.pushpad.deployment_id=" + options.DeploymentID, options.Workspace}
	return d.Exec(ctx, "docker", args...)
}

func (d *Docker) BuildWithLogs(ctx context.Context, options BuildOptions, logs io.Writer) error {
	if err := validateValue(options.ImageRef, "image reference"); err != nil {
		return err
	}
	if err := validateValue(options.ProjectID, "project ID"); err != nil {
		return err
	}
	if err := validateValue(options.DeploymentID, "deployment ID"); err != nil {
		return err
	}
	args := []string{"build", "--file", options.Workspace + "/Dockerfile", "--tag", options.ImageRef, "--label", "io.pushpad.project_id=" + options.ProjectID, "--label", "io.pushpad.deployment_id=" + options.DeploymentID, options.Workspace}
	if d.Stream != nil {
		return d.Stream(ctx, logs, "docker", args...)
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout = logs
	cmd.Stderr = logs
	return cmd.Run()
}

func (d *Docker) Start(ctx context.Context, options RunOptions) (string, []byte, error) {
	if err := validateValue(options.ImageRef, "image reference"); err != nil {
		return "", nil, err
	}
	if err := validateValue(options.ContainerName, "container name"); err != nil {
		return "", nil, err
	}
	if options.HostPort < 1 || options.HostPort > 65535 || options.ContainerPort < 1 || options.ContainerPort > 65535 {
		return "", nil, fmt.Errorf("invalid port")
	}
	if options.PIDsLimit < 1 {
		return "", nil, fmt.Errorf("invalid PID limit")
	}
	args := []string{"run", "--detach", "--name", options.ContainerName, "--publish", fmt.Sprintf("127.0.0.1:%d:%d", options.HostPort, options.ContainerPort), "--env", fmt.Sprintf("PORT=%d", options.ContainerPort), "--cpus", options.CPU, "--memory", options.Memory, "--pids-limit", fmt.Sprint(options.PIDsLimit), "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--label", "io.pushpad.project_id=" + options.ProjectID, "--label", "io.pushpad.deployment_id=" + options.DeploymentID, options.ImageRef}
	output, err := d.Exec(ctx, "docker", args...)
	return string(output), output, err
}

func (d *Docker) Cleanup(ctx context.Context, options RunOptions, containerID string) error {
	target := containerID
	if target == "" {
		target = options.ContainerName
	}
	if target != "" {
		_, _ = d.Exec(ctx, "docker", "stop", "--time", "5", target)
		_, _ = d.Exec(ctx, "docker", "rm", target)
	}
	if options.ImageRef != "" {
		_, _ = d.Exec(ctx, "docker", "image", "rm", options.ImageRef)
	}
	return nil
}

func validateValue(value, field string) error {
	if value == "" || !safeDockerValue.MatchString(value) {
		return fmt.Errorf("invalid %s", field)
	}
	return nil
}
