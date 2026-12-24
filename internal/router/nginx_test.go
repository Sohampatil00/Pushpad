package router

import (
	"context"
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
