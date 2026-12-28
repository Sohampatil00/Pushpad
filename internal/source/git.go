package source

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"regexp"
)

var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

type Git struct {
	Exec  func(context.Context, string, ...string) ([]byte, error)
	Token string
}

func NewGit() *Git {
	return &Git{Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}}
}

func NewGitWithToken(token string) *Git {
	g := NewGit()
	g.Token = token
	if token != "" {
		g.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.https://github.com/.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)))
			return cmd.CombinedOutput()
		}
	}
	return g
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
	cloneArgs := []string{"clone", "--filter=blob:none", "--no-checkout", "--depth=1"}
	cloneArgs = append(cloneArgs, url, destination)
	if _, err := g.Exec(ctx, "git", cloneArgs...); err != nil {
		return fmt.Errorf("git clone failed: %w", err)
	}
	fetchArgs := []string{"-C", destination}
	fetchArgs = append(fetchArgs, "fetch", "--depth=1", "origin", commitSHA)
	if _, err := g.Exec(ctx, "git", fetchArgs...); err != nil {
		return fmt.Errorf("git fetch failed: %w", err)
	}
	if output, err := g.Exec(ctx, "git", "-C", destination, "checkout", "--detach", commitSHA); err != nil {
		return fmt.Errorf("git checkout failed: %w: %s", err, output)
	}
	return nil
}
