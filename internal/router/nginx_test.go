package router

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateNginxConfig(t *testing.T) {
	config, err := NewNginx("", "").Generate("demo-app.pushpad.local", 49152)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"server_name demo-app.pushpad.local", "server 127.0.0.1:49152", "proxy_pass http://pushpad_demo_app"} {
		if !strings.Contains(config, expected) {
			t.Fatalf("config missing %q: %s", expected, config)
		}
	}
}

func TestFailedPromotionRestoresPreviousRoute(t *testing.T) {
	dir := t.TempDir()
	n := NewNginx(dir, "/etc/nginx/nginx.conf")
	domain := "demo.pushpad.local"
	n.Exec = func(context.Context, string, ...string) ([]byte, error) { return nil, nil }
	if err := n.PromoteEndpoint(context.Background(), domain, "old-container", 8080); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, domain+".conf")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	n.Exec = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), "new-container:8080") {
			t.Fatalf("candidate not installed for validation: %s %v", data, err)
		}
		return nil, errors.New("invalid config")
	}
	if err := n.PromoteEndpoint(context.Background(), domain, "new-container", 8080); err == nil {
		t.Fatal("expected validation failure")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("old route not restored: %s %v", after, err)
	}
}

func TestGenerateRejectsUnsafeDomain(t *testing.T) {
	if _, err := NewNginx("", "").Generate("demo;proxy.pushpad.local", 49152); err == nil {
		t.Fatal("expected domain validation error")
	}
}

func TestPromoteValidatesAndReloads(t *testing.T) {
	directory := t.TempDir()
	var commands []string
	nginx := NewNginx(directory, "/etc/nginx/nginx.conf")
	nginx.Exec = func(_ context.Context, name string, args ...string) ([]byte, error) {
		commands = append(commands, name+" "+strings.Join(args, " "))
		return nil, nil
	}
	if err := nginx.Promote(context.Background(), "demo-app.pushpad.local", 49152); err != nil {
		t.Fatal(err)
	}
	if len(commands) != 2 || !strings.Contains(commands[0], "nginx -t") || !strings.Contains(commands[1], "nginx -s reload") {
		t.Fatalf("unexpected commands: %v", commands)
	}
}
