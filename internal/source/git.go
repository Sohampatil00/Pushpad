package source

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
)

var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

type Git struct {
	Exec func(context.Context, string, ...string) ([]byte, error)
}

func NewGit() *Git {
	return &Git{Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}}
}

func (g *Git) Checkout(ctx context.Context, repositoryFullName, commitSHA, destination string) error {
	if !repositoryPattern.MatchString(repositoryFullName) {
		return fmt.Errorf("invalid GitHub repository name")
	}
	if !commitPattern.MatchString(commitSHA) {
		return fmt.Errorf("invalid commit SHA")
	}
	if destination == "" {
		return fmt.Errorf("checkout destination is required")
	}
	url := "https://github.com/" + repositoryFullName + ".git"
	if output, err := g.Exec(ctx, "git", "clone", "--filter=blob:none", "--no-checkout", "--depth=1", url, destination); err != nil {
		return fmt.Errorf("git clone failed: %w: %s", err, output)
	}
	if output, err := g.Exec(ctx, "git", "-C", destination, "fetch", "--depth=1", "origin", commitSHA); err != nil {
		return fmt.Errorf("git fetch failed: %w: %s", err, output)
	}
	if output, err := g.Exec(ctx, "git", "-C", destination, "checkout", "--detach", commitSHA); err != nil {
		return fmt.Errorf("git checkout failed: %w: %s", err, output)
	}
	return nil
}
