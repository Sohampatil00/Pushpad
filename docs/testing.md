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
