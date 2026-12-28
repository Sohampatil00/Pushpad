package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/store"
)

type Sample struct {
	CPUPercent       float64
	MemoryBytes      int64
	MemoryLimitBytes int64
	UptimeSeconds    int64
}

type Inspector interface {
	Stats(context.Context, string) (Sample, error)
}
type HealthChecker interface {
	Check(context.Context, int, string, time.Duration) error
}

type Service struct {
	Capture             func(context.Context, store.Project, store.Deployment) error
	Store               store.Repository
	Inspector           Inspector
	Health              HealthChecker
	OwnerID             string
	HealthPort          int
	HealthTimeout       time.Duration
	AutoRollbackEnabled bool
	UnhealthyThreshold  int
	mu                  sync.Mutex
	failureCounts       map[string]int
	rollbackRequested   map[string]bool
}

func (s *Service) RunOnce(ctx context.Context) (int, error) {
	s.mu.Lock()
	if s.failureCounts == nil {
		s.failureCounts = make(map[string]int)
	}
	if s.rollbackRequested == nil {
		s.rollbackRequested = make(map[string]bool)
	}
	s.mu.Unlock()
	projects, err := s.Store.ListAllProjects(ctx)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, project := range projects {
		deployments, err := s.Store.ListDeployments(ctx, project.OwnerID, project.ID)
		if err != nil {
			return processed, err
		}
		for _, deployment := range deployments {
			if deployment.Status != "promoted" || deployment.ContainerID == nil {
				continue
			}
			if s.Capture != nil {
				_ = s.Capture(ctx, project, deployment)
			}
			sample, err := s.Inspector.Stats(ctx, *deployment.ContainerID)
			healthy := err == nil
			if err != nil {
				_ = s.Store.AppendLog(ctx, deployment.ID, "system", "runtime metrics collection failed")
			}
			if s.Health != nil && healthy {
				port := deployment.RuntimePort
				if port == 0 {
					port = s.HealthPort
				}
				var err error
				if checker, ok := s.Health.(interface {
					CheckHost(context.Context, string, int, string, time.Duration) error
				}); ok && deployment.RuntimeHost != "" {
					err = checker.CheckHost(ctx, deployment.RuntimeHost, port, project.HealthPath, s.HealthTimeout)
				} else {
					err = s.Health.Check(ctx, port, project.HealthPath, s.HealthTimeout)
				}
				if err != nil {
					healthy = false
					_ = s.Store.AppendLog(ctx, deployment.ID, "system", "health check failed")
				}
			}
			if err := s.Store.AppendMetric(ctx, deployment.ID, store.Metric{CPUPercent: sample.CPUPercent, MemoryBytes: sample.MemoryBytes, MemoryLimitBytes: sample.MemoryLimitBytes, UptimeSeconds: sample.UptimeSeconds, Healthy: healthy, SampledAt: time.Now().UTC()}); err != nil {
				return processed, err
			}
			s.handleHealthResult(ctx, project.OwnerID, project.ID, deployment.ID, deployments, healthy)
			processed++
		}
	}
	return processed, nil
}

func (s *Service) handleHealthResult(ctx context.Context, ownerID, projectID, deploymentID string, deployments []store.Deployment, healthy bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if healthy {
		s.failureCounts[deploymentID] = 0
		return
	}
	if !s.AutoRollbackEnabled || s.rollbackRequested[deploymentID] {
		return
	}
	threshold := s.UnhealthyThreshold
	if threshold <= 0 {
		threshold = 3
	}
	s.failureCounts[deploymentID]++
	if s.failureCounts[deploymentID] < threshold {
		return
	}
	for _, d := range deployments {
		if d.ID == deploymentID && strings.Contains(d.SourceEventID, "-auto-") {
			return
		}
	}
	var target *store.Deployment
	for _, candidate := range deployments {
		if candidate.ProjectID == projectID && candidate.ID != deploymentID && (candidate.Status == "superseded" || candidate.Status == "rolled_back") {
			copy := candidate
			target = &copy
			break
		}
	}
	if target == nil {
		return
	}
	// Do not enqueue rollback while another candidate is already in flight.
	for _, d := range deployments {
		switch d.Status {
		case "queued", "building", "starting", "health_checking", "healthy":
			return
		}
	}
	if _, err := s.Store.CreateDeployment(ctx, ownerID, projectID, target.CommitSHA, "rollback-"+target.ID+"-auto-"+deploymentID); err != nil {
		_ = s.Store.AppendLog(ctx, deploymentID, "system", "automatic rollback could not be queued")
		return
	}
	_ = s.Store.AppendLog(ctx, deploymentID, "system", "automatic rollback queued after repeated health failures")
	s.rollbackRequested[deploymentID] = true
}

type DockerInspector struct {
	Exec func(context.Context, string, ...string) ([]byte, error)
}

func NewDockerInspector() *DockerInspector {
	return &DockerInspector{Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}}
}

func (d *DockerInspector) Stats(ctx context.Context, containerID string) (Sample, error) {
	output, err := d.Exec(ctx, "docker", "stats", "--no-stream", "--format", "{{json .}}", containerID)
	if err != nil {
		return Sample{}, fmt.Errorf("docker stats failed: %w", err)
	}
	var payload struct {
		CPU    string `json:"CPUPerc"`
		Memory string `json:"MemUsage"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(output))), &payload); err != nil {
		return Sample{}, fmt.Errorf("parse docker stats: %w", err)
	}
	cpu, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(payload.CPU), "%"), 64)
	if err != nil {
		return Sample{}, fmt.Errorf("parse CPU percentage: %w", err)
	}
	memory, limit, err := parseMemoryUsage(payload.Memory)
	if err != nil {
		return Sample{}, err
	}
	var uptime int64
	if output, err := d.Exec(ctx, "docker", "inspect", "--format", "{{.State.StartedAt}}", containerID); err == nil {
		if started, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(output))); err == nil && !started.IsZero() {
			uptime = int64(time.Since(started).Seconds())
		}
	}
	return Sample{CPUPercent: cpu, MemoryBytes: memory, MemoryLimitBytes: limit, UptimeSeconds: uptime}, nil
}

func parseMemoryUsage(value string) (int64, int64, error) {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid memory usage: %s", value)
	}
	used, err := parseBytes(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, 0, err
	}
	limit, err := parseBytes(strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, 0, err
	}
	return used, limit, nil
}

func parseBytes(value string) (int64, error) {
	value = strings.TrimSpace(value)
	units := []struct {
		suffix     string
		multiplier float64
	}{{"GiB", 1024 * 1024 * 1024}, {"MiB", 1024 * 1024}, {"KiB", 1024}, {"GB", 1000 * 1000 * 1000}, {"MB", 1000 * 1000}, {"kB", 1000}, {"B", 1}}
	var unit string
	var multiplier float64
	for _, candidate := range units {
		if strings.HasSuffix(value, candidate.suffix) {
			unit, multiplier = candidate.suffix, candidate.multiplier
			break
		}
	}
	if unit == "" {
		return 0, fmt.Errorf("unsupported byte unit: %s", value)
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(value, unit)), 64)
	if err != nil {
		return 0, err
	}
	return int64(number * multiplier), nil
}
