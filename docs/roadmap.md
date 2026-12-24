# Roadmap

## Milestone 0 — design and risk spike

Deliverables: repository skeleton, architecture decision record, Docker proof of concept, GitHub OAuth proof of concept, and a written threat model.

Exit criteria: a local container can be built and run by a worker process.

## Milestone 1 — control plane MVP

Deliverables: Go API, PostgreSQL migrations, projects, deployment records, job table, fake runner, and basic dashboard.

Exit criteria: a fake deployment can move through valid state transitions and survive an API restart.

## Milestone 2 — real local deployment

Deliverables: Docker build/run adapter, health checks, resource limits, persisted logs, and cleanup.

Exit criteria: a sample repository deploys locally from a commit SHA.

## Milestone 3 — GitHub automation

Deliverables: OAuth, repository selection, webhook registration, signature verification, branch filtering, and idempotency.

Exit criteria: a push creates one deployment without manual API calls.

## Milestone 4 — routing and rollback

Deliverables: Nginx config generation, stable subdomain, SSE logs, deployment history, and rollback.

Exit criteria: the demo app is reachable through its subdomain and an earlier version can be restored.

## Milestone 5 — reliability and security hardening

Deliverables: job leases, retry policy, audit trail, secret redaction, rate limits, quotas, backups, and integration tests.

Exit criteria: failure-injection tests show that a bad deployment cannot replace a healthy one.

## Milestone 6 — AWS deployment

Deliverables: Terraform modules, ECR, managed PostgreSQL or documented self-hosted database, TLS, DNS, monitoring, and CI for Pushpad itself.

Exit criteria: the platform can deploy a test application in a low-cost AWS environment with documented teardown.

## Milestone 7 — Kubernetes adapter

Deliverables: Kubernetes Jobs for builds, Deployments for runtime, namespaces, resource quotas, ingress, and cleanup controllers.

Exit criteria: the same deployment service can target Docker locally or Kubernetes through an adapter.

## Post-MVP ideas

- Build cache and artifact reuse.
- Preview deployments per pull request.
- Environment variables and secret versions.
- Custom domains and automatic certificates.
- Team roles and project sharing.
- Prometheus/Grafana integration.
- Multiple workers and autoscaling.
