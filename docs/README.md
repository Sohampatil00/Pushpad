# Pushpad

Pushpad is a self-hosted deployment platform that connects GitHub repositories, builds applications in isolated containers, and exposes successful deployments through subdomains.

The project is intentionally designed as a TY-student capstone: the first release is a single-node MVP that demonstrates the complete deployment lifecycle. Kubernetes, Terraform, AWS, stronger isolation, and horizontal scaling are staged as later milestones.

## Project goal

Build a small, understandable alternative to the core workflow of platforms such as Render, Railway, or a simplified Heroku:

```text
GitHub push -> webhook -> deployment job -> Docker build -> run container -> route subdomain -> stream logs
```

## Architecture overview

```mermaid
flowchart TB
    U[Developer dashboard]
    G[GitHub OAuth and webhook]
    A[Pushpad API / control plane]
    P[(PostgreSQL)]
    Q[Deployment job queue]
    W[Deployment worker]
    D[Docker build and runtime]
    N[Nginx reverse proxy]
    C[Deployed application container]

    U <--> A
    G --> A
    A --> P
    A --> Q
    Q --> W
    W --> P
    W --> D
    D --> C
    N --> C
    U --> N
    W --> N
```

The API handles authentication, project configuration, webhook verification, deployment state, and dashboard requests. The worker performs long-running builds and container operations. PostgreSQL stores durable state and logs, while Nginx routes each project subdomain to the currently promoted healthy container.

## Core features

- Embedded web dashboard for projects and deployment inspection.
- GitHub OAuth login and repository selection.
- Repository and branch configuration.
- GitHub webhook handling for automatic deployments.
- Containerized build and runtime environments.
- Live deployment status and logs.
- Reverse proxy and subdomain routing.
- Deployment history, rollback, and cancellation.
- Basic CPU, memory, uptime, and health monitoring.
- Audit events and role-aware access control.

## Recommended implementation order

1. Local single-node deployment engine.
2. GitHub OAuth, repository connection, and webhooks.
3. Dashboard, logs, health checks, and rollback.
4. Nginx routing and HTTPS in a development/staging environment.
5. AWS deployment with Terraform.
6. Kubernetes adapter and production-grade isolation.

## What is deliberately out of scope for v1

- Arbitrary privileged Docker workloads.
- Full Kubernetes autoscaling.
- Built-in databases for user applications.
- Multi-region deployments.
- Billing, teams, SSO, and enterprise compliance.
- Supporting every programming language without an explicit build contract.

## Documentation

- [Product requirements](prd.md)
- [Architecture](architecture.md)
- [Database design](database.md)
- [API contract](api.md)
- [Implementation plan](implementation.md)
- [Roadmap](roadmap.md)
- [Security model](security.md)
- [Testing strategy](testing.md)
- [Deployment guide](deployment.md)
- [Challenges and feasibility](challenges.md)
- [Agent and contributor instructions](AGENTS.md)

## Success criteria

The MVP is successful when a developer can authenticate with GitHub, connect a repository, push to a configured branch, observe a build and deployment in the dashboard, open a generated subdomain, and roll back to an earlier successful deployment.

## Important project risks

This is a systems project, not only a CRUD application. The difficult areas are sandboxing untrusted code, asynchronous job reliability, log streaming, routing, cleanup, secrets, and infrastructure costs. The MVP must use strict limits and a narrow supported application contract.
