CREATE TABLE IF NOT EXISTS deployment_metrics (
  id bigserial PRIMARY KEY,
  deployment_id uuid NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
  cpu_percent double precision NOT NULL DEFAULT 0,
  memory_bytes bigint NOT NULL DEFAULT 0,
  memory_limit_bytes bigint NOT NULL DEFAULT 0,
  uptime_seconds bigint NOT NULL DEFAULT 0,
  healthy boolean NOT NULL,
  sampled_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS deployment_metrics_lookup_idx ON deployment_metrics(deployment_id, sampled_at DESC);
