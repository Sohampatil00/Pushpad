package worker

import (
	"context"
	"fmt"
	"github.com/Sohampatil00/Pushpad/internal/runner"
	platform "github.com/Sohampatil00/Pushpad/internal/runtime"
	"time"
)

func (s *Service) Maintain(ctx context.Context) error {
	projects, err := s.Store.ListAllProjects(ctx)
	if err != nil {
		return err
	}
	for _, p := range projects {
		if p.Deleting {
			if s.Router != nil {
				r, ok := s.Router.(interface {
					Remove(context.Context, string) error
				})
				if !ok {
					return fmt.Errorf("router cannot remove project")
				}
				if err := r.Remove(ctx, p.Domain); err != nil {
					return err
				}
			}
			jobs, err := s.Store.ListDeployments(ctx, p.OwnerID, p.ID)
			if err != nil {
				return err
			}
			if cleaner, ok := s.Runtime.(platform.CleanupRuntime); ok {
				// Remove containers before images that might be shared by rollback candidates.
				for _, d := range jobs {
					if _, ok := s.Runtime.(*runner.Docker); ok {
						if err := cleaner.Cleanup(ctx, runner.RunOptions{ProjectID: p.ID, DeploymentID: d.ID, ContainerName: "pushpad-" + d.ID}, ""); err != nil {
							return err
						}
					}
				}
				for _, d := range jobs {
					opt := runner.RunOptions{ProjectID: p.ID, DeploymentID: d.ID, ContainerName: "pushpad-" + d.ID, ImageRef: "pushpad/" + p.Slug + ":" + d.ID}
					if err := cleaner.Cleanup(ctx, opt, ""); err != nil {
						return err
					}
				}
			}
			if err := s.Store.FinishDelete(ctx, p.ID); err != nil {
				return err
			}
			continue
		}
		if docker, ok := s.Runtime.(*runner.Docker); ok {
			history, e := s.Store.ListDeployments(ctx, p.OwnerID, p.ID)
			if e != nil {
				return e
			}
			for _, old := range history {
				if old.Status != "cancelled" && old.Status != "failed" && old.Status != "superseded" {
					continue
				}
				if old.FinishedAt == nil || time.Since(*old.FinishedAt) < time.Minute {
					continue
				}
				opt := runner.RunOptions{ProjectID: p.ID, DeploymentID: old.ID, ContainerName: "pushpad-" + old.ID}
				if old.Status != "superseded" {
					opt.ImageRef = "pushpad/" + p.Slug + ":" + old.ID
				}
				if e = docker.Cleanup(ctx, opt, ""); e != nil {
					return e
				}
			}
		}
		if p.ActiveDeploymentID == nil || s.Router == nil {
			continue
		}
		d, err := s.Store.GetDeployment(ctx, p.OwnerID, *p.ActiveDeploymentID)
		if err != nil {
			return err
		}
		if r, ok := s.Router.(EndpointRouter); ok && d.RuntimeHost != "" {
			err = r.PromoteEndpoint(ctx, p.Domain, d.RuntimeHost, d.RuntimePort)
		} else if r, ok := s.Router.(DeploymentRouter); ok {
			err = r.PromoteDeployment(ctx, p.Domain, d.ID)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
