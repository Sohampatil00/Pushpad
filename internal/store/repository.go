package store

import (
	"context"
	"io"
	"time"
)

type Repository interface {
	RuntimeLogs(context.Context, string) (string, error)
	SaveRuntimeLogs(context.Context, string, string) error
	SaveSettings(context.Context, Project) error
	FinishDelete(context.Context, string) error
	Close() error
	Ping(context.Context) error
	Migrate(context.Context, string) error
	UpsertGitHubUser(context.Context, int64, string, string) (User, error)
	UpsertOAuthToken(context.Context, string, []byte) error
	GetOAuthToken(context.Context, string) ([]byte, error)
	CreateSession(context.Context, string, string, time.Time) error
	GetSession(context.Context, string) (SessionRecord, error)
	DeleteSession(context.Context, string) error
	CreateProject(context.Context, string, string, string, int64, string, string, string) (Project, error)
	ListProjects(context.Context, string) ([]Project, error)
	ListAllProjects(context.Context) ([]Project, error)
	GetProject(context.Context, string, string) (Project, error)
	GetProjectByID(context.Context, string) (Project, error)
	GetProjectBySlug(context.Context, string) (Project, error)
	CreateDeployment(context.Context, string, string, string, string) (Deployment, error)
	ListDeployments(context.Context, string, string) ([]Deployment, error)
	RequestRollback(context.Context, string, string) (Deployment, error)
	CancelDeployment(context.Context, string, string) (Deployment, error)
	GetDeployment(context.Context, string, string) (Deployment, error)
	GetDeploymentByID(context.Context, string) (Deployment, error)
	ClaimNextJob(context.Context, time.Duration) (Job, bool)
	RetryJob(context.Context, string, string, time.Duration) error
	CompleteJob(context.Context, string, bool, string) error
	UpdateDeploymentStatus(context.Context, string, string, string, string) error
	SetContainerID(context.Context, string, string) error
	SetDeploymentEndpoint(context.Context, string, string, int, string, []byte) error
	AppendLog(context.Context, string, string, string) error
	Logs(context.Context, string) ([]Log, error)
	LogWriter(string) io.Writer
	AppendMetric(context.Context, string, Metric) error
	Metrics(context.Context, string, string, int) ([]Metric, error)
}
