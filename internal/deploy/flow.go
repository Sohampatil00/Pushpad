package deploy

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/runner"
	platformruntime "github.com/Sohampatil00/Pushpad/internal/runtime"
	"github.com/Sohampatil00/Pushpad/internal/source"
)

type Source interface {
	Checkout(context.Context, string, string, string) error
}

type Runtime = platformruntime.Runtime

type HealthChecker interface {
	Check(context.Context, int, string, time.Duration) error
}

type Request struct {
	Environment        map[string]string
	Reuse              bool
	RepositoryFullName string
	CommitSHA          string
	WorkspaceBase      string
	ImageRef           string
	ProjectID          string
	DeploymentID       string
	ContainerName      string
	HostPort           int
	ContainerPort      int
	CPU                string
	Memory             string
	PIDsLimit          int
	HealthPath         string
	HealthTimeout      time.Duration
	Phase              func(string) error
}

type Result struct {
	Image       string
	ContainerID string
	Host        string
	Port        int
}

func Execute(ctx context.Context, request Request, checkout Source, runtime Runtime, checker HealthChecker, logs io.Writer) (Result, error) {
	workspacePath := ""
	var cleanup func() error
	requiresCheckout := true
	if sourceIndependent, ok := runtime.(platformruntime.SourceIndependentRuntime); ok {
		requiresCheckout = sourceIndependent.RequiresCheckout()
	}
	if requiresCheckout && !request.Reuse {
		workspace, err := source.NewWorkspace(request.WorkspaceBase)
		if err != nil {
			return Result{}, err
		}
		workspacePath = workspace.Path
		cleanup = workspace.Cleanup
		if err := checkout.Checkout(ctx, request.RepositoryFullName, request.CommitSHA, workspace.Path); err != nil {
			_ = cleanup()
			return Result{}, fmt.Errorf("checkout source: %w", err)
		}
		// Git credentials and repository metadata must never enter the build context.
		if err := os.RemoveAll(filepath.Join(workspace.Path, ".git")); err != nil {
			_ = cleanup()
			return Result{}, err
		}
	}
	if cleanup != nil {
		defer cleanup()
	}
	if !request.Reuse {
		if err := runtime.BuildWithLogs(ctx, runner.BuildOptions{Workspace: workspacePath, ImageRef: request.ImageRef, ProjectID: request.ProjectID, DeploymentID: request.DeploymentID, RepositoryFullName: request.RepositoryFullName, CommitSHA: request.CommitSHA}, logs); err != nil {
			return Result{}, fmt.Errorf("build image: %w", err)
		}
	}
	if docker, ok := runtime.(*runner.Docker); ok {
		id, e := docker.ImageID(ctx, request.ImageRef)
		if e != nil {
			return Result{}, e
		}
		if docker.ScanImages {
			fmt.Fprintln(logs, "Checking immutable image for critical vulnerabilities")
			if err := docker.Scan(ctx, id); err != nil {
				fmt.Fprintln(logs, "Image blocked: critical vulnerabilities found or scanner unavailable")
				return Result{}, err
			}
			fmt.Fprintln(logs, "Image scan passed")
		}
		request.ImageRef = id
	}
	if request.Phase != nil {
		if err := request.Phase("starting"); err != nil {
			return Result{}, err
		}
	}
	options := runner.RunOptions{Environment: request.Environment, ImageRef: request.ImageRef, ContainerName: request.ContainerName, ProjectID: request.ProjectID, DeploymentID: request.DeploymentID, HostPort: request.HostPort, ContainerPort: request.ContainerPort, CPU: request.CPU, Memory: request.Memory, PIDsLimit: request.PIDsLimit, HealthPath: request.HealthPath}
	containerID, _, err := runtime.Start(ctx, options)
	if err != nil {
		return Result{ContainerID: containerID}, fmt.Errorf("start candidate: %w", err)
	}
	result := Result{Image: request.ImageRef, ContainerID: containerID, Port: request.HostPort}
	if endpoint, ok := runtime.(platformruntime.EndpointRuntime); ok {
		result.Host, result.Port, err = endpoint.Endpoint(ctx, options, containerID)
		if err != nil {
			return result, fmt.Errorf("resolve candidate endpoint: %w", err)
		}
	}
	if request.Phase != nil {
		if err := request.Phase("health_checking"); err != nil {
			return result, err
		}
	}
	if hostChecker, ok := checker.(interface {
		CheckHost(context.Context, string, int, string, time.Duration) error
	}); ok && result.Host != "" {
		err = hostChecker.CheckHost(ctx, result.Host, result.Port, request.HealthPath, request.HealthTimeout)
	} else {
		err = checker.Check(ctx, result.Port, request.HealthPath, request.HealthTimeout)
	}
	if err != nil {
		return result, fmt.Errorf("candidate health check: %w", err)
	}
	if request.Phase != nil {
		if err := request.Phase("healthy"); err != nil {
			return result, err
		}
	}
	return result, nil
}
