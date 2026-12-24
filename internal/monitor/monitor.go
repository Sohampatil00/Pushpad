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
	projects, err := s.Store.ListProjects(ctx, s.OwnerID)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, project := range projects {
		deployments, err := s.Store.ListDeployments(ctx, s.OwnerID, project.ID)
		if err != nil {
			return processed, err
		}
		for _, deployment := range deployments {
			if deployment.Status != "promoted" || deployment.ContainerID == nil {
				continue
			}
			sample, err := s.Inspector.Stats(ctx, *deployment.ContainerID)
			if err != nil {
				_ = s.Store.AppendLog(ctx, deployment.ID, "system", "runtime metrics collection failed")
				continue
			}
			healthy := true
			if s.Health != nil {
				if err := s.Health.Check(ctx, s.HealthPort, project.HealthPath, s.HealthTimeout); err != nil {
					healthy = false
					_ = s.Store.AppendLog(ctx, deployment.ID, "system", "health check failed")
				}
			}
			if err := s.Store.AppendMetric(ctx, deployment.ID, store.Metric{CPUPercent: sample.CPUPercent, MemoryBytes: sample.MemoryBytes, MemoryLimitBytes: sample.MemoryLimitBytes, UptimeSeconds: sample.UptimeSeconds, Healthy: healthy, SampledAt: time.Now().UTC()}); err != nil {
				return processed, err
			}
			s.handleHealthResult(ctx, project.ID, deployment.ID, deployments, healthy)
			processed++
		}
	}
	return processed, nil
}

func (s *Service) handleHealthResult(ctx context.Context, projectID, deploymentID string, deployments []store.Deployment, healthy bool) {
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
	if _, err := s.Store.RequestRollback(ctx, s.OwnerID, target.ID); err != nil {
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
	return Sample{CPUPercent: cpu, MemoryBytes: memory, MemoryLimitBytes: limit}, nil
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
