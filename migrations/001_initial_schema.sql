CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  github_user_id bigint NOT NULL UNIQUE,
  login text NOT NULL,
  avatar_url text,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO users (id, github_user_id, login)
VALUES ('00000000-0000-0000-0000-000000000001', 0, 'local-development-user')
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS oauth_accounts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  provider text NOT NULL CHECK (provider = 'github'),
  access_token_ciphertext bytea NOT NULL,
  scopes text[] NOT NULL DEFAULT '{}',
  expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (user_id, provider)
);

CREATE TABLE IF NOT EXISTS projects (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  owner_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  slug text NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$'),
  repository_full_name text NOT NULL,
  repository_id bigint NOT NULL,
  branch text NOT NULL DEFAULT 'main',
  domain text NOT NULL UNIQUE,
  webhook_secret_ciphertext bytea,
  health_path text NOT NULL DEFAULT '/',
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (owner_id, slug)
);

CREATE TABLE IF NOT EXISTS deployments (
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

CREATE INDEX IF NOT EXISTS deployments_project_created_idx ON deployments(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS deployment_logs (
  id bigserial PRIMARY KEY,
  deployment_id uuid NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
  stream text NOT NULL CHECK (stream IN ('stdout','stderr','system')),
  sequence_no bigint NOT NULL,
  message text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (deployment_id, sequence_no)
);

CREATE INDEX IF NOT EXISTS deployment_logs_lookup_idx ON deployment_logs(deployment_id, sequence_no);

CREATE TABLE IF NOT EXISTS deployment_jobs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  deployment_id uuid NOT NULL UNIQUE REFERENCES deployments(id) ON DELETE CASCADE,
  status text NOT NULL CHECK (status IN ('queued','leased','done','dead')),
  attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  lease_until timestamptz,
  last_error text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS audit_events (
  id bigserial PRIMARY KEY,
  actor_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
  project_id uuid REFERENCES projects(id) ON DELETE SET NULL,
  deployment_id uuid REFERENCES deployments(id) ON DELETE SET NULL,
  action text NOT NULL,
  request_id text,
  metadata jsonb NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now()
);
