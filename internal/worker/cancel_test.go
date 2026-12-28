package worker

import (
	"context"
	"github.com/Sohampatil00/Pushpad/internal/runner"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"io"
	"testing"
	"time"
)

type blockedBuild struct {
	fakeRuntime
	ready chan struct{}
}

func (b *blockedBuild) BuildWithLogs(ctx context.Context, _ runner.BuildOptions, _ io.Writer) error {
	close(b.ready)
	<-ctx.Done()
	return ctx.Err()
}
func TestCancelRunning(t *testing.T) {
	repo := store.New()
	d := createQueuedDeployment(t, repo)
	b := &blockedBuild{ready: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := New(repo, fakeCheckout{}, b, fakeHealth{}).RunOnce(ctx); done <- err }()
	select {
	case <-b.ready:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := repo.CancelDeployment(ctx, "other", d.ID); err != store.ErrNotFound {
		t.Fatal(err)
	}
	if _, err := repo.CancelDeployment(ctx, "local-user", d.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || ctx.Err() != nil {
		t.Fatal(err, ctx.Err())
	}
	got, _ := repo.GetDeploymentByID(ctx, d.ID)
	if got.Status != "cancelled" {
		t.Fatal(got.Status)
	}
}
