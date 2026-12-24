# AGENTS.md

## Project context

Pushpad is a student-built deployment platform. The project prioritizes a transparent, testable local MVP over premature production-scale infrastructure.

## Engineering principles

- Preserve a working deployment path before adding infrastructure breadth.
- Prefer a modular monolith and explicit interfaces over early microservices.
- Treat deployment state transitions as business-critical logic.
- Make failures observable and recoverable.
- Do not claim public multi-tenant security until isolation has been independently reviewed.
- Keep credentials and secrets out of source, logs, fixtures, and documentation examples.

## Preferred implementation choices

- Go for the API and worker unless a deliberate Node.js decision is documented.
- PostgreSQL for durable state.
- Docker behind a runtime interface.
- Nginx for the first reverse proxy.
- Terraform only for repeatable infrastructure after local behavior is stable.
- Kubernetes through a separate adapter, not embedded in core product logic.

## Change workflow

1. Read the relevant product, architecture, security, and testing documentation before changing behavior.
2. Define or update the state transition and failure cases.
3. Add tests for the new behavior, especially authorization and retry behavior.
4. Keep migrations backward-compatible when practical.
5. Run formatting, unit tests, and relevant integration tests.
6. Update documentation when an API, configuration variable, or operational assumption changes.

## Safety rules

- Never run untrusted build commands directly on the host.
- Never enable privileged containers as a convenience.
- Never expose the Docker socket to user applications.
- Validate webhook signatures before parsing or enqueueing work.
- Use allowlists for paths, hosts, branches, and runtime options.
- Avoid destructive cleanup unless the target resource is identified by Pushpad ownership metadata.

## Definition of complete

A feature is complete only when its happy path, failure path, authorization behavior, logs, tests, and documentation are addressed. UI-only work is not considered a deployment feature until the worker and persistence behavior are covered.
