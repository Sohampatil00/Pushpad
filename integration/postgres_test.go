//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/auth"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"github.com/Sohampatil00/Pushpad/internal/worker"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresPersistence(t *testing.T) {
	docker := requireDocker(t)
	containerID := runDocker(t, docker, "run", "--rm", "-d", "-e", "POSTGRES_DB=pushpad", "-e", "POSTGRES_USER=pushpad", "-e", "POSTGRES_PASSWORD=pushpad", "-p", "127.0.0.1::5432", "postgres:16-alpine")
	t.Cleanup(func() { _, _ = exec.Command(docker, "rm", "-f", containerID).CombinedOutput() })
	port := publishedPort(t, docker, containerID, "5432/tcp")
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
	if loadedProject.OwnerID != project.OwnerID {
		t.Fatal("project owner was not restored")
	}
	if _, err := reopened.CreateDeployment(context.Background(), project.OwnerID, project.ID, deployment.CommitSHA, deployment.SourceEventID); !errors.Is(err, store.ErrDuplicateEvent) {
		t.Fatalf("duplicate event: %v", err)
	}
	service := worker.New(reopened, &fakeCheckout{}, &fakeRuntime{}, &fakeHealth{})
	if ok, err := service.RunOnce(context.Background()); !ok || err != nil {
		t.Fatalf("Postgres worker: %v %v", ok, err)
	}
	second, err := reopened.CreateDeployment(context.Background(), project.OwnerID, project.ID, strings.Repeat("d", 40), "postgres-integration-2")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := service.RunOnce(context.Background()); !ok || err != nil {
		t.Fatalf("Postgres worker: %v %v", ok, err)
	}
	active, err := reopened.GetProjectByID(context.Background(), project.ID)
	if err != nil || active.ActiveDeploymentID == nil || *active.ActiveDeploymentID != second.ID {
		t.Fatalf("active deployment: %+v %v", active, err)
	}
	old, err := reopened.GetDeploymentByID(context.Background(), deployment.ID)
	if err != nil || old.Status != "superseded" {
		t.Fatalf("old deployment: %+v %v", old, err)
	}
	ctx := context.Background()
	oldKey, newKey := strings.Repeat("x", 32), strings.Repeat("y", 32)
	active.Environment, err = auth.NewWithEncryptionKey(nil, reopened, oldKey).SealEnvironment(active.ID, map[string]string{"APP_MODE": "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.SaveSettings(ctx, active); err != nil {
		t.Fatal(err)
	}
	if err := auth.NewWithEncryptionKeys(nil, reopened, newKey, oldKey).RotateStoredKeys(ctx, reopened.DB); err != nil {
		t.Fatal(err)
	}
	saved, err := reopened.GetProjectByID(ctx, active.ID)
	if err != nil {
		t.Fatal(err)
	}
	env, err := auth.NewWithEncryptionKey(nil, reopened, newKey).OpenEnvironment(saved.ID, saved.Environment)
	if err != nil || env["APP_MODE"] != "test" {
		t.Fatal("rotation failed", err)
	}
	if err := reopened.SaveRuntimeLogs(ctx, second.ID, "running"); err != nil {
		t.Fatal(err)
	}
	if logs, err := reopened.RuntimeLogs(ctx, second.ID); err != nil || logs != "running" {
		t.Fatal(err)
	}
	// Exercise the actual backup script and recover into an empty sibling DB.
	runDocker(t, docker, "cp", "../deploy/backup.sh", containerID+":/backup.sh")
	runDocker(t, docker, "exec", containerID, "mkdir", "/backups")
	runDocker(t, docker, "exec", "-e", "PGHOST=127.0.0.1", "-e", "PGPASSWORD=pushpad", "-e", "BACKUP_ONCE=true", containerID, "sh", "/backup.sh")
	runDocker(t, docker, "exec", containerID, "createdb", "-U", "pushpad", "restored")
	runDocker(t, docker, "exec", containerID, "sh", "-ec", "pg_restore --exit-on-error --single-transaction -U pushpad -d restored /backups/*.dump")
	restored := openMigratedPostgres(t, strings.Replace(databaseURL, "/pushpad?", "/restored?", 1))
	defer restored.Close()
	recovered, err := restored.GetProject(ctx, project.OwnerID, project.ID)
	if err != nil || recovered.ActiveDeploymentID == nil || *recovered.ActiveDeploymentID != second.ID {
		t.Fatalf("restore active deployment: %v", err)
	}
	recoveredEnv, err := auth.NewWithEncryptionKey(nil, restored, newKey).OpenEnvironment(project.ID, recovered.Environment)
	if err != nil || recoveredEnv["APP_MODE"] != "test" {
		t.Fatal("restored environment could not be decrypted")
	}
	if logs, err := restored.RuntimeLogs(ctx, second.ID); err != nil || logs != "running" {
		t.Fatal("restored logs mismatch", err)
	}
	var auditCount int
	if err := reopened.DB.QueryRow("SELECT count(*) FROM audit_events WHERE project_id=$1", project.ID).Scan(&auditCount); err != nil || auditCount == 0 {
		t.Fatalf("audit events: %d %v", auditCount, err)
	}
}

func openMigratedPostgres(t *testing.T, databaseURL string) *store.PostgresStore {
	t.Helper()
	repo, err := store.OpenPostgres("pgx", databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err = repo.Ping(ctx)
		cancel()
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			repo.Close()
			t.Fatalf("PostgreSQL readiness: %v", err)
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err := store.MigrateAll(context.Background(), repo, filepath.Join("..", "migrations")); err != nil {
		repo.Close()
		t.Fatal(err)
	}
	return repo
}

func requireDocker(t *testing.T) string {
	t.Helper()
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal("Docker CLI required for the integration suite. Use make test for Docker-free checks.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, docker, "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Fatalf("Docker is required. Run docker info in a terminal with engine access, then make integration-test. %v (%s)", err, strings.TrimSpace(string(output)))
	}
	return docker
}

func runDocker(t *testing.T, docker string, args ...string) string {
	t.Helper()
	// Image pull progress and warnings go to stderr. Only stdout contains the ID.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	output, err := exec.CommandContext(ctx, docker, args...).Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			output = exit.Stderr
		}
		t.Fatalf("docker %s: %v (%s)", args[0], err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output))
}

func publishedPort(t *testing.T, docker, containerID, target string) int {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		output, err := exec.Command(docker, "port", containerID, target).Output()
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
	t.Fatalf("timed out waiting for %s port %s", containerID, target)
	return 0
}
