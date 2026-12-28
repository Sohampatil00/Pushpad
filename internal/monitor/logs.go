package monitor

import (
	"context"
	"github.com/Sohampatil00/Pushpad/internal/auth"
	"github.com/Sohampatil00/Pushpad/internal/security"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"os/exec"
	"strings"
	"time"
)

type limitedOutput struct{ strings.Builder }

func (b *limitedOutput) Write(p []byte) (int, error) {
	n := min(len(p), 262144-b.Len())
	b.Builder.Write(p[:n])
	return len(p), nil
}
func LogCollector(repo store.Repository, vault *auth.Service, runtime, namespace string) func(context.Context, store.Project, store.Deployment) error {
	return func(ctx context.Context, p store.Project, d store.Deployment) error {
		if d.ContainerID == nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", "logs", "--tail", "200", "--timestamps", *d.ContainerID)
		if runtime == "kubernetes" {
			cmd = exec.CommandContext(ctx, "kubectl", "logs", "deployment/"+*d.ContainerID, "-n", namespace, "--tail=200", "--timestamps")
		}
		var out limitedOutput
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Run(); err != nil {
			return err
		}
		env, err := vault.OpenEnvironment(p.ID, d.Environment)
		if err != nil {
			return err
		}
		value := strings.ReplaceAll(out.String(), "\x00", "")
		for _, v := range env {
			if v != "" {
				value = strings.ReplaceAll(value, v, "[REDACTED]")
			}
		}
		var safe strings.Builder
		_, err = (security.RedactingWriter{Destination: &safe}).Write([]byte(strings.ToValidUTF8(value, "�")))
		if err != nil {
			return err
		}
		return repo.SaveRuntimeLogs(ctx, d.ID, safe.String())
	}
}
