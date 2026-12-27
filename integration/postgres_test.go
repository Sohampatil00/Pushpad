//go:build integration

package integration

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/store"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresPersistence(t *testing.T) {
	docker := requireDocker(t)
	containerID := runDocker(t, docker, "run", "--rm", "-d", "-e", "POSTGRES_DB=pushpad", "-e", "POSTGRES_USER=pushpad", "-e", "POSTGRES_PASSWORD=pushpad", "-p", "127.0.0.1::5432", "postgres:16-alpine")
	t.Cleanup(func() { _, _ = exec.Command(docker, "rm", "-f", containerID).CombinedOutput() })
	port := waitForPostgresPort(t, docker, containerID)
	databaseURL := fmt.Sprintf("postgres://pushpad:pushpad@127.0.0.1:%d/pushpad?sslmode=disable", port)

	repo := openMigratedPostgres(t, databaseURL)
	project, err := repo.CreateProject(context.Background(), "00000000-0000-0000-0000-000000000001", "pushpad.local", "postgres-integration", 777, "soham/postgres-integration", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	deployment, err := repo.CreateDeployment(context.Background(), project.OwnerID, project.ID, strings.Repeat("c", 40), "postgres-integration-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.AppendLog(context.Background(), deployment.ID, "system", "persisted before restart"); err != nil {
		t.Fatal(err)
	}
	_ = repo.Close()

	reopened := openMigratedPostgres(t, databaseURL)
	defer reopened.Close()
	loadedProject, err := reopened.GetProject(context.Background(), project.OwnerID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	loadedDeployment, err := reopened.GetDeployment(context.Background(), project.OwnerID, deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := reopened.Logs(context.Background(), deployment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loadedProject.ID != project.ID || loadedDeployment.ID != deployment.ID || len(logs) != 1 {
		t.Fatalf("persistence mismatch: project=%+v deployment=%+v logs=%+v", loadedProject, loadedDeployment, logs)
	}
}

func openMigratedPostgres(t *testing.T, databaseURL string) *store.PostgresStore {
	t.Helper()
	repo, err := store.OpenPostgres("pgx", databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	for index := 1; index <= 5; index++ {
		migration := filepath.Join("..", "migrations", fmt.Sprintf("%03d_%s.sql", index, []string{"initial_schema", "backfill_webhook_secrets", "runtime_metrics", "auth_sessions", "job_reliability"}[index-1]))
		if err := repo.Migrate(context.Background(), migration); err != nil {
			repo.Close()
			t.Fatalf("migration %s: %v", migration, err)
		}
	}
	return repo
}

func requireDocker(t *testing.T) string {
	t.Helper()
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("Docker CLI is not installed; run the tagged integration tests on a Docker-enabled host")
	}
	if output, err := exec.Command(docker, "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("Docker daemon is unavailable: %v (%s)", err, strings.TrimSpace(string(output)))
	}
	return docker
}

func runDocker(t *testing.T, docker string, args ...string) string {
	t.Helper()
	output, err := exec.Command(docker, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output))
}

func waitForPostgresPort(t *testing.T, docker, containerID string) int {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		output, err := exec.Command(docker, "port", containerID, "5432/tcp").CombinedOutput()
		if err == nil {
			line := strings.TrimSpace(strings.Split(string(output), "\n")[0])
			_, portText, splitErr := net.SplitHostPort(line)
			if splitErr == nil {
				port, parseErr := strconv.Atoi(portText)
				if parseErr == nil {
					return port
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for PostgreSQL container port")
	return 0
}
