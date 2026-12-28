package monitor

import (
	"context"
	"errors"
	"testing"
	"time"

	"strings"

	"github.com/Sohampatil00/Pushpad/internal/store"
)

func TestDockerInspectorParsesStats(t *testing.T) {
	inspector := &DockerInspector{Exec: func(context.Context, string, ...string) ([]byte, error) {
		return []byte(`{"CPUPerc":"12.50%","MemUsage":"32MiB / 512MiB"}`), nil
	}}
	sample, err := inspector.Stats(context.Background(), "container-1")
	if err != nil {
		t.Fatal(err)
	}
	if sample.CPUPercent != 12.5 || sample.MemoryBytes != 32*1024*1024 || sample.MemoryLimitBytes != 512*1024*1024 {
		t.Fatalf("unexpected sample: %+v", sample)
	}
}

func TestParseBytes(t *testing.T) {
	value, err := parseBytes("1.5MiB")
	if err != nil || value != 1572864 {
		t.Fatalf("unexpected parsed bytes: %d %v", value, err)
	}
}

func TestKubernetesInspectorReadsReadinessAndUsage(t *testing.T) {
	inspector := &KubernetesInspector{Namespace: "pushpad", Exec: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] == "get" {
			return []byte(`{"status":{"availableReplicas":1},"spec":{"template":{"spec":{"containers":[{"resources":{"limits":{"cpu":"1","memory":"512Mi"}}}]}}}}`), nil
		}
		return []byte("pod-1 125m 32Mi\n"), nil
	}}
	sample, err := inspector.Stats(context.Background(), "pushpad-test")
	if err != nil || sample.CPUPercent != 12.5 || sample.MemoryBytes != 32*1024*1024 || sample.MemoryLimitBytes != 512*1024*1024 {
		t.Fatalf("sample: %+v %v", sample, err)
	}
}

type monitorInspector struct{}

func (monitorInspector) Stats(context.Context, string) (Sample, error) {
	return Sample{CPUPercent: 1, MemoryBytes: 2, MemoryLimitBytes: 3}, nil
}

type failingHealth struct{}

func (failingHealth) Check(context.Context, int, string, time.Duration) error {
	return errors.New("unhealthy")
}

func promoteForMonitor(t *testing.T, s *store.Store, owner, projectID, sha, event string) store.Deployment {
	t.Helper()
	deployment, err := s.CreateDeployment(context.Background(), owner, projectID, sha, event)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"building", "starting", "health_checking", "healthy", "promoted"} {
		if err := s.UpdateDeploymentStatus(context.Background(), deployment.ID, status, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetContainerID(context.Background(), deployment.ID, "container-"+deployment.ID); err != nil {
		t.Fatal(err)
	}
	return deployment
}

func TestAutomaticRollbackAfterThreshold(t *testing.T) {
	s := store.New()
	project, err := s.CreateProject(context.Background(), "user-1", "pushpad.local", "demo-app", 1, "soham/demo-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	previous := promoteForMonitor(t, s, "user-1", project.ID, strings.Repeat("a", 40), "delivery-1")
	current := promoteForMonitor(t, s, "user-1", project.ID, strings.Repeat("b", 40), "delivery-2")
	service := &Service{Store: s, Inspector: monitorInspector{}, Health: failingHealth{}, OwnerID: "user-1", HealthPort: 49152, HealthTimeout: time.Millisecond, AutoRollbackEnabled: true, UnhealthyThreshold: 2}
	if _, err := service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListDeployments(context.Background(), "user-1", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("expected rollback deployment, got %d", len(list))
	}
	if list[0].CommitSHA != previous.CommitSHA {
		t.Fatalf("rollback did not target previous deployment: %+v", list[0])
	}
	if current.ID == list[0].ID {
		t.Fatal("current deployment was reused instead of rollback deployment")
	}
}
