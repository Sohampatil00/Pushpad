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
