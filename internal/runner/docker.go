package runner

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var safeDockerValue = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:@/-]{0,200}$`)

type Executor func(context.Context, string, ...string) ([]byte, error)
type StreamExecutor func(context.Context, io.Writer, string, ...string) error

type Docker struct {
	ScanImages bool
	Builder    string
	Exec       Executor
	Stream     StreamExecutor
	Network    string
	Host       string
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
	Environment   map[string]string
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
	if d.Builder != "" {
		if err := validateValue(d.Builder, "builder"); err != nil {
			return err
		}
		args = append([]string{"buildx", "build", "--builder", d.Builder, "--load"}, args[1:]...)
	}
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
	if options.HostPort < 0 || options.HostPort > 65535 || options.ContainerPort < 1 || options.ContainerPort > 65535 {
		return "", nil, fmt.Errorf("invalid port")
	}
	if options.PIDsLimit < 1 {
		return "", nil, fmt.Errorf("invalid PID limit")
	}
	args := []string{"run", "--detach", "--name", options.ContainerName}
	if d.Network != "" {
		if err := validateValue(d.Network, "network"); err != nil {
			return "", nil, err
		}
		args = append(args, "--network", d.Network)
	} else {
		publish := fmt.Sprintf("127.0.0.1:%d:%d", options.HostPort, options.ContainerPort)
		if options.HostPort == 0 {
			publish = fmt.Sprintf("127.0.0.1::%d", options.ContainerPort)
		}
		args = append(args, "--publish", publish)
	}
	if len(options.Environment) > 0 {
		f, e := os.CreateTemp("", "pushpad-env-*")
		if e != nil {
			return "", nil, e
		}
		defer os.Remove(f.Name())
		for key, value := range options.Environment {
			if _, e = fmt.Fprintf(f, "%s=%s\n", key, value); e != nil {
				f.Close()
				return "", nil, e
			}
		}
		if e = f.Close(); e != nil {
			return "", nil, e
		}
		args = append(args, "--env-file", f.Name())
	}
	args = append(args, "--restart", "unless-stopped", "--env", fmt.Sprintf("PORT=%d", options.ContainerPort), "--cpus", options.CPU, "--memory", options.Memory, "--pids-limit", fmt.Sprint(options.PIDsLimit), "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--log-opt", "max-size=10m", "--log-opt", "max-file=3", "--label", "io.pushpad.project_id="+options.ProjectID, "--label", "io.pushpad.deployment_id="+options.DeploymentID, options.ImageRef)
	output, err := d.Exec(ctx, "docker", args...)
	if err != nil {
		return "", output, err
	}
	return strings.TrimSpace(string(output)), output, nil
}

func (d *Docker) Endpoint(ctx context.Context, options RunOptions, id string) (string, int, error) {
	if d.Network != "" {
		return options.ContainerName, options.ContainerPort, nil
	}
	output, err := d.Exec(ctx, "docker", "port", id, fmt.Sprintf("%d/tcp", options.ContainerPort))
	if err != nil {
		return "", 0, err
	}
	_, portText, err := net.SplitHostPort(strings.TrimSpace(strings.SplitN(string(output), "\n", 2)[0]))
	if err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("invalid published port")
	}
	host := d.Host
	if host == "" {
		host = "127.0.0.1"
	}
	return host, port, nil
}

func (d *Docker) Cleanup(ctx context.Context, options RunOptions, containerID string) error {
	target := containerID
	if target == "" {
		target = options.ContainerName
	}
	if target != "" {
		// A named resource is not necessarily owned by this deployment.
		labels, err := d.Exec(ctx, "docker", "inspect", "--format", "{{index .Config.Labels \"io.pushpad.deployment_id\"}}", target)
		if err != nil && !strings.Contains(strings.ToLower(string(labels)), "no such") {
			return err
		}
		if err == nil && (options.DeploymentID == "" || strings.TrimSpace(string(labels)) != options.DeploymentID) {
			return fmt.Errorf("resource ownership mismatch")
		}
		if err == nil {
			if _, err = d.Exec(ctx, "docker", "rm", "-f", target); err != nil {
				return err
			}
		}
	}
	if options.ImageRef != "" {
		labels, err := d.Exec(ctx, "docker", "image", "inspect", "--format", "{{index .Config.Labels \"io.pushpad.deployment_id\"}}", options.ImageRef)
		if err != nil && !strings.Contains(strings.ToLower(string(labels)), "no such") {
			return err
		}
		if err == nil && (options.DeploymentID == "" || strings.TrimSpace(string(labels)) != options.DeploymentID) {
			return fmt.Errorf("resource ownership mismatch")
		}
		if err == nil {
			if _, err = d.Exec(ctx, "docker", "image", "rm", options.ImageRef); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *Docker) ImageID(ctx context.Context, ref string) (string, error) {
	out, err := d.Exec(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", ref)
	id := strings.TrimSpace(string(out))
	if err != nil || !regexp.MustCompile("^sha256:[a-f0-9]{64}$").MatchString(id) {
		return "", fmt.Errorf("immutable image unavailable")
	}
	return id, nil
}
func validateValue(value, field string) error {
	if value == "" || !safeDockerValue.MatchString(value) {
		return fmt.Errorf("invalid %s", field)
	}
	return nil
}

// Scan uses only the local Docker image store. Do not forward scanner output,
// which may contain repository-controlled strings, into deployment logs.
func (d *Docker) Scan(ctx context.Context, id string) error {
	if !regexp.MustCompile("^sha256:[a-f0-9]{64}$").MatchString(id) {
		return fmt.Errorf("scan requires immutable image")
	}
	_, err := d.Exec(ctx, "trivy", "image", "--quiet", "--scanners", "vuln", "--image-src", "docker", "--severity", "CRITICAL", "--exit-code", "1", "--output", os.DevNull, id)
	if err != nil {
		return fmt.Errorf("image scan failed")
	}
	return nil
}
