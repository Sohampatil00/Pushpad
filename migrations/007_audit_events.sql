CREATE OR REPLACE FUNCTION pushpad_audit_deployment() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' OR OLD.status IS DISTINCT FROM NEW.status THEN
    INSERT INTO audit_events(actor_user_id,project_id,deployment_id,action,metadata)
    SELECT owner_id, id, NEW.id, 'deployment.' || NEW.status,
           jsonb_build_object('source_event_id',NEW.source_event_id)
    FROM projects WHERE id=NEW.project_id;
  END IF;
  RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS pushpad_deployment_audit ON deployments;
CREATE TRIGGER pushpad_deployment_audit AFTER INSERT OR UPDATE OF status ON deployments
FOR EACH ROW EXECUTE FUNCTION pushpad_audit_deployment();
