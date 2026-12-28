# Deployment Guide

Pushpad is developed and demonstrated locally with Docker Compose. Docker is the default runtime; Kubernetes is an optional second runtime.

## Local Docker Compose

Prerequisites: Go, Docker Desktop, Git, and optionally a GitHub OAuth application.

```bash
cd ~/Documents/Pushpad
test -f .env || cp .env.example .env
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

The Compose worker mounts the Docker socket for trusted local development. API, Nginx and PostgreSQL ports bind to loopback by default. Compose overrides the API listen address and database URL internally. Candidate applications join the dedicated `pushpad-apps` network without published ports; Nginx and the worker reach each candidate by its unique container name. Host-native workers instead use dynamically assigned loopback ports.

Quick route test (no hosts file change required):

```bash
curl -H 'Host: demo-app.pushpad.local' http://127.0.0.1/
```

Do not expose this configuration as a public multi-tenant service.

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

Leave both OAuth credentials empty for local/manual mode. When enabling OAuth, set `ENCRYPTION_KEY` to a random secret of at least 32 characters (for example, generate one with `openssl rand -hex 32`). Configure the OAuth callback exactly in the GitHub OAuth application. The webhook URL must be reachable from GitHub over HTTPS; use an operator-controlled HTTPS tunnel or reverse proxy with a stable URL. Forward only the intended control-plane endpoint; do not expose PostgreSQL or the Docker socket.

For a private repository, Docker workers use the project's encrypted OAuth token; manual mode can use `GITHUB_SOURCE_TOKEN`. The application must have a Dockerfile and listen on port 8080. A failed webhook registration leaves the project saved; fix the URL/permissions and use the dashboard's Register webhook action.

## Self-hosted HTTPS

For an operator-controlled server, configure DNS for the dashboard hostname and a wildcard record for the application subdomains. Terminate HTTPS at a separate TLS-capable reverse proxy using certificates you obtain for those names. Forward the dashboard hostname to the loopback API on port 8080, application subdomains to the loopback Nginx listener on port 80, and preserve the original Host header. Configure the public callback and webhook URLs to use HTTPS and set `APP_ENV=production` (secure cookies and mandatory encrypted OAuth configuration). Keep the backend listeners private. Do not place the dashboard under the same subdomain origin as untrusted apps. See [operations](operations.md) for the optional Caddy configuration and daily database backups.

## Backup and restore

Back up the Compose database with `docker compose exec -T postgres pg_dump -U pushpad -d pushpad -Fc > pushpad-backup.dump`. Store the dump securely; it contains sensitive application metadata. Keep encryption keys separately backed up. To restore, use `pg_restore` against a newly created empty database on a maintenance installation; do not overwrite a running database without a tested recovery plan.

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

The Docker router installs a candidate configuration, validates it with `nginx -t`, and reloads only on success. Validation/reload failures restore the previous configuration. It routes the project domain to a unique candidate endpoint.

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

Deployed containers are managed separately from Compose and may remain attached to the application network. Inspect them with `docker ps -a --filter label=io.pushpad.deployment_id`. Stop/remove only specific deployment containers you intend to retire; do not use global Docker prune commands. Reusing generated Nginx configuration requires the corresponding containers to remain available.

To remove local database volumes as well:

```bash
docker compose down -v
```

This removes local PostgreSQL data and cannot be undone without a backup.
