package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ImageScan                string
	AppEnv                   string
	HTTPAddr                 string
	DatabaseURL              string
	StorageMode              string
	PostgresDriver           string
	BaseDomain               string
	GitHubClientID           string
	GitHubClientSecret       string
	GitHubCallbackURL        string
	GitHubWebhookBaseURL     string
	GitHubSourceToken        string
	EncryptionKey            string
	PreviousEncryptionKey    string
	SecureCookies            bool
	LocalUserID              string
	BuildTimeoutSeconds      int
	MaxDeploymentAttempts    int
	HealthTimeoutSeconds     int
	MaxCPU                   string
	MaxMemoryMB              int
	NginxEnabled             bool
	NginxConfigDir           string
	NginxMainConfig          string
	NginxContainerName       string
	RuntimeHost              string
	DockerNetwork            string
	Runtime                  string
	KubernetesNamespace      string
	KubernetesRegistry       string
	KubernetesGitHubSecret   string
	KubernetesRegistrySecret string
	AutoRollbackEnabled      bool
	UnhealthyThreshold       int
}

func Load() (Config, error) {
	c := Config{
		AppEnv:                   envOr("APP_ENV", "development"),
		ImageScan:                envOr("IMAGE_SCAN", "off"),
		HTTPAddr:                 envOr("HTTP_ADDR", "127.0.0.1:8080"),
		DatabaseURL:              envOr("DATABASE_URL", "postgres://pushpad:pushpad@localhost:5432/pushpad?sslmode=disable"),
		StorageMode:              envOr("STORAGE_MODE", "memory"),
		PostgresDriver:           envOr("POSTGRES_DRIVER", "pgx"),
		BaseDomain:               envOr("BASE_DOMAIN", "pushpad.local"),
		GitHubClientID:           envOr("GITHUB_CLIENT_ID", ""),
		GitHubClientSecret:       envOr("GITHUB_CLIENT_SECRET", ""),
		GitHubCallbackURL:        envOr("GITHUB_CALLBACK_URL", "http://127.0.0.1:8080/auth/github/callback"),
		GitHubWebhookBaseURL:     envOr("GITHUB_WEBHOOK_BASE_URL", "http://127.0.0.1:8080/webhooks/github"),
		GitHubSourceToken:        envOr("GITHUB_SOURCE_TOKEN", ""),
		EncryptionKey:            envOr("ENCRYPTION_KEY", ""),
		PreviousEncryptionKey:    envOr("PREVIOUS_ENCRYPTION_KEY", ""),
		SecureCookies:            envOr("SECURE_COOKIES", "") == "true" || envOr("APP_ENV", "development") == "production",
		LocalUserID:              envOr("LOCAL_USER_ID", "00000000-0000-0000-0000-000000000001"),
		MaxCPU:                   envOr("MAX_CPU", "1"),
		BuildTimeoutSeconds:      intEnvOr("BUILD_TIMEOUT_SECONDS", 900),
		MaxDeploymentAttempts:    intEnvOr("MAX_DEPLOYMENT_ATTEMPTS", 3),
		HealthTimeoutSeconds:     intEnvOr("HEALTH_TIMEOUT_SECONDS", 60),
		MaxMemoryMB:              intEnvOr("MAX_MEMORY_MB", 512),
		NginxEnabled:             envOr("NGINX_ENABLED", "false") == "true",
		NginxConfigDir:           envOr("NGINX_CONFIG_DIR", "./.local/nginx/conf.d"),
		NginxMainConfig:          envOr("NGINX_MAIN_CONFIG", "/etc/nginx/nginx.conf"),
		NginxContainerName:       envOr("NGINX_CONTAINER_NAME", ""),
		RuntimeHost:              envOr("RUNTIME_HOST", "127.0.0.1"),
		DockerNetwork:            envOr("DOCKER_NETWORK", ""),
		Runtime:                  envOr("RUNTIME", "docker"),
		KubernetesNamespace:      envOr("KUBERNETES_NAMESPACE", "default"),
		KubernetesRegistry:       envOr("KUBERNETES_REGISTRY", ""),
		KubernetesGitHubSecret:   envOr("KUBERNETES_GITHUB_SECRET", ""),
		KubernetesRegistrySecret: envOr("KUBERNETES_REGISTRY_SECRET", ""),
		AutoRollbackEnabled:      envOr("AUTO_ROLLBACK_ENABLED", "false") == "true",
		UnhealthyThreshold:       intEnvOr("UNHEALTHY_THRESHOLD", 3),
	}
	if !strings.Contains(c.HTTPAddr, ":") {
		return Config{}, fmt.Errorf("HTTP_ADDR must contain host and port")
	}
	if c.BuildTimeoutSeconds <= 0 || c.HealthTimeoutSeconds <= 0 || c.MaxMemoryMB <= 0 || c.MaxDeploymentAttempts <= 0 {
		return Config{}, fmt.Errorf("timeout and resource values must be positive")
	}
	if c.ImageScan != "off" && (c.ImageScan != "trivy" || c.Runtime != "docker") {
		return Config{}, fmt.Errorf("IMAGE_SCAN requires off or trivy with Docker")
	}
	if c.Runtime != "docker" && c.Runtime != "kubernetes" {
		return Config{}, fmt.Errorf("RUNTIME must be docker or kubernetes")
	}
	if c.StorageMode != "memory" && c.StorageMode != "postgres" {
		return Config{}, fmt.Errorf("STORAGE_MODE must be memory or postgres")
	}
	if (c.GitHubClientID != "" || c.GitHubClientSecret != "") && (c.GitHubClientID == "" || c.GitHubClientSecret == "" || len(c.EncryptionKey) < 32 || strings.HasPrefix(c.EncryptionKey, "replace-")) {
		return Config{}, fmt.Errorf("GitHub OAuth requires both credentials and a random encryption key of at least 32 characters")
	}
	if c.Runtime == "kubernetes" && c.KubernetesRegistry == "" {
		return Config{}, fmt.Errorf("KUBERNETES_REGISTRY is required")
	}
	if c.AppEnv == "production" && (c.StorageMode != "postgres" || c.GitHubClientID == "" || c.GitHubClientSecret == "" || len(c.EncryptionKey) < 32 || strings.HasPrefix(c.EncryptionKey, "replace-")) {
		return Config{}, fmt.Errorf("production requires PostgreSQL, GitHub OAuth and a random encryption key of at least 32 characters")
	}
	if c.EncryptionKey != "" && (len(c.EncryptionKey) < 32 || strings.HasPrefix(c.EncryptionKey, "replace-")) {
		return Config{}, fmt.Errorf("use a random ENCRYPTION_KEY of at least 32 characters")
	}
	return c, nil
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func intEnvOr(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return value
}
