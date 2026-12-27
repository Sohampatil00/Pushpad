# Deployment Guide

Pushpad is developed and demonstrated locally with Docker Compose. Docker is the default runtime; Kubernetes is an optional second runtime.

## Local Docker Compose

Prerequisites: Go, Docker Desktop, Git, and optionally a GitHub OAuth application.

```bash
cd ~/Documents/Pushpad
cp .env.example .env
mkdir -p .local/nginx/conf.d
docker compose up --build
```

Services:

- API: `http://127.0.0.1:8080`
- PostgreSQL: `localhost:5432`
- Nginx: `http://localhost:80`
- Worker and monitor: background Compose services

Check service health:

```bash
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/readyz
docker compose ps
docker compose logs --tail=200 api worker monitor
```

Add a generated project domain to `/etc/hosts`:

```text
127.0.0.1 demo-app.pushpad.local
```

The Compose worker mounts the Docker socket for trusted local development. Do not expose this configuration as a public multi-tenant service.

## Environment configuration

Important local values:

```dotenv
APP_ENV=development
HTTP_ADDR=:8080
BASE_DOMAIN=pushpad.local
STORAGE_MODE=postgres
DATABASE_URL=postgres://pushpad:pushpad@postgres:5432/pushpad?sslmode=disable
RUNTIME=docker
NGINX_ENABLED=true
SECURE_COOKIES=false
```

For GitHub integration, configure `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, `GITHUB_CALLBACK_URL`, and `GITHUB_WEBHOOK_BASE_URL`. Keep `.env` untracked.

## Kubernetes runtime

The worker can use Kubernetes instead of Docker:

```dotenv
RUNTIME=kubernetes
KUBERNETES_NAMESPACE=pushpad
KUBERNETES_REGISTRY=registry.example.com/pushpad
KUBERNETES_GITHUB_SECRET=pushpad-github-source
KUBERNETES_REGISTRY_SECRET=pushpad-registry-pull
```

The Kubernetes cluster must already provide credentials and an Nginx Ingress Controller. Create the referenced Secrets before starting the worker. The GitHub Secret must contain a `token` key; the registry Secret must be a valid image-pull secret. Secret values are never rendered into generated manifests.

Kubernetes deployment flow:

1. A Kaniko Job clones the configured commit and builds the image.
2. Build logs are collected through `kubectl logs --follow`.
3. A Deployment and Service are applied with resource and security defaults.
4. The worker waits for readiness.
5. An Ingress routes the project domain to the Service.

Before public use, add namespace isolation, quotas, NetworkPolicies, Pod Security Admission, TLS, and cleanup controllers.

## Nginx routing

The Docker router generates a project-specific configuration and validates it with `nginx -t` before reload. It routes the project domain to the promoted host port.

Stable configuration:

```nginx
events {}
http {
  include /etc/nginx/mime.types;
  sendfile on;
  include /etc/nginx/conf.d/*.conf;
}
```

## Release checklist

1. Run `go test ./...` and `go vet ./...`.
2. Run `node --check web/app.js`.
3. Build the platform image with `docker build .`.
4. Start the Compose stack.
5. Verify OAuth, webhook delivery, build logs, health checks, routing, rollback, and cancellation.
6. Review resource limits and cleanup behavior.

## Teardown

```bash
docker compose down
```

To remove local database volumes as well:

```bash
docker compose down -v
```

This removes local PostgreSQL data and cannot be undone without a backup.
