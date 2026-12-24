package deploy

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/runner"
	"github.com/Sohampatil00/Pushpad/internal/source"
)

type Source interface {
	Checkout(context.Context, string, string, string) error
}

type Runtime interface {
	BuildWithLogs(context.Context, runner.BuildOptions, io.Writer) error
	Start(context.Context, runner.RunOptions) (string, []byte, error)
}

type HealthChecker interface {
	Check(context.Context, int, string, time.Duration) error
}

type Request struct {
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
	Phase              func(string)
}

type Result struct {
	ContainerID string
}

func Execute(ctx context.Context, request Request, checkout Source, runtime Runtime, checker HealthChecker, logs io.Writer) (Result, error) {
	workspace, err := source.NewWorkspace(request.WorkspaceBase)
	if err != nil {
		return Result{}, err
	}
	defer workspace.Cleanup()
	if err := checkout.Checkout(ctx, request.RepositoryFullName, request.CommitSHA, workspace.Path); err != nil {
		return Result{}, fmt.Errorf("checkout source: %w", err)
	}
	if err := runtime.BuildWithLogs(ctx, runner.BuildOptions{Workspace: workspace.Path, ImageRef: request.ImageRef, ProjectID: request.ProjectID, DeploymentID: request.DeploymentID}, logs); err != nil {
		return Result{}, fmt.Errorf("build image: %w", err)
	}
	if request.Phase != nil {
		request.Phase("starting")
	}
	containerID, _, err := runtime.Start(ctx, runner.RunOptions{ImageRef: request.ImageRef, ContainerName: request.ContainerName, ProjectID: request.ProjectID, DeploymentID: request.DeploymentID, HostPort: request.HostPort, ContainerPort: request.ContainerPort, CPU: request.CPU, Memory: request.Memory, PIDsLimit: request.PIDsLimit})
	if err != nil {
		return Result{}, fmt.Errorf("start candidate: %w", err)
	}
	if request.Phase != nil {
		request.Phase("health_checking")
	}
	if err := checker.Check(ctx, request.HostPort, request.HealthPath, request.HealthTimeout); err != nil {
		return Result{ContainerID: containerID}, fmt.Errorf("candidate health check: %w", err)
	}
	if request.Phase != nil {
		request.Phase("healthy")
	}
	return Result{ContainerID: containerID}, nil
}
