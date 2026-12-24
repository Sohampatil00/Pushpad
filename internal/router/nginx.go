package router

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var domainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$`)

type Executor func(context.Context, string, ...string) ([]byte, error)

type Nginx struct {
	ConfigDir    string
	MainConfig   string
	UpstreamHost string
	Exec         Executor
}

func NewNginx(configDir, mainConfig string) *Nginx {
	return &Nginx{ConfigDir: configDir, MainConfig: mainConfig, UpstreamHost: "127.0.0.1", Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}}
}

func (n *Nginx) Generate(domain string, hostPort int) (string, error) {
	if !domainPattern.MatchString(domain) || strings.Contains(domain, "..") {
		return "", fmt.Errorf("invalid routing domain")
	}
	if hostPort < 1 || hostPort > 65535 {
		return "", fmt.Errorf("invalid routing port")
	}
	upstream := strings.NewReplacer(".", "_", "-", "_").Replace(domain)
	host := n.UpstreamHost
	if host == "" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("upstream pushpad_%s {\n  server %s:%d;\n}\n\nserver {\n  listen 80;\n  server_name %s;\n\n  location / {\n    proxy_set_header Host $host;\n    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n    proxy_set_header X-Forwarded-Proto $scheme;\n    proxy_pass http://pushpad_%s;\n  }\n}\n", upstream, host, hostPort, domain, upstream), nil
}

func (n *Nginx) Promote(ctx context.Context, domain string, hostPort int) error {
	contents, err := n.Generate(domain, hostPort)
	if err != nil {
		return err
	}
	if n.ConfigDir == "" || n.MainConfig == "" {
		return fmt.Errorf("nginx config directory and main config are required")
	}
	if err := os.MkdirAll(n.ConfigDir, 0750); err != nil {
		return fmt.Errorf("create nginx config directory: %w", err)
	}
	temporary, err := os.CreateTemp(n.ConfigDir, "pushpad-*.conf")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.WriteString(contents); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	finalPath := filepath.Join(n.ConfigDir, domain+".conf")
	if output, err := n.Exec(ctx, "nginx", "-t", "-c", n.MainConfig); err != nil {
		return fmt.Errorf("nginx configuration validation failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if err := os.Rename(temporaryPath, finalPath); err != nil {
		return err
	}
	if output, err := n.Exec(ctx, "nginx", "-s", "reload"); err != nil {
		return fmt.Errorf("nginx reload failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
