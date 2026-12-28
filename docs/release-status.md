# Release status — self-hosted MVP

The implementation targets one trusted operator with one worker and PostgreSQL. AWS is neither needed nor configured. This checklist distinguishes implemented behavior from infrastructure that must still be proven.

| Component | Implementation | Verification |
|---|---|---|
| API and persistent store | Project/deployment ownership, migrations, job queue, active deployment invariant, audit of deployment transitions | Go tests; real PostgreSQL tagged test requires Docker |
| Deployment lifecycle | Docker endpoint allocation, health gate, route promotion, retry, queued cancellation, rollback by commit rebuild | Deterministic integration tests; actual Docker test requires daemon |
| GitHub | Browser-bound OAuth state, encrypted token storage, repository selection, private Docker checkout, signed push deduplication | Test doubles; live OAuth and webhook delivery require operator credentials and reachable URL |
| Routing | Per-candidate endpoints, Nginx validation and configuration restoration, stable Kubernetes Ingress name | Nginx executor tests; live proxy and DNS remain to be verified |
| Dashboard | Manual local project creation, GitHub mode, history, SSE build logs, cancellation and resource samples | JavaScript syntax and API tests; browser smoke test pending |
| Monitoring | Docker metrics, readiness, optional auto rollback; Kubernetes readiness and optional metrics-server | Unit tests; live infrastructure pending |
| Kubernetes | Build Job, registry and source Secret references, Deployment, Service and Ingress | Manifest/executor tests; real cluster validation pending |

## Deliberate constraints

- Cancellation is supported for queued deployments only; running-job cancellation is not implemented.
- Rollback rebuilds the original commit and is not guaranteed to reproduce mutable base images or dependencies. No warm-image latency guarantee.
- Build execution is bounded by the configured execution deadline; Docker application CPU/memory/PID limits are not equivalent to hard isolation or build disk quotas.
- Build log storage is capped at 2,000 entries of roughly 8 KiB each. Redaction is best effort; arbitrary secrets and split tokens may escape pattern matching. Application stdout/stderr is available through the runtime CLI; the dashboard streams build/platform logs.
- Webhook secrets are stored in the database and must be protected by database access controls; OAuth tokens use the configured encryption key. Automatic secret rotation is not implemented. Keep previous encryption keys until credentials are renewed.
- Promotion restores Nginx configuration on ordinary validation/reload failures. A crash between external route promotion and database commit is not fully atomic; inspect the active record and routing config before retrying. Multiple workers, independent sandbox review, project deletion, automatic artifact retention and automatic TLS are not part of the supported MVP.
- Deployment auditing records the project owner and transition, not a verified per-action actor in every case. These are operational history records rather than a compliance audit system.
- PostgreSQL backups and HTTPS are operator-managed. Kubernetes metrics require metrics-server; missing usage samples are not proof of zero resource consumption.

## Required acceptance run

1. Start Docker Desktop and execute `make integration-test`.
2. Start the stack with `make compose-up`. Confirm both health endpoints and create a project using a real repository/commit.
3. Deploy a first version and request its generated Host header through Nginx. Deploy a different version and confirm both the route and active deployment changed. Introduce an invalid Dockerfile and confirm the second version still serves.
4. Roll back to the first successful commit. Verify logs, status, metrics and cancellation of a queued job.
5. Configure GitHub OAuth and a reachable webhook URL. Push on the configured branch and replay a delivery; confirm one deployment. Push on another branch and confirm no deployment.
6. If using Kubernetes, run the same scenario on the intended cluster with registry, ingress and credentials configured.

Do not claim the full acceptance run passed until it has been executed.
