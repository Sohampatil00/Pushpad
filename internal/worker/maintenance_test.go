package worker

import (
	"context"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"testing"
)

func TestDeleteAfterCancellation(t *testing.T) {
	ctx := context.Background()
	repo := store.New()
	d := createQueuedDeployment(t, repo)
	p, _ := repo.GetProjectByID(ctx, d.ProjectID)
	p.Deleting = true
	if err := repo.SaveSettings(ctx, p); err != store.ErrConflict {
		t.Fatal(err)
	}
	if _, err := repo.CancelDeployment(ctx, p.OwnerID, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveSettings(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := New(repo, nil, &fakeRuntime{}, fakeHealth{}).Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetProjectByID(ctx, p.ID); err != store.ErrNotFound {
		t.Fatal(err)
	}
	if _, err := repo.GetDeploymentByID(ctx, d.ID); err != store.ErrNotFound {
		t.Fatal(err)
	}
}
