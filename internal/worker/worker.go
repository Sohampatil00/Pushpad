package worker

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/deploy"
	"github.com/Sohampatil00/Pushpad/internal/health"
	"github.com/Sohampatil00/Pushpad/internal/kubernetes"
	"github.com/Sohampatil00/Pushpad/internal/runner"
	platformruntime "github.com/Sohampatil00/Pushpad/internal/runtime"
	"github.com/Sohampatil00/Pushpad/internal/security"
	"github.com/Sohampatil00/Pushpad/internal/source"
	"github.com/Sohampatil00/Pushpad/internal/store"
)

type Service struct {
	Store         store.Repository
	Checkout      deploy.Source
	Runtime       platformruntime.Runtime
	Health        deploy.HealthChecker
	WorkspaceBase string
	Lease         time.Duration
	Router        Router
	ImagePrefix   string
	MaxAttempts   int
	locks         sync.Mutex
	projectLocks  map[string]bool
}

type Router interface {
	Promote(context.Context, string, int) error
}

type DeploymentRouter interface {
	PromoteDeployment(context.Context, string, string) error
}

func New(storeInstance store.Repository, checkout deploy.Source, runtime deploy.Runtime, health deploy.HealthChecker) *Service {
	return &Service{Store: storeInstance, Checkout: checkout, Runtime: runtime, Health: health, Lease: 15 * time.Minute, MaxAttempts: 3, projectLocks: make(map[string]bool)}
}

func (s *Service) RunOnce(ctx context.Context) (bool, error) {
	lease := s.Lease
	if lease <= 0 {
		lease = 15 * time.Minute
	}
	job, ok := s.Store.ClaimNextJob(ctx, lease)
	if !ok {
		return false, nil
	}
	deployment, err := s.Store.GetDeploymentByID(ctx, job.DeploymentID)
	if err != nil {
		_ = s.Store.CompleteJob(ctx, job.ID, true, "deployment not found")
		return true, err
	}
	project, err := s.Store.GetProjectByID(ctx, deployment.ProjectID)
	if err != nil {
		_ = s.Store.CompleteJob(ctx, job.ID, true, "project not found")
		return true, err
	}
	if !s.acquireProject(project.ID) {
		_ = s.Store.RetryJob(ctx, job.ID, "project deployment already in progress", 5*time.Second)
		return true, nil
	}
	defer s.releaseProject(project.ID)
	if deployment.Status != "queued" {
		if err := s.Store.UpdateDeploymentStatus(ctx, deployment.ID, "queued", "", ""); err != nil {
			_ = s.Store.CompleteJob(ctx, job.ID, true, "deployment could not be recovered")
			return true, err
		}
	}
	if err := s.Store.UpdateDeploymentStatus(ctx, deployment.ID, "building", "", ""); err != nil {
		_ = s.Store.CompleteJob(ctx, job.ID, true, "invalid deployment state")
		return true, err
	}

	var phaseErr error
	phase := func(status string) {
		if phaseErr != nil {
			return
		}
		phaseErr = s.Store.UpdateDeploymentStatus(ctx, deployment.ID, status, "", "")
	}
	imageRef := fmt.Sprintf("pushpad/%s:%s", project.Slug, deployment.ID)
	if s.ImagePrefix != "" {
		imageRef = s.ImagePrefix + "/" + strings.TrimPrefix(imageRef, "pushpad/")
	}
	runOptions := runner.RunOptions{ImageRef: imageRef, ContainerName: "pushpad-" + deployment.ID, ProjectID: project.ID, DeploymentID: deployment.ID, HostPort: 49152, ContainerPort: 8080, CPU: "1", Memory: "512m", PIDsLimit: 128, HealthPath: project.HealthPath}
	result, runErr := deploy.Execute(ctx, deploy.Request{
		RepositoryFullName: project.RepositoryFullName,
		CommitSHA:          deployment.CommitSHA,
		WorkspaceBase:      s.WorkspaceBase,
		ImageRef:           imageRef,
		ProjectID:          project.ID,
		DeploymentID:       deployment.ID,
		ContainerName:      runOptions.ContainerName,
		HostPort:           49152,
		ContainerPort:      8080,
		CPU:                "1",
		Memory:             "512m",
		PIDsLimit:          128,
		HealthPath:         project.HealthPath,
		HealthTimeout:      60 * time.Second,
		Phase:              phase,
	}, s.Checkout, s.Runtime, s.Health, security.RedactingWriter{Destination: s.Store.LogWriter(deployment.ID)})
	if phaseErr != nil {
		runErr = phaseErr
	}
	if runErr != nil {
		if cleanup, ok := s.Runtime.(platformruntime.CleanupRuntime); ok {
			_ = cleanup.Cleanup(ctx, runOptions, result.ContainerID)
		}
		if s.retryable(runErr) && job.Attempts < s.maxAttempts() {
			delay := time.Duration(job.Attempts*job.Attempts) * 5 * time.Second
			_ = s.Store.AppendLog(ctx, deployment.ID, "system", fmt.Sprintf("transient failure; retrying in %s", delay))
			_ = s.Store.UpdateDeploymentStatus(ctx, deployment.ID, "queued", "", "")
			_ = s.Store.RetryJob(ctx, job.ID, runErr.Error(), delay)
			return true, nil
		}
		_ = s.Store.AppendLog(ctx, deployment.ID, "system", "deployment execution failed")
		_ = s.Store.UpdateDeploymentStatus(ctx, deployment.ID, "failed", "DEPLOYMENT_EXECUTION_FAILED", "The deployment execution failed")
		_ = s.Store.CompleteJob(ctx, job.ID, true, "deployment execution failed")
		return true, nil
	}
	if err := s.Store.SetContainerID(ctx, deployment.ID, result.ContainerID); err != nil {
		_ = s.Store.CompleteJob(ctx, job.ID, true, "container ID could not be stored")
		return true, err
	}
	if s.Router != nil {
		var routeErr error
		if deploymentRouter, ok := s.Router.(DeploymentRouter); ok {
			routeErr = deploymentRouter.PromoteDeployment(ctx, project.Domain, deployment.ID)
		} else {
			routeErr = s.Router.Promote(ctx, project.Domain, 49152)
		}
		if routeErr != nil {
			if cleanup, ok := s.Runtime.(platformruntime.CleanupRuntime); ok {
				_ = cleanup.Cleanup(ctx, runOptions, result.ContainerID)
			}
			_ = s.Store.AppendLog(ctx, deployment.ID, "system", "reverse proxy promotion failed")
			_ = s.Store.UpdateDeploymentStatus(ctx, deployment.ID, "failed", "ROUTER_PROMOTION_FAILED", "The deployment could not be routed")
			_ = s.Store.CompleteJob(ctx, job.ID, true, "router promotion failed")
			return true, nil
		}
	}
	if err := s.Store.UpdateDeploymentStatus(ctx, deployment.ID, "promoted", "", ""); err != nil {
		_ = s.Store.CompleteJob(ctx, job.ID, true, "promotion failed")
		return true, err
	}
	if err := s.Store.CompleteJob(ctx, job.ID, false, ""); err != nil {
		return true, err
	}
	return true, nil
}

func (s *Service) acquireProject(projectID string) bool {
	s.locks.Lock()
	defer s.locks.Unlock()
	if s.projectLocks == nil {
		s.projectLocks = make(map[string]bool)
	}
	if s.projectLocks[projectID] {
		return false
	}
	s.projectLocks[projectID] = true
	return true
}

func (s *Service) releaseProject(projectID string) {
	s.locks.Lock()
	defer s.locks.Unlock()
	delete(s.projectLocks, projectID)
}

func (s *Service) maxAttempts() int {
	if s.MaxAttempts < 1 {
		return 3
	}
	return s.MaxAttempts
}

func (s *Service) retryable(err error) bool {
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"timeout", "timed out", "temporarily", "connection reset", "connection refused", "unavailable", "lease"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

func DefaultService(storeInstance store.Repository) *Service {
	return New(storeInstance, source.NewGit(), runner.NewDocker(), healthChecker{})
}

func DockerService(storeInstance store.Repository, githubToken string) *Service {
	return New(storeInstance, source.NewGitWithToken(githubToken), runner.NewDocker(), healthChecker{})
}

func KubernetesService(storeInstance store.Repository, namespace, imagePrefix, githubSecretName, registrySecretName string) *Service {
	runtime := kubernetes.New()
	runtime.Namespace = namespace
	runtime.GitHubSecretName = githubSecretName
	runtime.RegistrySecretName = registrySecretName
	service := New(storeInstance, source.NewGit(), runtime, noopHealthChecker{})
	service.ImagePrefix = strings.TrimSuffix(imagePrefix, "/")
	service.Router = kubernetes.NewIngressRouter(namespace)
	return service
}

type healthChecker struct{}

func (healthChecker) Check(ctx context.Context, port int, path string, timeout time.Duration) error {
	return (&health.Checker{}).Check(ctx, port, path, timeout)
}

type noopHealthChecker struct{}

func (noopHealthChecker) Check(context.Context, int, string, time.Duration) error { return nil }
