# Architecture

## 1. Architecture decision

Start with a modular monolith and a worker process, not microservices. The control plane owns authentication, projects, deployment state, and API requests. The worker owns long-running builds and container operations. Both use the same database and a queue abstraction.

```text
Browser
  |
  v
API / Control Plane ---- PostgreSQL
  |       |              Redis or DB queue
  |       v
  |     Worker ---- Docker Engine (MVP)
  |       |              |
  |       v              v
  |    Log store     App containers
  |                      ^
  +---- Nginx reverse proxy
```

## 2. Components

### Web dashboard

Shows projects, deployment history, logs, health, and rollback controls. It should not contain deployment authority; every mutation goes through the API.

### API/control plane

Responsible for OAuth callbacks, project configuration, webhook verification, authorization, deployment state transitions, and issuing log-stream connections.

### Deployment worker

Consumes jobs, checks out a commit, builds an image, starts a candidate container, runs health checks, promotes the candidate, and cleans up temporary resources.

### Runtime adapters

The deployment service depends on a small runtime contract rather than Docker commands. Docker is the default local adapter. Kubernetes uses a Kaniko Job for image builds, a Deployment/Service pair for application runtime, and an Ingress adapter for subdomain promotion. This keeps worker orchestration, state transitions, logs, and promotion independent of the execution platform.

### Router

Nginx terminates HTTP/TLS and routes a project host to the active container. The MVP can generate a config file and reload Nginx; a later version can use a dynamic upstream registry.

### Persistence

PostgreSQL stores durable control-plane state. Redis is optional in the first implementation; a PostgreSQL-backed job table is adequate for one worker and easier to explain.

## 3. Deployment lifecycle

```text
queued -> building -> starting -> health_checking -> healthy -> promoted
                  |          |                   |
                  +----------+-------------------+-> failed
queued/building/starting/health_checking -> cancelled
healthy -> rolled_back (when another deployment is promoted)
```

The worker must use compare-and-set style transitions so a retry cannot promote a stale deployment.

## 4. Build strategy

The safest MVP contract is: the repository contains a Dockerfile, and the application listens on an injected `PORT`. This reduces magic detection and makes failures understandable. Add buildpack detection only after Dockerfile deployments are reliable.

## 5. Isolation boundary

An application container is not a sufficient security boundary for hostile code. For the student MVP, explicitly limit the platform to trusted repositories, use rootless or restricted Docker where possible, disable privileged mode, drop capabilities, set resource limits, and document the trust model. Kubernetes namespaces and a sandboxed runtime are later improvements, not a claim of complete isolation.

## 6. Failure handling

- The control plane is restarted: workers resume jobs from durable states.
- The worker crashes: a lease timeout allows a job to be retried.
- Build fails: deployment becomes failed; active version remains untouched.
- Health check fails: candidate is removed; active version remains untouched.
- Nginx reload fails: do not mark the candidate promoted.
- Duplicate webhook: idempotency key prevents duplicate work.

## 7. Technology choice

Recommended baseline: Go API and worker, PostgreSQL, Docker Engine, Nginx, and a small web UI. Node.js is also acceptable, but the platform benefits from Go’s simple concurrency model and single-binary deployment.

## 8. Deployment state transition table

| Current state | Event | Guard | Next state | Owner |
|---|---|---|---|---|
| `queued` | worker leases job | lease is valid | `building` | worker |
| `queued` | user cancels | job not started | `cancelled` | API |
| `building` | image succeeds | image digest recorded | `starting` | worker |
| `building` | build exits non-zero | deterministic failure | `failed` | worker |
| `starting` | container starts | container ID recorded | `health_checking` | worker |
| `starting` | runtime error | no candidate traffic | `failed` | worker |
| `health_checking` | health passes | retry budget available | `healthy` | worker |
| `health_checking` | health timeout | candidate removed | `failed` | worker |
| `healthy` | proxy reload succeeds | project lock held | `promoted` | worker |
| `healthy` | proxy reload fails | old active remains | `failed` | worker |
| `promoted` | newer deployment promoted | prior version retained | `superseded` | worker |
| any non-terminal | lease expires | attempts below limit | `queued` | worker |
| any non-terminal | retry limit reached | error recorded | `failed` | worker |

Terminal states are `promoted`, `superseded`, `failed`, and `cancelled`. A rollback uses the retained Docker image ID when available or queues a commit rebuild for legacy records and Kubernetes and must pass through health checking before traffic is switched.

## 9. Deployment sequence

```mermaid
sequenceDiagram
    participant G as GitHub
    participant A as API
    participant Q as Job table
    participant W as Worker
    participant D as Docker
    participant N as Nginx

    G->>A: Signed push webhook
    A->>A: Verify signature and delivery ID
    A->>Q: Insert deployment and job
    A-->>G: 202 Accepted
    W->>Q: Lease job
    W->>D: Build image from commit
    D-->>W: Image and build logs
    W->>D: Start candidate with limits
    W->>D: Run health checks
    W->>N: Validate and reload upstream
    N-->>W: Reload result
    W->>Q: Persist promoted or failed state
```

## 10. Rollback sequence

```mermaid
sequenceDiagram
    participant U as User
    participant A as API
    participant W as Worker
    participant D as Docker
    participant N as Nginx

    U->>A: Request rollback to deployment
    A->>A: Authorize and validate target
    A->>W: Enqueue rollback job
    W->>D: Start immutable image
    W->>D: Run health checks
    W->>N: Switch upstream to target
    N-->>W: Reload result
    W->>A: Record rollback and audit event
    A-->>U: Return promoted deployment
```

## 11. Architecture decision records

### ADR-001: Modular monolith first

**Decision:** Use one API/control-plane codebase and a separate worker process. **Reason:** deployment correctness matters more than early service discovery.

### ADR-002: PostgreSQL-backed queue for MVP

**Decision:** Store jobs in PostgreSQL with leases. **Reason:** job state and deployment state remain close, and one worker does not justify Kafka or a complex queue.

### ADR-003: Docker runtime before Kubernetes

**Decision:** Implement Docker first behind a runtime interface and add Kubernetes through a separate manifest adapter. **Reason:** local integration is faster to debug; cluster execution remains an explicit extension with stronger isolation requirements.

### ADR-004: Dockerfile contract before buildpacks

**Decision:** Require a repository Dockerfile in the MVP. **Reason:** it makes build behavior explicit and failures easier to explain.
