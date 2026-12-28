ALTER TABLE projects ADD COLUMN IF NOT EXISTS environment bytea;
ALTER TABLE projects ADD COLUMN IF NOT EXISTS deleting boolean NOT NULL DEFAULT false;
CREATE OR REPLACE FUNCTION pushpad_guard_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF (SELECT deleting FROM projects WHERE id=NEW.project_id FOR UPDATE) THEN RAISE EXCEPTION 'Project retiring'; END IF;
 RETURN NEW;
END; $$;
CREATE TRIGGER guard_delete BEFORE INSERT ON deployments FOR EACH ROW EXECUTE FUNCTION pushpad_guard_delete();
ALTER TABLE deployments ADD COLUMN runtime_logs text NOT NULL DEFAULT '';
ALTER TABLE deployments ADD COLUMN environment bytea;
