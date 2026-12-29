package store

import "time"

type Project struct {
	ReadOnly           bool      `json:"read_only,omitempty"`
	Environment        []byte    `json:"-"`
	Deleting           bool      `json:"deleting,omitempty"`
	ID                 string    `json:"id"`
	OwnerID            string    `json:"-"`
	Name               string    `json:"name"`
	Slug               string    `json:"slug"`
	RepositoryID       int64     `json:"repository_id"`
	RepositoryFullName string    `json:"repository_full_name"`
	Branch             string    `json:"branch"`
	Domain             string    `json:"domain"`
	HealthPath         string    `json:"health_path"`
	WebhookSecret      string    `json:"-"`
	ActiveDeploymentID *string   `json:"active_deployment_id"`
	CreatedAt          time.Time `json:"created_at"`
}

type User struct {
	ID           string `json:"id"`
	GitHubUserID int64  `json:"github_user_id"`
	Login        string `json:"login"`
	AvatarURL    string `json:"avatar_url"`
}

type SessionRecord struct {
	UserID    string
	TokenHash string
	ExpiresAt time.Time
}

type Deployment struct {
	Environment    []byte     `json:"-"`
	ID             string     `json:"id"`
	ProjectID      string     `json:"project_id"`
	CommitSHA      string     `json:"commit_sha"`
	SourceEventID  string     `json:"source_event_id"`
	Status         string     `json:"status"`
	ImageRef       *string    `json:"image_ref"`
	ContainerID    *string    `json:"container_id"`
	RuntimeHost    string     `json:"runtime_host,omitempty"`
	RuntimePort    int        `json:"runtime_port,omitempty"`
	FailureCode    *string    `json:"failure_code,omitempty"`
	FailureMessage *string    `json:"failure_message,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
}

type Job struct {
	ID           string     `json:"id"`
	DeploymentID string     `json:"deployment_id"`
	Status       string     `json:"status"`
	Attempts     int        `json:"attempts"`
	LeaseUntil   *time.Time `json:"lease_until,omitempty"`
	LastError    *string    `json:"last_error,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	AvailableAt  time.Time  `json:"available_at"`
}

type Log struct {
	DeploymentID string    `json:"deployment_id"`
	SequenceNo   int64     `json:"sequence_no"`
	Stream       string    `json:"stream"`
	Message      string    `json:"message"`
	CreatedAt    time.Time `json:"created_at"`
}

type Metric struct {
	DeploymentID     string    `json:"deployment_id"`
	CPUPercent       float64   `json:"cpu_percent"`
	MemoryBytes      int64     `json:"memory_bytes"`
	MemoryLimitBytes int64     `json:"memory_limit_bytes"`
	UptimeSeconds    int64     `json:"uptime_seconds"`
	Healthy          bool      `json:"healthy"`
	SampledAt        time.Time `json:"sampled_at"`
}
