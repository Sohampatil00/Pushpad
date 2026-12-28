package store

import (
	"context"
	"strings"
)

func validSettings(p Project) bool {
	return strings.TrimSpace(p.Name) != "" && p.Branch != "" && strings.HasPrefix(p.HealthPath, "/") && validateProject(p.Name, "pushpad.local", "owner/repo", 1, p.Branch, p.HealthPath) == nil
}
func (s *Store) SaveSettings(_ context.Context, p Project) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.projects[p.ID]
	if !ok || old.OwnerID != p.OwnerID {
		return ErrNotFound
	}
	if old.Deleting || !validSettings(p) {
		return ErrConflict
	}
	if p.Deleting {
		for _, d := range s.deployments {
			if d.ProjectID == p.ID && busy(d.Status) {
				return ErrConflict
			}
		}
	}
	old.Name, old.HealthPath, old.Branch, old.Environment, old.Deleting = p.Name, p.HealthPath, p.Branch, p.Environment, p.Deleting
	s.projects[p.ID] = old
	return nil
}
func busy(status string) bool {
	switch status {
	case "queued", "building", "starting", "health_checking", "healthy":
		return true
	}
	return false
}
func (s *Store) FinishDelete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.projects[id].Deleting {
		return ErrConflict
	}
	for k, d := range s.deployments {
		if d.ProjectID == id {
			for j, v := range s.jobs {
				if v.DeploymentID == k {
					delete(s.jobs, j)
				}
			}
			delete(s.runtimeLogs, k)
			delete(s.logs, k)
			delete(s.metrics, k)
			delete(s.deployments, k)
		}
	}
	delete(s.projects, id)
	return nil
}
func (s *PostgresStore) SaveSettings(ctx context.Context, p Project) error {
	if !validSettings(p) {
		return ErrConflict
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM projects WHERE id=$1 AND owner_id=$2 AND NOT deleting FOR UPDATE", p.ID, p.OwnerID).Scan(&id); err != nil {
		return ErrConflict
	}
	if p.Deleting {
		var active bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM deployments WHERE project_id=$1 AND status IN ('queued','building','starting','health_checking','healthy'))", id).Scan(&active); err != nil {
			return err
		}
		if active {
			return ErrConflict
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE projects SET name=$2,branch=$3,health_path=$4,environment=$5,deleting=$6 WHERE id=$1", id, p.Name, p.Branch, p.HealthPath, p.Environment, p.Deleting)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *PostgresStore) FinishDelete(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM projects WHERE id=$1 AND deleting", id)
	return err
}
func (s *Store) RuntimeLogs(_ context.Context, id string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.runtimeLogs[id], nil
}
func (s *Store) SaveRuntimeLogs(_ context.Context, id, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runtimeLogs == nil {
		s.runtimeLogs = make(map[string]string)
	}
	s.runtimeLogs[id] = value
	return nil
}
func (s *PostgresStore) RuntimeLogs(ctx context.Context, id string) (string, error) {
	var logs string
	err := s.DB.QueryRowContext(ctx, "SELECT runtime_logs FROM deployments WHERE id=$1", id).Scan(&logs)
	return logs, err
}
func (s *PostgresStore) SaveRuntimeLogs(ctx context.Context, id, value string) error {
	_, err := s.DB.ExecContext(ctx, "UPDATE deployments SET runtime_logs=$2 WHERE id=$1 AND runtime_logs IS DISTINCT FROM $2", id, value)
	return err
}
