# Implementation Plan

## 1. Repository structure

```text
cmd/api/                 API entrypoint
cmd/worker/              worker entrypoint
internal/auth/           GitHub OAuth and sessions
internal/projects/       project service
internal/deployments/    state machine and service
internal/runner/         Docker runtime adapter
internal/github/         GitHub client and webhook verification
internal/router/         Nginx configuration generation
internal/metrics/        resource sampling
internal/store/          PostgreSQL queries and migrations
web/                     dashboard
migrations/              SQL migrations
deploy/                  Docker Compose, Terraform, Kubernetes manifests
```

## 2. Build sequence

### Phase A: local foundation

- Create Go module and configuration loader.
- Add PostgreSQL migrations and health endpoint.
- Add project and deployment CRUD.
- Implement a fake runner for tests.
- Implement the real Docker runner behind an interface.

### Phase B: deployment engine

- Clone a specific commit into a temporary workspace.
- Build an image tagged with deployment ID and commit SHA.
- Run a candidate container with an injected `PORT`.
- Apply CPU, memory, PID, disk, timeout, and network restrictions.
- Poll health endpoint with timeout and retry policy.
- Promote only after health succeeds.
- Persist every state transition and log line.

### Phase C: GitHub integration

- Add OAuth login and encrypted token storage.
- List repositories using the GitHub API.
- Register a webhook when a project is created.
- Verify push signatures and delivery IDs.
- Enqueue only for the configured branch.

### Phase D: dashboard and routing

- Add project and deployment pages.
- Add SSE log streaming with reconnect and last-sequence support.
- Generate Nginx upstream configuration from active deployments.
- Validate the generated config before reload.
- Add rollback action with confirmation and audit event.

### Phase E: AWS and Kubernetes

- Containerize the control plane and worker.
- Use Terraform for VPC, security groups, database, registry, and compute.
- Move artifacts to S3/ECR as appropriate.
- Add a Kubernetes runner using Jobs and Deployments.
- Add ingress, namespaces, quotas, and network policies.

## 3. Key algorithms

### Promotion

1. Lock project deployment state.
2. Confirm candidate is healthy and built from the expected commit.
3. Write the new active deployment.
4. Generate and validate proxy configuration.
5. Reload proxy.
6. Mark candidate `promoted` and prior version `rolled_back` or `superseded`.
7. Release lock.

If proxy reload fails, keep the prior active deployment.

### Retry policy

Retry infrastructure failures with exponential backoff and a maximum attempt count. Do not blindly retry deterministic build failures. A retry must reuse the same deployment ID but may use a new worker lease.

### Log streaming

Persist logs first, then publish them to connected SSE clients. Clients reconnect with a last sequence number so a short network interruption does not lose output.

## 4. Student-friendly scope cuts

- Support Dockerfiles before buildpacks.
- Support one branch per project.
- Use one worker before distributed queues.
- Use one host and wildcard DNS before multiple regions.
- Use PostgreSQL-backed jobs before Redis or Kafka.
- Monitor containers, not every process inside them.

## 5. Definition of done for MVP

The project is not done when screens exist. It is done when the full path works after a process restart, a duplicate webhook is harmless, a failed build preserves the old app, logs can be inspected, and rollback is tested.

## 6. Current implementation status

The initial Go foundation currently uses an in-memory store behind a database-shaped interface so the API and state machine can be tested without downloading external dependencies. The PostgreSQL migration is already present at `migrations/001_initial_schema.sql`. The next persistence task is to add the PostgreSQL adapter and make `STORAGE_MODE=postgres` the staging default; the HTTP contract should remain unchanged.

The PostgreSQL repository implementation is now present in `internal/store/postgres.go`. It uses Go's `database/sql` abstraction; the selected PostgreSQL driver must be registered by the application before running with `STORAGE_MODE=postgres`. The default local mode remains `memory` until the driver dependency is installed.

The current verified slice includes:

- Go API and worker entrypoints.
- Configuration loading from environment variables.
- Core PostgreSQL schema migration.
- Project creation, listing, and owner-scoped lookup.
- Queued deployment creation and lookup.
- Duplicate source-event protection in the local store.
- Job leasing with attempt counts and lease expiry.
- Docker runner command construction with resource and privilege limits.
- Safe public GitHub repository checkout at a pinned commit.
- Temporary workspace creation and cleanup.
- Streaming Docker build output.
- Candidate health-check retry logic.
- Deployment orchestration from checkout through health verification.
- Worker job processing for successful and failed deployment executions.
- Persisted deployment log records and container identifiers in the local store.
- PostgreSQL repository methods and a continuously polling worker entrypoint.
- Owner-scoped deployment log retrieval through the API.
- Signed GitHub push webhook handling with branch filtering and delivery deduplication.
- GitHub OAuth authorization, callback sessions, repository listing, and webhook registration hooks.
- Embedded dependency-free dashboard for login, repository selection, projects, deployments, and logs.
- Deployment history and rollback requests from the dashboard.
- Optional Nginx route generation, validation, atomic config replacement, and reload on promotion.
- Runtime metrics collection for CPU, memory, uptime, and health samples.
- Dedicated monitor process and project metrics API.
- Configurable automatic rollback after repeated health-check failures.
- Shared runtime contract used by both Docker and Kubernetes workers.
- Kubernetes build Jobs using Kaniko, pinned public GitHub commits, and streamed `kubectl logs`.
- Kubernetes application Deployment/Service creation with readiness waits and security defaults.
- Kubernetes Ingress promotion from project subdomain to the active Service.
- PostgreSQL-backed sessions with hashed session cookies and encrypted GitHub OAuth token storage when `ENCRYPTION_KEY` is configured.
- Reliability controls: scheduled retry backoff for transient failures, bounded attempts, expired-lease recovery, per-project worker serialization, and failed candidate cleanup.
- Owner-authorized cancellation for queued deployments with atomic job cancellation.
- Security boundary hardening with rate limits, CSRF protection, production cookie flags, log redaction, encryption-key rotation support, and private-source/registry secret references.
- Server-Sent Events deployment logs with sequence-based reconnects and a Prometheus-compatible `/metrics` endpoint.
- AWS staging resources for immutable ECR images, optional private RDS PostgreSQL, restricted database security groups, and EC2 ECR pull permissions.

### Runtime selection

Docker remains the default local runtime:

```dotenv
RUNTIME=docker
```

Kubernetes mode is selected explicitly by the worker:

```dotenv
RUNTIME=kubernetes
KUBERNETES_NAMESPACE=pushpad
KUBERNETES_REGISTRY=ghcr.io/your-user
```

In Kubernetes mode, the worker does not mount the Docker socket. A Kaniko build Job clones the configured public GitHub repository at the requested commit, pushes the image to `KUBERNETES_REGISTRY`, and the runtime adapter applies a Deployment and Service. The cluster must already provide image-pull credentials for private registries; private GitHub repositories and registry credentials are remaining production hardening work.

For development, omitting `ENCRYPTION_KEY` keeps the local OAuth token storage compatible with the in-memory test mode. PostgreSQL deployments should configure `ENCRYPTION_KEY`; the session cookie value is hashed before persistence, OAuth tokens are encrypted with AES-GCM, and session records survive API restarts. Key rotation and a managed secret store remain production hardening work.
- Deployment state transition rules.
- Health and readiness endpoints.
- Unit and HTTP handler tests.

## 7. Docker runner command specification

The runner must invoke Docker through an argument array or Docker SDK, never by concatenating untrusted input into a shell command.

### Build

```text
docker build --file <workspace>/Dockerfile \
  --tag <local-image>:<deployment-id> \
  --label io.pushpad.project_id=<project-id> \
  --label io.pushpad.deployment_id=<deployment-id> <workspace>
```

The workspace must be temporary, the tag must be generated by Pushpad, and build output must be persisted as deployment logs.

### Run candidate

```text
docker run --detach \
  --name pushpad-<deployment-id> \
  --publish 127.0.0.1:<allocated-port>:<container-port> \
  --cpus <cpu-limit> --memory <memory-limit> --pids-limit <pid-limit> \
  --read-only --cap-drop ALL --security-opt no-new-privileges:true \
  --label io.pushpad.project_id=<project-id> \
  --label io.pushpad.deployment_id=<deployment-id> <image-ref>
```

Do not accept arbitrary Docker flags from the repository or API. The trusted-repository MVP may relax `--read-only` for compatibility, but any exception must be explicit.

### Inspect and cleanup

```text
docker inspect <container-id>
docker stats --no-stream <container-id>
docker logs --since <timestamp> <container-id>
docker stop --time <grace-seconds> <container-id>
docker rm <container-id>
docker image rm <image-ref>
```

Cleanup selects resources using Pushpad labels, not broad name matching.

## 8. GitHub OAuth and webhook flow

### OAuth

1. The browser requests `/auth/github/start`.
2. The API creates a random, short-lived state value and stores it server-side.
3. The API redirects to GitHub with minimum required scopes.
4. The callback validates state, exchanges the code server-to-server, and fetches the GitHub user.
5. The API upserts the user, encrypts the OAuth token, creates a local session, and redirects to the dashboard.

### Webhook

1. Project creation generates a random webhook secret and stores it encrypted.
2. The API registers the GitHub webhook.
3. GitHub sends a push event.
4. The API verifies `X-Hub-Signature-256` over the raw body, checks the branch, and inserts the delivery ID with a unique constraint.
5. The API creates the deployment and job in one transaction and returns `202`.
6. The worker processes the job asynchronously.

The webhook endpoint must not build images or call Docker before returning its acknowledgement.
