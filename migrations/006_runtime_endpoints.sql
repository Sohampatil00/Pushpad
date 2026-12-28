ALTER TABLE deployments ADD COLUMN IF NOT EXISTS runtime_host text NOT NULL DEFAULT '';
ALTER TABLE deployments ADD COLUMN IF NOT EXISTS runtime_port integer NOT NULL DEFAULT 0;

-- Repair legacy databases where multiple deployments had been marked promoted.
WITH ranked AS (
  SELECT id, row_number() OVER (PARTITION BY project_id ORDER BY created_at DESC, id DESC) AS position
  FROM deployments WHERE status = 'promoted'
)
UPDATE deployments SET status = 'superseded'
WHERE id IN (SELECT id FROM ranked WHERE position > 1);

CREATE UNIQUE INDEX IF NOT EXISTS deployments_one_promoted_idx
ON deployments(project_id) WHERE status = 'promoted';
