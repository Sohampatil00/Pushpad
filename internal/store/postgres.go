package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/deployments"
	"github.com/jackc/pgx/v5/pgconn"
)

// PostgresStore implements Repository with PostgreSQL. The SQL driver is
// intentionally supplied by the application so the core package stays
// compilable in environments that do not have external modules downloaded.
type PostgresStore struct{ DB *sql.DB }

func OpenPostgres(driverName, databaseURL string) (*PostgresStore, error) {
	db, err := sql.Open(driverName, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	return &PostgresStore{DB: db}, nil
}

func (s *PostgresStore) Close() error                   { return s.DB.Close() }
func (s *PostgresStore) Ping(ctx context.Context) error { return s.DB.PingContext(ctx) }

func (s *PostgresStore) Migrate(ctx context.Context, path string) error {
	contents, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read migration: %w", err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(721004)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	version := filepath.Base(path)
	var applied bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)`, version).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, string(contents)); err != nil {
		return fmt.Errorf("apply migration: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version) VALUES($1)`, version); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) UpsertGitHubUser(ctx context.Context, githubUserID int64, login, avatarURL string) (User, error) {
	var user User
	err := s.DB.QueryRowContext(ctx, `INSERT INTO users (github_user_id,login,avatar_url) VALUES ($1,$2,$3) ON CONFLICT (github_user_id) DO UPDATE SET login=EXCLUDED.login,avatar_url=EXCLUDED.avatar_url,updated_at=now() RETURNING id,github_user_id,login,COALESCE(avatar_url,'')`, githubUserID, login, avatarURL).Scan(&user.ID, &user.GitHubUserID, &user.Login, &user.AvatarURL)
	return user, err
}

func (s *PostgresStore) UpsertOAuthToken(ctx context.Context, userID string, ciphertext []byte) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO oauth_accounts (user_id,provider,access_token_ciphertext) VALUES ($1,'github',$2) ON CONFLICT (user_id,provider) DO UPDATE SET access_token_ciphertext=EXCLUDED.access_token_ciphertext`, userID, ciphertext)
	return err
}

func (s *PostgresStore) GetOAuthToken(ctx context.Context, userID string) ([]byte, error) {
	var ciphertext []byte
	err := s.DB.QueryRowContext(ctx, `SELECT access_token_ciphertext FROM oauth_accounts WHERE user_id=$1 AND provider='github'`, userID).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return ciphertext, err
}

func (s *PostgresStore) CreateSession(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (token_hash,user_id,expires_at) VALUES ($1,$2,$3)`, tokenHash, userID, expiresAt)
	return err
}

func (s *PostgresStore) GetSession(ctx context.Context, tokenHash string) (SessionRecord, error) {
	var session SessionRecord
	err := s.DB.QueryRowContext(ctx, `SELECT token_hash,user_id,expires_at FROM sessions WHERE token_hash=$1 AND expires_at > now()`, tokenHash).Scan(&session.TokenHash, &session.UserID, &session.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionRecord{}, ErrNotFound
	}
	return session, err
}

func (s *PostgresStore) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=$1`, tokenHash)
	return err
}

func (s *PostgresStore) CreateProject(ctx context.Context, ownerID, baseDomain, name string, repositoryID int64, repositoryFullName, branch, healthPath string) (Project, error) {
	if err := validateProject(name, baseDomain, repositoryFullName, repositoryID, branch, healthPath); err != nil {
		return Project{}, err
	}
	slug := makeSlug(name)
	if !slugPattern.MatchString(slug) {
		return Project{}, errors.New("name must produce a valid project slug")
	}
	if strings.TrimSpace(repositoryFullName) == "" {
		return Project{}, errors.New("repository_full_name is required")
	}
	if branch == "" {
		branch = "main"
	}
	if healthPath == "" {
		healthPath = "/"
	}
	if !strings.HasPrefix(healthPath, "/") {
		return Project{}, errors.New("health_path must start with /")
	}
	webhookSecret := newWebhookSecret()
	var project Project
	var storedSecret []byte
	err := s.DB.QueryRowContext(ctx, `INSERT INTO projects (owner_id, name, slug, repository_id, repository_full_name, branch, domain, health_path, webhook_secret_ciphertext) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id,name,slug,repository_id,repository_full_name,branch,domain,health_path,webhook_secret_ciphertext,created_at`, ownerID, strings.TrimSpace(name), slug, repositoryID, repositoryFullName, branch, slug+"."+baseDomain, healthPath, []byte(webhookSecret)).Scan(&project.ID, &project.Name, &project.Slug, &project.RepositoryID, &project.RepositoryFullName, &project.Branch, &project.Domain, &project.HealthPath, &storedSecret, &project.CreatedAt)
	if err != nil {
		return Project{}, fmt.Errorf("create project: %w", err)
	}
	project.WebhookSecret = string(storedSecret)
	project.OwnerID = ownerID
	return project, nil
}

const projectColumns = `id,name,slug,repository_id,repository_full_name,branch,domain,health_path,webhook_secret_ciphertext,created_at,owner_id,environment,deleting,(SELECT d.id FROM deployments d WHERE d.project_id=projects.id AND d.status='promoted' LIMIT 1)`

func (s *PostgresStore) ListProjects(ctx context.Context, ownerID string) ([]Project, error) {
	return s.listProjects(ctx, `SELECT `+projectColumns+` FROM projects WHERE owner_id=$1 ORDER BY created_at DESC`, ownerID)
}

func (s *PostgresStore) ListAllProjects(ctx context.Context) ([]Project, error) {
	return s.listProjects(ctx, `SELECT `+projectColumns+` FROM projects ORDER BY created_at DESC`)
}

func (s *PostgresStore) listProjects(ctx context.Context, query string, args ...any) ([]Project, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := make([]Project, 0)
	for rows.Next() {
		var project Project
		if err := scanProject(rows, &project); err != nil {
			return nil, err
		}
		projects = append(projects, project)
	}
	return projects, rows.Err()
}

func (s *PostgresStore) GetProject(ctx context.Context, ownerID, projectID string) (Project, error) {
	return s.getProject(ctx, `SELECT `+projectColumns+` FROM projects WHERE id=$1 AND owner_id=$2`, projectID, ownerID)
}
func (s *PostgresStore) GetProjectByID(ctx context.Context, projectID string) (Project, error) {
	return s.getProject(ctx, `SELECT `+projectColumns+` FROM projects WHERE id=$1`, projectID)
}
func (s *PostgresStore) GetProjectBySlug(ctx context.Context, slug string) (Project, error) {
	return s.getProject(ctx, `SELECT `+projectColumns+` FROM projects WHERE slug=$1`, slug)
}

func (s *PostgresStore) getProject(ctx context.Context, query string, args ...any) (Project, error) {
	var project Project
	err := scanProject(s.DB.QueryRowContext(ctx, query, args...), &project)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	return project, err
}

func (s *PostgresStore) CreateDeployment(ctx context.Context, ownerID, projectID, commitSHA, sourceEventID string) (Deployment, error) {
	if sourceEventID == "" || len(sourceEventID) > 255 {
		return Deployment{}, errors.New("invalid source event ID")
	}
	if !commitPattern.MatchString(commitSHA) {
		return Deployment{}, errors.New("commit_sha must be a 40-character lowercase SHA")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Deployment{}, err
	}
	defer tx.Rollback()
	// Serialize scheduling against SaveSettings marking the project for deletion.
	var deleting bool
	err = tx.QueryRowContext(ctx, "SELECT deleting FROM projects WHERE id=$1 AND owner_id=$2 FOR UPDATE", projectID, ownerID).Scan(&deleting)
	if errors.Is(err, sql.ErrNoRows) {
		return Deployment{}, ErrNotFound
	}
	if err != nil {
		return Deployment{}, err
	}
	if deleting {
		return Deployment{}, ErrConflict
	}
	var deployment Deployment
	err = tx.QueryRowContext(ctx, `INSERT INTO deployments (project_id,commit_sha,source_event_id,status) VALUES ($1,$2,$3,'queued') RETURNING id,project_id,commit_sha,source_event_id,status,created_at`, projectID, commitSHA, sourceEventID).Scan(&deployment.ID, &deployment.ProjectID, &deployment.CommitSHA, &deployment.SourceEventID, &deployment.Status, &deployment.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Deployment{}, ErrDuplicateEvent
		}
		return Deployment{}, fmt.Errorf("create deployment: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO deployment_jobs (deployment_id,status) VALUES ($1,'queued')`, deployment.ID); err != nil {
		return Deployment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Deployment{}, err
	}
	return deployment, nil
}

func (s *PostgresStore) GetDeployment(ctx context.Context, ownerID, deploymentID string) (Deployment, error) {
	return s.getDeployment(ctx, `SELECT d.id,d.project_id,d.commit_sha,d.source_event_id,d.status,d.image_ref,d.container_id,d.failure_code,d.failure_message,d.created_at,d.started_at,d.finished_at,d.runtime_host,d.runtime_port,d.environment FROM deployments d JOIN projects p ON p.id=d.project_id WHERE d.id=$1 AND p.owner_id=$2`, deploymentID, ownerID)
}

func (s *PostgresStore) GetDeploymentByID(ctx context.Context, deploymentID string) (Deployment, error) {
	return s.getDeployment(ctx, `SELECT id,project_id,commit_sha,source_event_id,status,image_ref,container_id,failure_code,failure_message,created_at,started_at,finished_at,runtime_host,runtime_port,environment FROM deployments WHERE id=$1`, deploymentID)
}

func (s *PostgresStore) ListDeployments(ctx context.Context, ownerID, projectID string) ([]Deployment, error) {
	if _, err := s.GetProject(ctx, ownerID, projectID); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id,d.project_id,d.commit_sha,d.source_event_id,d.status,d.image_ref,d.container_id,d.failure_code,d.failure_message,d.created_at,d.started_at,d.finished_at,d.runtime_host,d.runtime_port,d.environment FROM deployments d JOIN projects p ON p.id=d.project_id WHERE p.id=$1 AND p.owner_id=$2 ORDER BY d.created_at DESC`, projectID, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Deployment, 0)
	for rows.Next() {
		var deployment Deployment
		if err := scanDeployment(rows, &deployment); err != nil {
			return nil, err
		}
		result = append(result, deployment)
	}
	return result, rows.Err()
}

func (s *PostgresStore) RequestRollback(ctx context.Context, ownerID, deploymentID string) (Deployment, error) {
	target, err := s.GetDeployment(ctx, ownerID, deploymentID)
	if err != nil {
		return Deployment{}, err
	}
	if target.Status != "promoted" && target.Status != "superseded" && target.Status != "rolled_back" {
		return Deployment{}, errors.New("only a successful deployment can be rolled back")
	}
	return s.CreateDeployment(ctx, ownerID, target.ProjectID, target.CommitSHA, "rollback-"+target.ID+"-"+newID())
}

func (s *PostgresStore) CancelDeployment(ctx context.Context, ownerID, deploymentID string) (Deployment, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Deployment{}, err
	}
	defer tx.Rollback()
	var deployment Deployment
	var status string
	err = tx.QueryRowContext(ctx, `SELECT d.id,d.project_id,d.commit_sha,d.source_event_id,d.status,d.image_ref,d.container_id,d.failure_code,d.failure_message,d.created_at,d.started_at,d.finished_at FROM deployments d JOIN projects p ON p.id=d.project_id WHERE d.id=$1 AND p.owner_id=$2 FOR UPDATE`, deploymentID, ownerID).Scan(&deployment.ID, &deployment.ProjectID, &deployment.CommitSHA, &deployment.SourceEventID, &status, &deployment.ImageRef, &deployment.ContainerID, &deployment.FailureCode, &deployment.FailureMessage, &deployment.CreatedAt, &deployment.StartedAt, &deployment.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Deployment{}, ErrNotFound
	}
	if err != nil {
		return Deployment{}, err
	}
	if !deployments.CanTransition(deployments.Status(status), deployments.Cancelled) {
		return Deployment{}, ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE deployments SET status='cancelled',finished_at=now() WHERE id=$1`, deploymentID); err != nil {
		return Deployment{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE deployment_jobs SET status='dead',lease_until=NULL,last_error='cancelled' WHERE deployment_id=$1 AND status IN ('queued','leased')`, deploymentID); err != nil {
		return Deployment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Deployment{}, err
	}
	deployment.Status = "cancelled"
	now := time.Now().UTC()
	deployment.FinishedAt = &now
	return deployment, nil
}

func (s *PostgresStore) getDeployment(ctx context.Context, query string, args ...any) (Deployment, error) {
	var deployment Deployment
	err := scanDeployment(s.DB.QueryRowContext(ctx, query, args...), &deployment)
	if errors.Is(err, sql.ErrNoRows) {
		return Deployment{}, ErrNotFound
	}
	return deployment, err
}

func (s *PostgresStore) ClaimNextJob(ctx context.Context, lease time.Duration) (Job, bool) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, false
	}
	defer tx.Rollback()
	var job Job
	err = tx.QueryRowContext(ctx, `SELECT j.id,j.deployment_id,j.status,j.attempts,j.lease_until,j.last_error,j.created_at,j.available_at
	FROM deployment_jobs j JOIN deployments d ON d.id=j.deployment_id JOIN projects p ON p.id=d.project_id
	WHERE ((j.status='queued' AND j.available_at <= now()) OR (j.status='leased' AND j.lease_until < now()))
	AND NOT EXISTS (SELECT 1 FROM deployment_jobs other JOIN deployments od ON od.id=other.deployment_id WHERE od.project_id=d.project_id AND other.id<>j.id AND other.status='leased' AND other.lease_until >= now())
	ORDER BY j.created_at FOR UPDATE OF j,p SKIP LOCKED LIMIT 1`).Scan(&job.ID, &job.DeploymentID, &job.Status, &job.Attempts, &job.LeaseUntil, &job.LastError, &job.CreatedAt, &job.AvailableAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, false
	}
	if err != nil {
		return Job{}, false
	}
	until := time.Now().UTC().Add(lease)
	job.Status = "leased"
	job.Attempts++
	job.LeaseUntil = &until
	if _, err := tx.ExecContext(ctx, `UPDATE deployment_jobs SET status='leased',attempts=$1,lease_until=$2 WHERE id=$3`, job.Attempts, until, job.ID); err != nil {
		return Job{}, false
	}
	if err := tx.Commit(); err != nil {
		return Job{}, false
	}
	return job, true
}

func (s *PostgresStore) RetryJob(ctx context.Context, jobID, message string, delay time.Duration) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE deployment_jobs SET status='queued',lease_until=NULL,last_error=NULLIF($2,''),available_at=now()+$3::interval WHERE id=$1 AND status='leased'`, jobID, message, fmt.Sprintf("%f seconds", delay.Seconds()))
	return err
}

func (s *PostgresStore) CompleteJob(ctx context.Context, jobID string, failed bool, message string) error {
	status := "done"
	if failed {
		status = "dead"
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE deployment_jobs SET status=$1,lease_until=NULL,last_error=NULLIF($2,'') WHERE id=$3`, status, message, jobID)
	return err
}

func (s *PostgresStore) UpdateDeploymentStatus(ctx context.Context, deploymentID, nextStatus, failureCode, failureMessage string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current, projectID string
	if err := tx.QueryRowContext(ctx, `SELECT status,project_id FROM deployments WHERE id=$1 FOR UPDATE`, deploymentID).Scan(&current, &projectID); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := deployments.Transition(deployments.Status(current), deployments.Status(nextStatus)); err != nil {
		return err
	}
	if nextStatus == "promoted" {
		if _, err := tx.ExecContext(ctx, `UPDATE deployments SET status='superseded',finished_at=now() WHERE project_id=$1 AND status='promoted' AND id<>$2`, projectID, deploymentID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE deployments SET status=$1,started_at=COALESCE(started_at,CASE WHEN $1 <> 'queued' THEN now() ELSE NULL END),finished_at=CASE WHEN $1 IN ('promoted','failed','cancelled','superseded') THEN now() ELSE finished_at END,failure_code=NULLIF($2,''),failure_message=NULLIF($3,'') WHERE id=$4`, nextStatus, failureCode, failureMessage, deploymentID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) SetDeploymentEndpoint(ctx context.Context, id, host string, port int, image string, environment []byte) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE deployments SET runtime_host=$2,runtime_port=$3,image_ref=$4,environment=$5 WHERE id=$1`, id, host, port, image, environment)
	return err
}

func (s *PostgresStore) SetContainerID(ctx context.Context, deploymentID, containerID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE deployments SET container_id=$1 WHERE id=$2`, containerID, deploymentID)
	return err
}

func (s *PostgresStore) AppendLog(ctx context.Context, deploymentID, stream, message string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT id FROM deployments WHERE id=$1 FOR UPDATE`, deploymentID); err != nil {
		return err
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence_no),0)+1 FROM deployment_logs WHERE deployment_id=$1`, deploymentID).Scan(&seq); err != nil {
		return err
	}
	if seq > maxDeploymentLogs {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO deployment_logs (deployment_id,stream,sequence_no,message) VALUES ($1,$2,$3,$4)`, deploymentID, stream, seq, boundedLog(message, seq)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) Logs(ctx context.Context, deploymentID string) ([]Log, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT deployment_id,sequence_no,stream,message,created_at FROM deployment_logs WHERE deployment_id=$1 ORDER BY sequence_no`, deploymentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	logs := make([]Log, 0)
	for rows.Next() {
		var logEntry Log
		if err := rows.Scan(&logEntry.DeploymentID, &logEntry.SequenceNo, &logEntry.Stream, &logEntry.Message, &logEntry.CreatedAt); err != nil {
			return nil, err
		}
		logs = append(logs, logEntry)
	}
	return logs, rows.Err()
}

func (s *PostgresStore) LogWriter(deploymentID string) io.Writer {
	return postgresLogWriter{store: s, deploymentID: deploymentID}
}

func (s *PostgresStore) AppendMetric(ctx context.Context, deploymentID string, metric Metric) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO deployment_metrics (deployment_id,cpu_percent,memory_bytes,memory_limit_bytes,uptime_seconds,healthy,sampled_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`, deploymentID, metric.CPUPercent, metric.MemoryBytes, metric.MemoryLimitBytes, metric.UptimeSeconds, metric.Healthy, metric.SampledAt)
	return err
}

func (s *PostgresStore) Metrics(ctx context.Context, ownerID, projectID string, limit int) ([]Metric, error) {
	if _, err := s.GetProject(ctx, ownerID, projectID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.deployment_id,m.cpu_percent,m.memory_bytes,m.memory_limit_bytes,m.uptime_seconds,m.healthy,m.sampled_at FROM deployment_metrics m JOIN deployments d ON d.id=m.deployment_id JOIN projects p ON p.id=d.project_id WHERE p.id=$1 AND p.owner_id=$2 ORDER BY m.sampled_at DESC LIMIT $3`, projectID, ownerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	metrics := make([]Metric, 0)
	for rows.Next() {
		var metric Metric
		if err := rows.Scan(&metric.DeploymentID, &metric.CPUPercent, &metric.MemoryBytes, &metric.MemoryLimitBytes, &metric.UptimeSeconds, &metric.Healthy, &metric.SampledAt); err != nil {
			return nil, err
		}
		metrics = append(metrics, metric)
	}
	return metrics, rows.Err()
}

type postgresLogWriter struct {
	store        *PostgresStore
	deploymentID string
}

func (w postgresLogWriter) Write(data []byte) (int, error) {
	message := strings.TrimRight(string(data), "\n")
	if message == "" {
		return len(data), nil
	}
	if err := w.store.AppendLog(context.Background(), w.deploymentID, "stdout", message); err != nil {
		return 0, err
	}
	return len(data), nil
}

type rowScanner interface{ Scan(...any) error }

func scanProject(row rowScanner, project *Project) error {
	var secret []byte
	if err := row.Scan(&project.ID, &project.Name, &project.Slug, &project.RepositoryID, &project.RepositoryFullName, &project.Branch, &project.Domain, &project.HealthPath, &secret, &project.CreatedAt, &project.OwnerID, &project.Environment, &project.Deleting, &project.ActiveDeploymentID); err != nil {
		return err
	}
	project.WebhookSecret = string(secret)
	return nil
}
func scanDeployment(row rowScanner, deployment *Deployment) error {
	return row.Scan(&deployment.ID, &deployment.ProjectID, &deployment.CommitSHA, &deployment.SourceEventID, &deployment.Status, &deployment.ImageRef, &deployment.ContainerID, &deployment.FailureCode, &deployment.FailureMessage, &deployment.CreatedAt, &deployment.StartedAt, &deployment.FinishedAt, &deployment.RuntimeHost, &deployment.RuntimePort, &deployment.Environment)
}
