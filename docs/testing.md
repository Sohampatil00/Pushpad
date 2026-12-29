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

## Release verification

- `go test -count=1 -v -run TestProjectListBurst ./integration` exercises 100 loopback requests with 10 clients and 20 in-memory projects. All responses must succeed and p95 must stay under 500 ms. Measure PostgreSQL and external latency separately.
- Install `npm install --no-save --package-lock=false playwright@1.56.1`, run `./node_modules/.bin/playwright install chromium`, then `make browser-test`. With an existing Chrome installation use `CHROMIUM_BIN="$(command -v google-chrome)" make browser-test` as in Linux CI. The test starts its own temporary Go API and uses a real browser. It covers form validation, project creation, editing, queueing, cancellation, reload and pending deletion.
- `make integration-test` requires a working Docker engine. PostgreSQL recovery executes the backup script once, restores into an empty database and checks the active deployment, decrypted environment and runtime logs.
- `make tls-test` requires Linux Docker, curl and OpenSSL. It exercises Nginx and Caddy with a temporary CA, alias, authenticated dashboard and webhook exception.
- `make cluster-test` uses the current kubectl context for server-side dry runs of a build Job, Deployment, Service and Ingress. CI also loads the local demo image into a disposable kind cluster, starts the app with a Secret through the runtime adapter, applies Ingress, checks the Service response via the API server proxy and cleans up. The rollout test requires the kind-pushpad-ci context and a fresh namespace. This leaves registry builds and public ingress traffic for operator verification.
