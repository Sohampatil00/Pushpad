package worker

import (
	"context"
	"fmt"
	"github.com/Sohampatil00/Pushpad/internal/auth"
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
	Vault              *auth.Service
	Store              store.Repository
	Checkout           deploy.Source
	Runtime            platformruntime.Runtime
	Health             deploy.HealthChecker
	WorkspaceBase      string
	Lease              time.Duration
	Router             Router
	ImagePrefix        string
	MaxAttempts        int
	ExecutionTimeout   time.Duration
	HealthTimeout      time.Duration
	CPU                string
	Memory             string
	CheckoutForProject func(context.Context, store.Project) (deploy.Source, error)
	locks              sync.Mutex
	projectLocks       map[string]bool
}

type Router interface {
	Promote(context.Context, string, int) error
}

type DeploymentRouter interface {
	PromoteDeployment(context.Context, string, string) error
}
type EndpointRouter interface {
	PromoteEndpoint(context.Context, string, string, int) error
}

func New(storeInstance store.Repository, checkout deploy.Source, runtime deploy.Runtime, health deploy.HealthChecker) *Service {
	return &Service{Store: storeInstance, Checkout: checkout, Runtime: runtime, Health: health, Lease: 20 * time.Minute, MaxAttempts: 3, ExecutionTimeout: 15 * time.Minute, HealthTimeout: 60 * time.Second, CPU: "1", Memory: "512m", projectLocks: make(map[string]bool)}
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
	switch deployment.Status {
	case "promoted", "superseded", "rolled_back":
		return true, s.Store.CompleteJob(ctx, job.ID, false, "")
	case "cancelled", "failed":
		return true, s.Store.CompleteJob(ctx, job.ID, true, deployment.Status)
	}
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

	phase := func(status string) error {
		return s.Store.UpdateDeploymentStatus(ctx, deployment.ID, status, "", "")
	}
	imageRef := fmt.Sprintf("pushpad/%s:%s", project.Slug, deployment.ID)
	if s.ImagePrefix != "" {
		imageRef = s.ImagePrefix + "/" + strings.TrimPrefix(imageRef, "pushpad/")
	}
	runOptions := runner.RunOptions{ImageRef: imageRef, ContainerName: "pushpad-" + deployment.ID, ProjectID: project.ID, DeploymentID: deployment.ID, HostPort: 49152, ContainerPort: 8080, CPU: s.CPU, Memory: s.Memory, PIDsLimit: 128, HealthPath: project.HealthPath}
	if _, ok := s.Runtime.(platformruntime.EndpointRuntime); ok {
		runOptions.HostPort = 0
	}
	if job.Attempts > 1 {
		if cleanup, ok := s.Runtime.(platformruntime.CleanupRuntime); ok {
			_ = cleanup.Cleanup(ctx, runOptions, "")
		}
	}
	checkout := s.Checkout
	env, runErr := s.Vault.OpenEnvironment(project.ID, project.Environment)
	reuse := false
	if _, ok := s.Runtime.(*runner.Docker); ok && strings.HasPrefix(deployment.SourceEventID, "rollback-") && len(deployment.SourceEventID) >= 45 {
		target, e := s.Store.GetDeployment(ctx, project.OwnerID, deployment.SourceEventID[9:45])
		if e == nil && target.ProjectID == project.ID && target.CommitSHA == deployment.CommitSHA && (target.Status == "superseded" || target.Status == "promoted") && target.ImageRef != nil && strings.HasPrefix(*target.ImageRef, "sha256:") {
			imageRef = *target.ImageRef
			reuse = true
			runOptions.ImageRef = ""
		}
	}
	if runErr == nil && !reuse && s.CheckoutForProject != nil {
		checkout, runErr = s.CheckoutForProject(ctx, project)
	}
	var result deploy.Result
	if runErr == nil {
		runCtx, cancel := context.WithTimeout(ctx, s.ExecutionTimeout)
		go func() {
			ticker := time.NewTicker(300 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-ticker.C:
					current, e := s.Store.GetDeploymentByID(runCtx, deployment.ID)
					if e == nil && current.Status == "cancelled" {
						cancel()
						return
					}
				}
			}
		}()
		result, runErr = deploy.Execute(runCtx, deploy.Request{Environment: env, Reuse: reuse,
			RepositoryFullName: project.RepositoryFullName,
			CommitSHA:          deployment.CommitSHA,
			WorkspaceBase:      s.WorkspaceBase,
			ImageRef:           imageRef,
			ProjectID:          project.ID,
			DeploymentID:       deployment.ID,
			ContainerName:      runOptions.ContainerName,
			HostPort:           runOptions.HostPort,
			ContainerPort:      8080,
			CPU:                runOptions.CPU,
			Memory:             runOptions.Memory,
			PIDsLimit:          128,
			HealthPath:         project.HealthPath,
			HealthTimeout:      s.HealthTimeout,
			Phase:              phase,
		}, checkout, s.Runtime, s.Health, security.RedactingWriter{Destination: s.Store.LogWriter(deployment.ID)})
		cancel()
	}
	if runErr != nil {
		// Report a bounded, redacted stage error without storing raw command output.
		_, _ = (security.RedactingWriter{Destination: s.Store.LogWriter(deployment.ID)}).Write([]byte(runErr.Error()))
		if cleanup, ok := s.Runtime.(platformruntime.CleanupRuntime); ok {
			_ = cleanup.Cleanup(ctx, runOptions, result.ContainerID)
		}
		if current, e := s.Store.GetDeploymentByID(ctx, deployment.ID); e == nil && current.Status == "cancelled" {
			_ = s.Store.AppendLog(ctx, deployment.ID, "system", "Deployment cancelled by owner")
			return true, nil
		}
		if s.retryable(runErr) && job.Attempts < s.maxAttempts() {
			delay := time.Duration(job.Attempts*job.Attempts) * 5 * time.Second
			_ = s.Store.AppendLog(ctx, deployment.ID, "system", fmt.Sprintf("transient failure; retrying in %s", delay))
			_ = s.Store.UpdateDeploymentStatus(ctx, deployment.ID, "queued", "", "")
			_ = s.Store.RetryJob(ctx, job.ID, "transient deployment failure", delay)
			return true, nil
		}
		_ = s.Store.AppendLog(ctx, deployment.ID, "system", "deployment execution failed")
		_ = s.Store.UpdateDeploymentStatus(ctx, deployment.ID, "failed", "DEPLOYMENT_EXECUTION_FAILED", "Deployment failed; inspect the build logs")
		_ = s.Store.CompleteJob(ctx, job.ID, true, "deployment execution failed")
		return true, nil
	}
	if err := s.Store.SetContainerID(ctx, deployment.ID, result.ContainerID); err != nil {
		return true, err
	}
	if err := s.Store.SetDeploymentEndpoint(ctx, deployment.ID, result.Host, result.Port, result.Image, project.Environment); err != nil {
		return true, err
	}
	if s.Router != nil {
		var routeErr error
		if endpointRouter, ok := s.Router.(EndpointRouter); ok && result.Host != "" {
			routeErr = endpointRouter.PromoteEndpoint(ctx, project.Domain, result.Host, result.Port)
		} else if deploymentRouter, ok := s.Router.(DeploymentRouter); ok {
			routeErr = deploymentRouter.PromoteDeployment(ctx, project.Domain, deployment.ID)
		} else {
			routeErr = s.Router.Promote(ctx, project.Domain, result.Port)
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
		// External routing and database state cannot share a transaction. Restore the
		// last recorded route when possible and leave the lease recoverable.
		if project.ActiveDeploymentID != nil && s.Router != nil {
			if old, readErr := s.Store.GetDeploymentByID(ctx, *project.ActiveDeploymentID); readErr == nil {
				if router, ok := s.Router.(EndpointRouter); ok && old.RuntimeHost != "" && old.RuntimePort > 0 {
					_ = router.PromoteEndpoint(ctx, project.Domain, old.RuntimeHost, old.RuntimePort)
				} else if router, ok := s.Router.(DeploymentRouter); ok {
					_ = router.PromoteDeployment(ctx, project.Domain, old.ID)
				}
			}
		}
		return true, err
	}
	if err := s.Store.CompleteJob(ctx, job.ID, false, ""); err != nil {
		return true, err
	}
	if project.ActiveDeploymentID != nil && *project.ActiveDeploymentID != deployment.ID {
		previous, err := s.Store.GetDeploymentByID(ctx, *project.ActiveDeploymentID)
		if err == nil && previous.Status == "superseded" && previous.ContainerID != nil {
			if cleanup, ok := s.Runtime.(platformruntime.CleanupRuntime); ok {
				old := runner.RunOptions{ProjectID: project.ID, DeploymentID: previous.ID, ContainerName: "pushpad-" + previous.ID}
				// Keep successful images for immutable rollback.
				_ = cleanup.Cleanup(ctx, old, *previous.ContainerID)
			}
		}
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
	return New(storeInstance, source.NewGit(), runner.NewDocker(), &health.Checker{})
}

func DockerService(storeInstance store.Repository, githubToken string) *Service {
	return New(storeInstance, source.NewGitWithToken(githubToken), runner.NewDocker(), &health.Checker{})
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
