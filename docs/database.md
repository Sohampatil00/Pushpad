# Database Design

PostgreSQL is the source of truth for deployment state. IDs should be UUIDs. Timestamps should be stored in UTC.

The executable schema is under `migrations/` (001–008). The startup migration runner applies each file transactionally with an advisory lock and records its version in `schema_migrations`. Migration 006 adds runtime host/port, repairs historical multiple-promoted records, and creates a partial unique index ensuring one promoted deployment per project. The current active deployment ID is derived from that row. Migration 007 records deployment creation and state transitions in `audit_events`.

Migration 008 adds encrypted project and deployment environment data, removal state, a guard against late enqueueing and bounded runtime log snapshots.

## 1. Tables

### users

| Column | Type | Notes |
|---|---|---|
| id | uuid | Primary key |
| github_user_id | bigint | Unique GitHub identity |
| login | text | Current GitHub login |
| avatar_url | text | Optional |
| created_at | timestamptz | Required |
| updated_at | timestamptz | Required |

### oauth_accounts

| Column | Type | Notes |
|---|---|---|
| id | uuid | Primary key |
| user_id | uuid | Foreign key to users |
| provider | text | `github` in v1 |
| access_token_ciphertext | bytea | Encrypted at application level |
| scopes | text[] | Granted scopes |
| expires_at | timestamptz | Nullable |
| created_at | timestamptz | Required |

### projects

| Column | Type | Notes |
|---|---|---|
| id | uuid | Primary key |
| owner_id | uuid | Foreign key to users |
| name | text | Display name |
| slug | text | Unique routing slug |
| repository_full_name | text | `owner/repo` |
| repository_id | bigint | GitHub repository ID |
| branch | text | Deploy branch |
| domain | text | Generated or custom domain |
| webhook_secret_ciphertext | bytea | Encrypted secret |
| health_path | text | Default `/` |
| created_at | timestamptz | Required |

### deployments

| Column | Type | Notes |
|---|---|---|
| id | uuid | Primary key |
| project_id | uuid | Foreign key |
| commit_sha | text | Immutable source commit |
| source_event_id | text | GitHub delivery ID, unique per project |
| status | text | State-machine value |
| image_ref | text | Immutable image reference |
| container_id | text | Runtime container ID |
| started_at | timestamptz | Nullable |
| finished_at | timestamptz | Nullable |
| failure_code | text | Safe machine-readable reason |
| failure_message | text | Redacted user-facing message |
| created_at | timestamptz | Required |

### deployment_logs

| Column | Type | Notes |
|---|---|---|
| id | bigserial | Ordered log ID |
| deployment_id | uuid | Foreign key |
| stream | text | `stdout`, `stderr`, or `system` |
| sequence_no | bigint | Monotonic per deployment |
| message | text | Log line or chunk |
| created_at | timestamptz | Required |

### deployment_jobs

| Column | Type | Notes |
|---|---|---|
| id | uuid | Primary key |
| deployment_id | uuid | Unique foreign key |
| status | text | `queued`, `leased`, `done`, `dead` |
| attempts | integer | Retry count |
| lease_until | timestamptz | Nullable |
| last_error | text | Redacted |
| created_at | timestamptz | Required |

### audit_events

Stores actor, action, project, deployment, request ID, and structured metadata. Never store OAuth tokens or raw webhook secrets.

## 2. Constraints and indexes

- Unique `(project_id, source_event_id)` for webhook idempotency.
- Unique `(owner_id, slug)` for routing.
- Index deployments by `(project_id, created_at desc)`.
- Index logs by `(deployment_id, sequence_no)`.
- Check deployment statuses against application-defined transitions.
- Use foreign keys with restrictive deletion by default.

## 3. State transition rule

Only the worker may move a deployment from `building` onward. The API may request cancellation or rollback, but the worker performs the actual runtime operation and records the result.

## 4. Retention

For a local demo, retain deployment logs indefinitely. In a larger installation, make log retention configurable and keep deployment metadata longer than raw logs.

## 5. Reference SQL schema

This is the baseline for the first PostgreSQL migration:

```sql
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  github_user_id bigint NOT NULL UNIQUE,
  login text NOT NULL,
  avatar_url text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE oauth_accounts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  provider text NOT NULL CHECK (provider = 'github'),
  access_token_ciphertext bytea NOT NULL,
  scopes text[] NOT NULL DEFAULT '{}',
  expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (user_id, provider)
);

CREATE TABLE projects (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  owner_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  slug text NOT NULL,
  repository_full_name text NOT NULL,
  repository_id bigint NOT NULL,
  branch text NOT NULL DEFAULT 'main',
  domain text NOT NULL UNIQUE,
  webhook_secret_ciphertext bytea NOT NULL,
  health_path text NOT NULL DEFAULT '/',
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (owner_id, slug)
);

CREATE TABLE deployments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  commit_sha text NOT NULL CHECK (commit_sha ~ '^[0-9a-f]{40}$'),
  source_event_id text NOT NULL,
  status text NOT NULL CHECK (status IN ('queued','building','starting','health_checking','healthy','promoted','failed','cancelled','rolled_back','superseded')),
  image_ref text,
  container_id text,
  started_at timestamptz,
  finished_at timestamptz,
  failure_code text,
  failure_message text,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project_id, source_event_id)
);

CREATE INDEX deployments_project_created_idx ON deployments(project_id, created_at DESC);

CREATE TABLE deployment_logs (
  id bigserial PRIMARY KEY,
  deployment_id uuid NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
  stream text NOT NULL CHECK (stream IN ('stdout','stderr','system')),
  sequence_no bigint NOT NULL,
  message text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (deployment_id, sequence_no)
);

CREATE INDEX deployment_logs_lookup_idx ON deployment_logs(deployment_id, sequence_no);

CREATE TABLE deployment_jobs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  deployment_id uuid NOT NULL UNIQUE REFERENCES deployments(id) ON DELETE CASCADE,
  status text NOT NULL CHECK (status IN ('queued','leased','done','dead')),
  attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  lease_until timestamptz,
  last_error text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_events (
  id bigserial PRIMARY KEY,
  actor_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
  project_id uuid REFERENCES projects(id) ON DELETE SET NULL,
  deployment_id uuid REFERENCES deployments(id) ON DELETE SET NULL,
  action text NOT NULL,
  request_id text,
  metadata jsonb NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now()
);
```

Validate slugs in the application with `^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$` and repeat the rule in a database check once the exact naming policy is finalized.

## 6. Migration policy

Use numbered, forward-only migrations such as `001_initial_schema.sql` and `002_add_project_settings.sql`. Each migration must be reviewable, safe to run once, and applied before code that requires new columns is released.
