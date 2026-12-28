# Testing Strategy

## 1. Test layers

### Unit tests

Cover webhook signature verification, branch filtering, slug validation, deployment state transitions, retry classification, Nginx configuration generation, secret redaction, and authorization policy.

### Integration tests

Run API, PostgreSQL, worker, and a fake runner together. Verify project creation, enqueueing, leases, log persistence, restart recovery, and rollback.

### Docker tests

Use a real Docker daemon in a controlled CI job to build a small fixture repository, enforce resource limits, check health, and clean up containers/images.

### End-to-end tests

Exercise OAuth with a test double, simulate a signed GitHub webhook, wait for a deployment, request the generated host, and roll back.

### Security tests

Test unauthorized project access, invalid signatures, replayed delivery IDs, oversized payloads, command-like input, path traversal, rate limits, and log redaction.

## 2. Critical scenarios

- Duplicate webhook produces one deployment.
- Push to another branch produces no deployment.
- Build failure leaves the old active deployment serving traffic.
- Candidate health failure leaves the old active deployment serving traffic.
- Worker crash before promotion allows safe recovery.
- Nginx validation failure prevents promotion.
- Rollback requires project authorization and targets a successful deployment.
- Reconnecting to log stream resumes after the last received sequence.
- Project deletion stops and removes only its own runtime resources.

## 3. Quality gates

- `go test ./...` passes.
- Static analysis and formatting pass.
- Database migrations apply cleanly to an empty database.
- Integration tests run in CI with disposable dependencies.
- No test depends on a developer’s personal GitHub token.
- Coverage is measured, but behavior of state transitions matters more than a high percentage.

## 4. Test fixtures

Maintain tiny repositories for: successful Go app, successful Node app, missing Dockerfile, failing build, unhealthy app, long-running app, and log-heavy app.

## 5. Automated integration test commands

Pushpad separates fast deterministic tests from integration tests that exercise disposable infrastructure.

## Fast checks

```bash
go test ./...
go vet ./...
node --check web/app.js
make check
```

The `integration` package includes an always-on lifecycle test. It creates a project through the HTTP API, queues a deployment, processes it through the worker, verifies the fake runtime phases, persists build logs, checks the promoted deployment response, and validates the terminal Server-Sent Events stream. It also verifies that a cancelled queued deployment never reaches the runtime.

## PostgreSQL integration

```bash
go test -tags=integration ./integration -run TestPostgresPersistence -v
```

This starts a disposable PostgreSQL 16 container, applies all ordered migrations, verifies persistence across reconnects, runs the worker against PostgreSQL, checks the single active deployment invariant and duplicate delivery handling, and verifies deployment audit events. Docker is the only external prerequisite.

## Real Docker runner integration

```bash
go test -tags=integration ./integration -run TestDockerRunner -v
```

This builds `examples/demo-app` with the same Docker runner used by the worker, starts it with the platform's resource and hardening flags, polls its HTTP endpoint, and removes the container and image afterward.

Run both external suites with:

```bash
make integration-test
```

The tagged suite requires a reachable Docker engine. Missing Docker or denied socket access fails the run. Run `docker info` in the same terminal to diagnose access. Use `make test` for Docker-free checks. GitHub Actions runs the same integration target on Linux.
