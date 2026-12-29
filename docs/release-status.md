# Release status — self-hosted MVP

The implementation targets one trusted operator with one worker and PostgreSQL. AWS is neither needed nor configured. This checklist distinguishes implemented behavior from infrastructure that must still be proven.

| Component | Implementation | Verification |
|---|---|---|
| API and persistent store | Project/deployment ownership, migrations, job queue, active deployment invariant, audit of deployment transitions | Go tests; PostgreSQL persistence and dump/restore tests require Docker |
| Deployment lifecycle | Docker endpoint allocation, health gate, route promotion, retry, queued cancellation, rollback by commit rebuild | Deterministic integration tests; actual Docker test requires daemon |
| GitHub | Browser-bound OAuth state, encrypted token storage, repository selection, private Docker checkout, signed push deduplication | Test doubles; live OAuth and webhook delivery require operator credentials and reachable URL |
| Routing | Per-candidate endpoints, Nginx validation and configuration restoration, stable Kubernetes Ingress name | Docker Nginx and Caddy local-CA tests, public DNS pending |
| Dashboard | Manual local project creation, GitHub mode, history, SSE build logs, cancellation and resource samples | Playwright lifecycle check in CI, live GitHub login pending |
| Monitoring | Docker metrics, readiness, optional auto rollback; Kubernetes readiness and optional metrics-server | Unit tests; live infrastructure pending |
| Kubernetes | Build Job, registry and source Secret references, Deployment, Service and Ingress | kind server dry-run in CI, live build and rollout pending |

See [operations](operations.md) for current runtime behavior and deployment instructions.

## Deliberate constraints

- Cancellation stops at the healthy promotion gate.
- Docker manual rollback uses locally retained image IDs for new deployments. Other runtimes and legacy records rebuild commits.
- Build execution is bounded by the configured execution deadline; Docker application CPU/memory/PID limits are not equivalent to hard isolation or build disk quotas.
- Build log storage is capped at 2,000 entries of roughly 8 KiB each. Redaction is best effort; arbitrary secrets and split tokens may escape pattern matching. The dashboard shows recent application log snapshots and streams build logs.
- Webhook secrets are stored in the database and must be protected by database access controls; OAuth tokens use the configured encryption key. Automatic secret rotation is not implemented. Keep previous encryption keys until credentials are renewed.
- Promotion restores Nginx configuration on ordinary validation/reload failures. A crash between external route promotion and database commit is not fully atomic; inspect the active record and routing config before retrying. Multi-worker operation, independent sandbox review and automatic successful image retention limits remain outstanding.
- Deployment auditing records the project owner and transition, not a verified per-action actor in every case. These are operational history records rather than a compliance audit system.
- Daily development database backups and host Caddy HTTPS are opt-in. Kubernetes metrics require metrics-server; missing usage samples are not proof of zero resource consumption.

## Required acceptance run

1. Start Docker Desktop and execute `make integration-test`.
2. Start the stack with `make compose-up`. Confirm both health endpoints and create a project using a real repository/commit.
3. Deploy a first version and request its generated Host header through Nginx. Deploy a different version and confirm both the route and active deployment changed. Introduce an invalid Dockerfile and confirm the second version still serves.
4. Roll back to the first successful commit. Verify logs, status, metrics and cancellation of a queued job.
5. Configure GitHub OAuth and a reachable webhook URL. Push on the configured branch and replay a delivery; confirm one deployment. Push on another branch and confirm no deployment.
6. If using Kubernetes, run the same scenario on the intended cluster with registry, ingress and credentials configured.

Do not claim the full acceptance run passed until it has been executed.
