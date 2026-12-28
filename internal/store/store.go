package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/deployments"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$`)
var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var repositoryNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var baseDomainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

func validateProject(name, baseDomain, repository string, repositoryID int64, branch, healthPath string) error {
	if len(strings.TrimSpace(name)) > 80 || !repositoryNamePattern.MatchString(repository) || repositoryID <= 0 {
		return errors.New("invalid project name or GitHub repository")
	}
	if !baseDomainPattern.MatchString(baseDomain) || strings.Contains(baseDomain, "..") || !strings.Contains(baseDomain, ".") {
		return errors.New("invalid base domain")
	}
	if len(branch) > 255 || strings.ContainsAny(branch, "\r\n\t ") || len(healthPath) > 2048 || strings.ContainsAny(healthPath, "\r\n\t ") {
		return errors.New("invalid branch or health path")
	}
	return nil
}

// Store is the local foundation store. Its method surface is deliberately
// database-shaped so the PostgreSQL adapter can replace it without changing
// the HTTP layer. The SQL schema is in migrations/001_initial_schema.sql.
type Store struct {
	runtimeLogs map[string]string
	mu          sync.RWMutex
	projects    map[string]Project
	users       map[int64]User
	deployments map[string]Deployment
	jobs        map[string]Job
	logs        map[string][]Log
	metrics     map[string][]Metric
	events      map[string]struct{}
	oauthTokens map[string][]byte
	sessions    map[string]SessionRecord
}

func New() *Store {
	return &Store{projects: make(map[string]Project), users: make(map[int64]User), deployments: make(map[string]Deployment), jobs: make(map[string]Job), logs: make(map[string][]Log), metrics: make(map[string][]Metric), events: make(map[string]struct{}), oauthTokens: make(map[string][]byte), sessions: make(map[string]SessionRecord)}
}

// Open currently returns the local store. The database URL is accepted now so
// the application configuration and startup flow remain stable when the
// PostgreSQL adapter is enabled.
func Open(_ string) (*Store, error) { return New(), nil }

func (s *Store) Close() error               { return nil }
func (s *Store) Ping(context.Context) error { return nil }

func (s *Store) Migrate(_ context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("migration file %s is unavailable: %w", path, err)
	}
	return nil
}

func (s *Store) UpsertGitHubUser(_ context.Context, githubUserID int64, login, avatarURL string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.users[githubUserID]
	if !ok {
		user = User{ID: newID(), GitHubUserID: githubUserID}
	}
	user.Login, user.AvatarURL = login, avatarURL
	s.users[githubUserID] = user
	return user, nil
}

func (s *Store) UpsertOAuthToken(_ context.Context, userID string, ciphertext []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.oauthTokens[userID] = append([]byte(nil), ciphertext...)
	return nil
}

func (s *Store) GetOAuthToken(_ context.Context, userID string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	token, ok := s.oauthTokens[userID]
	if !ok {
		return nil, errors.New("oauth token not found")
	}
	return append([]byte(nil), token...), nil
}

func (s *Store) CreateSession(_ context.Context, userID, tokenHash string, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[tokenHash] = SessionRecord{UserID: userID, TokenHash: tokenHash, ExpiresAt: expiresAt}
	return nil
}

func (s *Store) GetSession(_ context.Context, tokenHash string) (SessionRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	session, ok := s.sessions[tokenHash]
	if !ok || time.Now().After(session.ExpiresAt) {
		return SessionRecord{}, errors.New("session not found")
	}
	return session, nil
}

func (s *Store) DeleteSession(_ context.Context, tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, tokenHash)
	return nil
}

func (s *Store) CreateProject(_ context.Context, ownerID, baseDomain, name string, repositoryID int64, repositoryFullName, branch, healthPath string) (Project, error) {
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

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.projects {
		if existing.Domain == slug+"."+baseDomain {
			return Project{}, errors.New("project already exists")
		}
	}
	project := Project{ID: newID(), OwnerID: ownerID, Name: strings.TrimSpace(name), Slug: slug, RepositoryID: repositoryID, RepositoryFullName: repositoryFullName, Branch: branch, Domain: slug + "." + baseDomain, HealthPath: healthPath, WebhookSecret: newWebhookSecret(), CreatedAt: time.Now().UTC()}
	s.projects[project.ID] = project
	return project, nil
}

func (s *Store) ListProjects(_ context.Context, ownerID string) ([]Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	projects := make([]Project, 0)
	for _, project := range s.projects {
		if project.OwnerID == ownerID {
			projects = append(projects, project)
		}
	}
	return projects, nil
}

func (s *Store) GetProject(_ context.Context, ownerID, projectID string) (Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	project, ok := s.projects[projectID]
	if !ok || project.OwnerID != ownerID {
		return Project{}, ErrNotFound
	}
	return project, nil
}

func (s *Store) GetProjectByID(_ context.Context, projectID string) (Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	project, ok := s.projects[projectID]
	if !ok {
		return Project{}, ErrNotFound
	}
	return project, nil
}

func (s *Store) GetProjectBySlug(_ context.Context, slug string) (Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, project := range s.projects {
		if project.Slug == slug {
			return project, nil
		}
	}
	return Project{}, ErrNotFound
}

func (s *Store) GetDeploymentByID(_ context.Context, deploymentID string) (Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	deployment, ok := s.deployments[deploymentID]
	if !ok {
		return Deployment{}, ErrNotFound
	}
	return deployment, nil
}

func (s *Store) CreateDeployment(ctx context.Context, ownerID, projectID, commitSHA, sourceEventID string) (Deployment, error) {
	if sourceEventID == "" || len(sourceEventID) > 255 {
		return Deployment{}, errors.New("invalid source event ID")
	}
	if !commitPattern.MatchString(commitSHA) {
		return Deployment{}, errors.New("commit_sha must be a 40-character lowercase SHA")
	}
	project, err := s.GetProject(ctx, ownerID, projectID)
	if err != nil {
		return Deployment{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.projects[projectID].ID == "" || s.projects[projectID].Deleting {
		return Deployment{}, ErrConflict
	}
	eventKey := project.ID + ":" + sourceEventID
	if _, exists := s.events[eventKey]; exists {
		return Deployment{}, ErrDuplicateEvent
	}
	now := time.Now().UTC()
	deployment := Deployment{ID: newID(), ProjectID: project.ID, CommitSHA: commitSHA, SourceEventID: sourceEventID, Status: "queued", CreatedAt: now}
	s.events[eventKey] = struct{}{}
	s.deployments[deployment.ID] = deployment
	job := Job{ID: newID(), DeploymentID: deployment.ID, Status: "queued", CreatedAt: now}
	job.AvailableAt = now
	s.jobs[job.ID] = job
	return deployment, nil
}

func (s *Store) GetDeployment(_ context.Context, ownerID, deploymentID string) (Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	deployment, ok := s.deployments[deploymentID]
	if !ok {
		return Deployment{}, ErrNotFound
	}
	project, ok := s.projects[deployment.ProjectID]
	if !ok || project.OwnerID != ownerID {
		return Deployment{}, ErrNotFound
	}
	return deployment, nil
}

func (s *Store) ListDeployments(_ context.Context, ownerID, projectID string) ([]Deployment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	project, ok := s.projects[projectID]
	if !ok || project.OwnerID != ownerID {
		return nil, ErrNotFound
	}
	deploymentsList := make([]Deployment, 0)
	for _, deployment := range s.deployments {
		if deployment.ProjectID == projectID {
			deploymentsList = append(deploymentsList, deployment)
		}
	}
	sort.Slice(deploymentsList, func(i, j int) bool { return deploymentsList[i].CreatedAt.After(deploymentsList[j].CreatedAt) })
	return deploymentsList, nil
}

func (s *Store) RequestRollback(ctx context.Context, ownerID, deploymentID string) (Deployment, error) {
	target, err := s.GetDeployment(ctx, ownerID, deploymentID)
	if err != nil {
		return Deployment{}, err
	}
	if target.Status != "promoted" && target.Status != "superseded" && target.Status != "rolled_back" {
		return Deployment{}, errors.New("only a successful deployment can be rolled back")
	}
	return s.CreateDeployment(ctx, ownerID, target.ProjectID, target.CommitSHA, "rollback-"+target.ID+"-"+newID())
}

func (s *Store) CancelDeployment(_ context.Context, ownerID, deploymentID string) (Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deployment, ok := s.deployments[deploymentID]
	if !ok {
		return Deployment{}, ErrNotFound
	}
	project, ok := s.projects[deployment.ProjectID]
	if !ok || project.OwnerID != ownerID {
		return Deployment{}, ErrNotFound
	}
	if !deployments.CanTransition(deployments.Status(deployment.Status), deployments.Cancelled) {
		return Deployment{}, ErrConflict
	}
	if _, err := deployments.Transition(deployments.Status(deployment.Status), deployments.Cancelled); err != nil {
		return Deployment{}, err
	}
	deployment.Status = string(deployments.Cancelled)
	now := time.Now().UTC()
	deployment.FinishedAt = &now
	s.deployments[deploymentID] = deployment
	for id, job := range s.jobs {
		if job.DeploymentID == deploymentID && (job.Status == "queued" || job.Status == "leased") {
			job.Status = "dead"
			job.LeaseUntil = nil
			s.jobs[id] = job
		}
	}
	return deployment, nil
}

func (s *Store) ClaimNextJob(_ context.Context, lease time.Duration) (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for id, job := range s.jobs {
		if job.Status == "queued" && job.AvailableAt.After(now) {
			continue
		}
		if job.Status != "queued" && !(job.Status == "leased" && job.LeaseUntil != nil && job.LeaseUntil.Before(now)) {
			continue
		}
		blocked := false
		for _, other := range s.jobs {
			if other.ID != job.ID && other.Status == "leased" && other.LeaseUntil != nil && other.LeaseUntil.After(now) && s.deployments[other.DeploymentID].ProjectID == s.deployments[job.DeploymentID].ProjectID {
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}
		job.Status = "leased"
		job.Attempts++
		until := now.Add(lease)
		job.LeaseUntil = &until
		s.jobs[id] = job
		return job, true
	}
	return Job{}, false
}

func (s *Store) RetryJob(_ context.Context, jobID, message string, delay time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok {
		return ErrNotFound
	}
	if job.Status == "dead" {
		return ErrConflict
	}
	job.Status = "queued"
	job.LeaseUntil = nil
	job.AvailableAt = time.Now().UTC().Add(delay)
	job.LastError = &message
	s.jobs[jobID] = job
	return nil
}

func (s *Store) CompleteJob(_ context.Context, jobID string, failed bool, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok {
		return ErrNotFound
	}
	if failed {
		job.Status = "dead"
	} else {
		job.Status = "done"
	}
	job.LeaseUntil = nil
	if message != "" {
		job.LastError = &message
	}
	s.jobs[jobID] = job
	return nil
}

func (s *Store) UpdateDeploymentStatus(_ context.Context, deploymentID, nextStatus, failureCode, failureMessage string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	deployment, ok := s.deployments[deploymentID]
	if !ok {
		return ErrNotFound
	}
	if _, err := deployments.Transition(deployments.Status(deployment.Status), deployments.Status(nextStatus)); err != nil {
		return err
	}
	deployment.Status = nextStatus
	now := time.Now().UTC()
	if deployment.StartedAt == nil && nextStatus != "queued" {
		deployment.StartedAt = &now
	}
	if nextStatus == "promoted" || nextStatus == "failed" || nextStatus == "cancelled" || nextStatus == "superseded" {
		deployment.FinishedAt = &now
	}
	if failureCode != "" {
		deployment.FailureCode = &failureCode
	}
	if failureMessage != "" {
		deployment.FailureMessage = &failureMessage
	}
	s.deployments[deploymentID] = deployment
	if nextStatus == "promoted" {
		project, ok := s.projects[deployment.ProjectID]
		if ok {
			for id, previous := range s.deployments {
				if id != deploymentID && previous.ProjectID == deployment.ProjectID && previous.Status == "promoted" {
					previous.Status = "superseded"
					previous.FinishedAt = &now
					s.deployments[id] = previous
				}
			}
			activeID := deployment.ID
			project.ActiveDeploymentID = &activeID
			s.projects[project.ID] = project
		}
	}
	return nil
}

func (s *Store) SetContainerID(_ context.Context, deploymentID, containerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	deployment, ok := s.deployments[deploymentID]
	if !ok {
		return ErrNotFound
	}
	deployment.ContainerID = &containerID
	s.deployments[deploymentID] = deployment
	return nil
}

func (s *Store) SetDeploymentEndpoint(_ context.Context, id, host string, port int, image string, environment []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.deployments[id]
	if !ok {
		return ErrNotFound
	}
	d.RuntimeHost, d.RuntimePort = host, port
	d.ImageRef = &image
	d.Environment = environment
	s.deployments[id] = d
	return nil
}

func (s *Store) ListAllProjects(_ context.Context) ([]Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Project, 0, len(s.projects))
	for _, p := range s.projects {
		result = append(result, p)
	}
	return result, nil
}

func (s *Store) AppendLog(_ context.Context, deploymentID, stream, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.deployments[deploymentID]; !ok {
		return ErrNotFound
	}
	sequence := int64(len(s.logs[deploymentID]) + 1)
	if sequence > maxDeploymentLogs {
		return nil
	}
	message = boundedLog(message, sequence)
	s.logs[deploymentID] = append(s.logs[deploymentID], Log{DeploymentID: deploymentID, SequenceNo: sequence, Stream: stream, Message: message, CreatedAt: time.Now().UTC()})
	return nil
}

func (s *Store) Logs(_ context.Context, deploymentID string) ([]Log, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.deployments[deploymentID]; !ok {
		return nil, ErrNotFound
	}
	result := append([]Log(nil), s.logs[deploymentID]...)
	return result, nil
}

type logWriter struct {
	store        *Store
	deploymentID string
}

func (w logWriter) Write(data []byte) (int, error) {
	message := strings.TrimRight(string(data), "\n")
	if message == "" {
		return len(data), nil
	}
	if err := w.store.AppendLog(context.Background(), w.deploymentID, "stdout", message); err != nil {
		return 0, err
	}
	return len(data), nil
}

func (s *Store) LogWriter(deploymentID string) io.Writer {
	return logWriter{store: s, deploymentID: deploymentID}
}

func (s *Store) AppendMetric(_ context.Context, deploymentID string, metric Metric) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.deployments[deploymentID]; !ok {
		return ErrNotFound
	}
	metric.DeploymentID = deploymentID
	s.metrics[deploymentID] = append(s.metrics[deploymentID], metric)
	return nil
}

func (s *Store) Metrics(_ context.Context, ownerID, projectID string, limit int) ([]Metric, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	project, ok := s.projects[projectID]
	if !ok || project.OwnerID != ownerID {
		return nil, ErrNotFound
	}
	result := make([]Metric, 0)
	for deploymentID, values := range s.metrics {
		deployment := s.deployments[deploymentID]
		if deployment.ProjectID == projectID {
			result = append(result, values...)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].SampledAt.After(result[j].SampledAt) })
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

var ErrNotFound = errors.New("not found")
var ErrDuplicateEvent = errors.New("webhook event already processed")
var ErrConflict = errors.New("operation conflicts with current deployment state")

func makeSlug(name string) string {
	value := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	previousDash := false
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			previousDash = false
			continue
		}
		if !previousDash && b.Len() > 0 {
			b.WriteByte('-')
			previousDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func newID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		panic(err)
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:16])
}

func newWebhookSecret() string {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		panic(err)
	}
	hash := sha256.Sum256(bytes)
	return fmt.Sprintf("%x", hash[:])
}
