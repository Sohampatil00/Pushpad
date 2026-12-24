package store

import (
	"context"
	"testing"
	"time"
)

func TestClaimNextJobUsesLeaseAndCompletes(t *testing.T) {
	s := New()
	project, err := s.CreateProject(context.Background(), "user-1", "pushpad.local", "demo-app", 1, "soham/demo-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateDeployment(context.Background(), "user-1", project.ID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "delivery-1"); err != nil {
		t.Fatal(err)
	}
	job, ok := s.ClaimNextJob(context.Background(), time.Minute)
	if !ok || job.Status != "leased" || job.Attempts != 1 {
		t.Fatalf("unexpected claimed job: %+v", job)
	}
	if _, ok := s.ClaimNextJob(context.Background(), time.Minute); ok {
		t.Fatal("leased job was claimed twice")
	}
	if err := s.CompleteJob(context.Background(), job.ID, false, ""); err != nil {
		t.Fatal(err)
	}
}

func TestRollbackCreatesQueuedDeploymentForSuccessfulCommit(t *testing.T) {
	s := New()
	project, err := s.CreateProject(context.Background(), "user-1", "pushpad.local", "demo-app", 1, "soham/demo-app", "main", "/")
	if err != nil {
		t.Fatal(err)
	}
	original, err := s.CreateDeployment(context.Background(), "user-1", project.ID, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "delivery-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, next := range []string{"building", "starting", "health_checking", "healthy", "promoted"} {
		if err := s.UpdateDeploymentStatus(context.Background(), original.ID, next, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	rollback, err := s.RequestRollback(context.Background(), "user-1", original.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rollback.Status != "queued" || rollback.CommitSHA != original.CommitSHA {
		t.Fatalf("unexpected rollback: %+v", rollback)
	}
	list, err := s.ListDeployments(context.Background(), "user-1", project.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("unexpected deployment list: %v %+v", err, list)
	}
}
