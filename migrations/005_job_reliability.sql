ALTER TABLE deployment_jobs ADD COLUMN IF NOT EXISTS available_at timestamptz NOT NULL DEFAULT now();
CREATE INDEX IF NOT EXISTS deployment_jobs_ready_idx ON deployment_jobs(status, available_at, created_at);
