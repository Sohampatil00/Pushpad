# Product Requirements Document

## 1. Summary

Pushpad lets developers deploy a GitHub repository by connecting it once and pushing code afterward. Pushpad receives a webhook, checks out the commit, builds an image, starts a container, routes traffic to it, and reports logs and health.

## 2. Target user

The primary user is a student developer or small team that wants a transparent, self-hosted deployment workflow for portfolio projects and internal prototypes.

## 3. User problems

- Deployments require repeated manual server configuration.
- Build failures are difficult to inspect.
- A previous working version is not easy to restore.
- Small projects need a simpler workflow than managing Kubernetes directly.
- Students need a demonstrable platform project that exposes real distributed-systems trade-offs.

## 4. Goals

- Make the happy-path deployment require a GitHub push and no SSH.
- Keep every deployment observable through status, timestamps, and logs.
- Make rollback a deliberate, auditable operation.
- Run builds and applications in containers with resource limits.
- Make the first version runnable on one developer machine.

## 5. Non-goals

- Guaranteeing security equivalent to a major PaaS in v1.
- Running hostile or intentionally malicious workloads.
- Supporting arbitrary Docker-in-Docker builds.
- Replacing GitHub Actions or a general CI system.
- Providing production SLAs.

## 6. Functional requirements

### Authentication and repositories

1. A user can sign in with GitHub OAuth.
2. The platform stores only the minimum GitHub identity and token data required.
3. A user can list repositories accessible to the OAuth installation.
4. A user can create a project from a repository and branch.
5. A project has a generated slug and deployment subdomain.

### Build and deployment

1. A project can use a repository `Dockerfile`.
2. A project requires a Dockerfile for the MVP; buildpack fallback is a future extension.
3. A verified GitHub push webhook creates a deployment job.
4. A deployment records the source commit SHA.
5. Only one active deployment per project is promoted at a time.
6. Failed deployments do not replace the currently healthy deployment.
7. A user can cancel a queued deployment; running-job cancellation is a future extension.

### Logs and status

1. Build and runtime logs are timestamped and persisted for a configurable retention period.
2. The UI shows queued, building, starting, healthy, failed, cancelled, and rolled-back states.
3. Logs can be streamed while a deployment is running.
4. The system records a failure reason safe to show to the project owner.

### Routing and rollback

1. Each project receives a stable subdomain such as `project.pushpad.local`.
2. The reverse proxy routes only to the currently promoted healthy container.
3. A user can select a previous successful deployment and roll back.
4. Routing updates are atomic from the user’s perspective.

### Monitoring

1. The platform records container health and restart status.
2. It samples CPU and memory usage at a modest interval.
3. It marks a deployment unhealthy after repeated failed health checks.
4. It cleans up orphaned containers and expired artifacts.

## 7. Non-functional requirements

- Local setup should be possible with Docker Compose.
- API requests should be authenticated and project-scoped.
- Webhook handling must be idempotent.
- No build should run without CPU, memory, disk, and timeout limits.
- A deployment should be recoverable after the control-plane process restarts.
- The platform should expose structured logs suitable for debugging.

## 8. MVP acceptance criteria

- OAuth login works with a local GitHub OAuth application.
- A connected repository can deploy a simple Dockerized application.
- A push to the configured branch creates exactly one deployment.
- The dashboard displays live or near-live logs.
- The generated subdomain serves the deployed application.
- A failed deployment preserves the last healthy version.
- A previous successful deployment can be promoted again.
- At least one automated test exists for each critical state transition.

## 9. Suggested demo scenario

Deploy a small Node.js or Go hello-world repository, intentionally introduce a build failure, inspect the logs, fix the commit, deploy successfully, change the response, deploy again, and roll back to the first successful version.

## 10. Dashboard wireframes and flows

### Project list

```text
+--------------------------------------------------------------+
| Pushpad | Projects | Account                                 |
+--------------------------------------------------------------+
| Projects                                      [New project]  |
| demo-app       healthy   main   2 deployments   [Open]       |
| portfolio-api  failed    main   5 deployments   [Open]       |
+--------------------------------------------------------------+
```

### Project detail

```text
+--------------------------------------------------------------+
| demo-app        healthy     demo-app.pushpad.local           |
| [Deploy now] [Settings] [Rollback]                            |
+--------------------------------------------------------------+
| Active deployment: 0123456   deployed 4 min ago              |
| CPU 12%   Memory 96 MB   Uptime 00:42:18   Health passing    |
+--------------------------------------------------------------+
| Deployments                                                   |
| #12  promoted 0123456  main  4 min ago       [Logs] [Rollback]|
| #11  superseded abcdef  main  1 hour ago      [Logs]           |
| #10  failed    999999  main  2 hours ago     [Logs]           |
+--------------------------------------------------------------+
```

The deployment detail page has a status badge, commit metadata, timestamps, resource samples, a cancel button for non-terminal jobs, and a log viewer showing live, reconnecting, or complete status.

Primary flow: `Sign in -> Select repository -> Configure branch -> Create project -> Push commit -> Watch deployment -> Open subdomain -> Roll back if needed`.

## 11. Measurable performance targets

These are MVP targets for a single-node staging installation, not production SLAs.

| Metric | Target |
|---|---|
| API p95 latency for reads | < 300 ms excluding GitHub calls |
| Webhook acknowledgement p95 | < 1 second |
| Accepted webhook to queued state | < 2 seconds |
| Log delivery delay | < 2 seconds for 95% of events |
| Warm-image rollback to routed traffic | < 30 seconds |
| Health-check decision | < 60 seconds after container start |
| Duplicate webhook processing | Exactly one deployment record |
| Failed-build safety | 0 replacements of active healthy deployment |
| Worker recovery | Leased job recoverable within 60 seconds |

Measure these using request timers, deployment timestamps, queue metrics, and repeatable fixtures. Do not claim a target as achieved until it has been measured.
