package worker

import (
	"context"
	"github.com/Sohampatil00/Pushpad/internal/runner"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"strings"
	"testing"
)

func TestRollbackReusesDigest(t *testing.T) {
	ctx := context.Background()
	repo := store.New()
	d := createQueuedDeployment(t, repo)
	svc := New(repo, fakeCheckout{}, &fakeRuntime{}, fakeHealth{})
	if _, err := svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	if err := repo.SetDeploymentEndpoint(ctx, d.ID, "old", 8080, digest, nil); err != nil {
		t.Fatal(err)
	}
	rb, err := repo.RequestRollback(ctx, "local-user", d.ID)
	if err != nil {
		t.Fatal(err)
	}
	started := false
	docker := &runner.Docker{Network: "test", Exec: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch args[0] {
		case "image":
			if args[len(args)-1] != digest {
				t.Fatal(args)
			}
			return []byte(digest), nil
		case "run":
			started = args[len(args)-1] == digest
			return []byte("new-container"), nil
		default:
			return nil, nil
		}
	}}
	svc = New(repo, nil, docker, fakeHealth{})
	if _, err := svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := repo.GetDeploymentByID(ctx, rb.ID)
	if !started || got.Status != "promoted" {
		t.Fatal(got.Status)
	}
}
