# API Contract

Base path: `/api/v1`. JSON is used for request and response bodies. When OAuth is configured, project and deployment endpoints require a browser session. Local development mode uses a fixed local owner.

## 1. Authentication

| Method | Path | Purpose |
|---|---|---|
| GET | `/auth/github/start` | Redirect to GitHub OAuth |
| GET | `/auth/github/callback` | Exchange code and create session |
| POST | `/auth/logout` | Revoke local session |
| GET | `/me` | Return current user |

OAuth callbacks set an HTTP-only session cookie and redirect to the dashboard. PostgreSQL stores the session token hash and AES-GCM encrypted GitHub token when OAuth is enabled. Browser mutations use the CSRF cookie/header pair. Local mode is unauthenticated and must remain on loopback.

OAuth `state` is mandatory. Do not accept a callback without a matching, short-lived state value.

## 2. Projects

| Method | Path | Purpose |
|---|---|---|
| GET | `/repositories` | List accessible GitHub repositories |
| GET | `/projects` | List owned projects |
| POST | `/projects` | Create a project |
| GET | `/projects/{projectId}` | Read project details |
| POST | `/projects/{projectId}/webhook` | Register or retry the GitHub webhook |
| GET | `/projects/{projectId}/metrics` | Read recent resource samples |

PATCH /projects/{projectId} accepts optional name, branch, health_path and environment. The environment object replaces all runtime variables. GET omits secret values. DELETE /projects/{projectId} returns 202 for queued removal or 409 when jobs are active. GET /deployments/{deploymentId}/runtime-logs returns a JSON object with a logs string. See [operations](operations.md).

Example create request:

```json
{
  "repository_id": 123456,
  "repository_full_name": "soham/demo-app",
  "branch": "main",
  "name": "demo-app",
  "health_path": "/"
}
```

## 3. Deployments

| Method | Path | Purpose |
|---|---|---|
| GET | `/projects/{projectId}/deployments` | Deployment history |
| POST | `/projects/{projectId}/deployments` | Manual deployment of an explicit commit SHA |
| GET | `/deployments/{deploymentId}` | Deployment status |
| POST | `/deployments/{deploymentId}/cancel` | Cancel before the healthy promotion gate |
| POST | `/deployments/{deploymentId}/rollback` | Queue rollback to this successful deployment |
| GET | `/deployments/{deploymentId}/logs` | Bounded stored logs |
| GET | `/deployments/{deploymentId}/logs/stream` | Server-sent event stream |

## 4. Webhooks

| Method | Path | Purpose |
|---|---|---|
| POST | `/webhooks/github/{projectSlug}` | Receive GitHub push event |

Validation requirements:

1. Read the raw request body before JSON parsing.
2. Validate `X-Hub-Signature-256` using constant-time comparison.
3. Check event type and configured branch.
4. Use `X-GitHub-Delivery` as an idempotency key.
5. Return quickly after enqueueing.

Webhook result examples:

```json
{"accepted":true,"deployment_id":"b88bb0bc-9c04-49bb-bd4a-27e48d01aa91"}
```

Ignored branch or duplicate delivery:

```json
{"accepted":false,"reason":"branch ignored"}
```

## 5. Monitoring

| Method | Path | Purpose |
|---|---|---|
| GET | `/projects/{projectId}/metrics` | Recent resource samples |
| GET | `/projects/{projectId}/health` | Active deployment health |
| GET | `/metrics` | Prometheus-compatible API process metrics |

The metrics response contains CPU percentage, memory used/limit, uptime seconds, health status, and sample timestamp. The monitor process samples promoted containers every 15 seconds in the default setup.

Deployment log streaming uses SSE. Clients may send `Last-Event-ID` or `?after=<sequence>` to resume without replaying earlier log records. The stream emits `log` events and a final `deployment` event when the deployment reaches a terminal state.

## 6. Error format

```json
{
  "error": {
    "code": "PROJECT_NOT_FOUND",
    "message": "Project was not found",
    "request_id": "req_123"
  }
}
```

Never return provider tokens, Docker command lines containing secrets, or unredacted internal stack traces.

## 7. Complete response examples

### Current user

```json
{
  "id": "0d8a1f83-6f1f-4f61-a739-f337dc16c1cc",
  "github_login": "soham",
  "avatar_url": "https://avatars.githubusercontent.com/u/123",
  "created_at": "2026-12-24T10:00:00Z"
}
```

### Project response

```json
{
  "id": "a3c7f2d0-8cdd-4c90-92bc-0d51c18e5bf0",
  "name": "demo-app",
  "slug": "demo-app",
  "repository": {
    "id": 123456,
    "full_name": "soham/demo-app",
    "branch": "main"
  },
  "domain": "demo-app.pushpad.local",
  "health_path": "/",
  "active_deployment_id": null,
  "created_at": "2026-12-24T10:00:00Z"
}
```

### Deployment response

```json
{
  "id": "b88bb0bc-9c04-49bb-bd4a-27e48d01aa91",
  "project_id": "a3c7f2d0-8cdd-4c90-92bc-0d51c18e5bf0",
  "commit_sha": "0123456789abcdef0123456789abcdef01234567",
  "status": "building",
  "image_ref": null,
  "failure": null,
  "created_at": "2026-12-24T10:02:00Z",
  "started_at": "2026-12-24T10:02:01Z",
  "finished_at": null
}
```

### Create project request

| Field | Type | Required | Validation |
|---|---|---:|---|
| `repository_id` | integer | yes | Must be accessible to the user |
| `repository_full_name` | string | yes | `owner/repository` format |
| `branch` | string | no | Defaults to `main`; no control characters |
| `name` | string | yes | 1–80 characters |
| `health_path` | string | no | Absolute HTTP path, defaults to `/` |

Response: `201 Created` with the Project response shape. Duplicate configuration returns `409 PROJECT_ALREADY_EXISTS`.

### SSE log event

```text
id: 42
event: log
data: {"sequence_no":42,"stream":"stdout","message":"Build complete","created_at":"2026-12-24T10:02:15Z"}
```

Clients pass `?after=41` when reconnecting. The server sends `deployment_status` events for state changes and an `end` event after a terminal state.

## 8. API conventions

- List endpoints use `limit` with a maximum of 100.
- Mutating endpoints accept an optional `Idempotency-Key`.
- Every response includes `X-Request-ID`.
- Dates are ISO-8601 UTC strings.
- Validation failures use `400 VALIDATION_ERROR`.

## Shared projects and previews

Shared entries returned by GET /api/v1/projects and GET /api/v1/projects/{id} include `read_only: true`. Viewer permissions apply only to GET requests, including the deployment log stream. Mutations keep the authenticated actor's original ownership scope. The reserved branch marker `preview:<parent UUID>:<PR number>` cannot be set via project creation or settings. Preview settings and hook registration return 409.

POST /webhooks/github/{slug} also handles signed pull_request events for configured parents. Required fields include action, number, repository.id, pull_request.author_association, base.repo.id, base.ref, head.repo.id and the head SHA for builds. Opened, reopened and synchronize return 202 with accepted, deployment_id and domain. Closed returns 202 with removal_pending when cleanup is queued. Ignored events and duplicates return 202 with accepted false. Invalid signatures return 401, malformed inputs return 400 and conflicting identities or busy previews return 409. See [operations](operations.md#optional-release-controls).
