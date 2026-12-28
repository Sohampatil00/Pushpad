package runtime

import (
	"context"
	"io"

	"github.com/Sohampatil00/Pushpad/internal/runner"
)

// Runtime is the platform boundary used by the deployment service. Implementations
// may run locally with Docker or remotely through Kubernetes.
type Runtime interface {
	BuildWithLogs(context.Context, runner.BuildOptions, io.Writer) error
	Start(context.Context, runner.RunOptions) (string, []byte, error)
}

// SourceIndependentRuntime builds from the repository metadata in BuildOptions
// and does not need a host-side checkout. Kubernetes uses this for Kaniko Jobs.
type SourceIndependentRuntime interface {
	Runtime
	RequiresCheckout() bool
}

type CleanupRuntime interface {
	Runtime
	Cleanup(context.Context, runner.RunOptions, string) error
}

type EndpointRuntime interface {
	Runtime
	Endpoint(context.Context, runner.RunOptions, string) (string, int, error)
}
