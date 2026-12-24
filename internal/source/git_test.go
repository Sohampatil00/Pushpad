package source

import (
	"context"
	"strings"
	"testing"
)

func TestCheckoutUsesFixedGitHubURLAndCommit(t *testing.T) {
	var commands []string
	git := &Git{Exec: func(_ context.Context, name string, args ...string) ([]byte, error) {
		commands = append(commands, name+" "+strings.Join(args, " "))
		return nil, nil
	}}
	if err := git.Checkout(context.Background(), "soham/demo-app", strings.Repeat("a", 40), "/tmp/workspace"); err != nil {
		t.Fatal(err)
	}
	if len(commands) != 3 {
		t.Fatalf("expected three git commands, got %d", len(commands))
	}
	if !strings.Contains(commands[0], "https://github.com/soham/demo-app.git") {
		t.Fatalf("unexpected clone command: %s", commands[0])
	}
	if !strings.Contains(commands[2], "checkout --detach "+strings.Repeat("a", 40)) {
		t.Fatalf("unexpected checkout command: %s", commands[2])
	}
}

func TestCheckoutRejectsUnsafeRepository(t *testing.T) {
	git := NewGit()
	if err := git.Checkout(context.Background(), "https://evil.example/a", strings.Repeat("a", 40), "/tmp/workspace"); err == nil {
		t.Fatal("expected repository validation error")
	}
}
