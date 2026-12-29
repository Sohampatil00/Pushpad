# Pushpad

A self-hosted GitHub-to-application deployment platform built with Go, PostgreSQL, Docker, Nginx and an optional Kubernetes adapter. Designed as a student capstone and a trusted-repository, single-node MVP.

## Architecture

```mermaid
flowchart TD
  G[GitHub] -->|Signed push| A[Go API]
  U[Dashboard] <-->|HTTP and SSE| A
  A <--> P[(PostgreSQL)]
  P -->|Job lease| W[Worker]
  W -->|Commit checkout and build| R[Docker or Kubernetes]
  R --> C[Candidate application]
  W -->|Health check| C
  W -->|Promote healthy candidate| N[Nginx or Ingress]
  N --> C
  M[Monitor] --> C
  M --> P
```

See [operations](docs/operations.md) for settings, runtime secrets, application logs, cancellation, cleanup, backups, key rotation, HTTPS and the local CLI.

## Run locally

Install Go, Git and Docker Desktop. Open Docker Desktop and wait until its engine is ready.

```bash
make compose-up
```

Open http://127.0.0.1:8080. Without OAuth configuration, the local dashboard accepts a GitHub repository name, numeric repository ID and commit SHA. Your repository must contain a Dockerfile and an HTTP application that listens on port 8080. For a real example, see [examples/demo-app](examples/demo-app).

For GitHub sign-in and automatic deployment, configure the OAuth and webhook settings described in [the deployment guide](docs/deployment.md). GitHub must be able to reach the webhook endpoint; a loopback URL is not reachable by GitHub.

## Checks

```bash
make check
make integration-test
```

The second command requires a running Docker daemon and access to the fixture images. CI runs race-enabled Go tests and the tagged PostgreSQL/Docker integration tests.

## Implementation and limits

- Signed webhooks, repository/branch filtering, duplicate delivery protection, queued jobs and retries.
- Per-deployment endpoints, health-gated promotion, persisted build logs, Docker image rollback, and cancellation before promotion.
- OAuth sessions, project authorization, CSRF checks, resource sampling and optional automatic rollback.
- Optional Kubernetes deployment adapter; the cluster, registry, ingress and credentials are operator-provided.

This is **not** a production multi-tenant sandbox. Docker workers have powerful daemon access; only build repositories you trust. The public HTTPS/OAuth path and live cluster must be validated on target infrastructure. See [release status and limitations](docs/release-status.md).

## Documentation

[Architecture](docs/architecture.md) · [Product requirements](docs/prd.md) · [Database](docs/database.md) · [API](docs/api.md) · [Testing](docs/testing.md) · [Security](docs/security.md) · [Deployment](docs/deployment.md) · [Roadmap](docs/roadmap.md)

See [optional release controls](docs/operations.md#optional-release-controls) for pull request previews, read-only sharing, custom domains and Docker image scanning. The [release checks](docs/testing.md#release-verification) cover Chromium, backup recovery, TLS routing, cluster admission and API latency.
