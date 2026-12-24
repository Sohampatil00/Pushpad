package kubernetes

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

var namePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

type DeploymentSpec struct {
	Namespace     string
	Name          string
	Image         string
	ProjectID     string
	DeploymentID  string
	ContainerPort int
	CPURequest    string
	CPULimit      string
	MemoryRequest string
	MemoryLimit   string
	HealthPath    string
}

type Executor func(context.Context, string, ...string) ([]byte, error)
type ManifestExecutor func(context.Context, string) ([]byte, error)

type Adapter struct {
	Exec      Executor
	ApplyExec ManifestExecutor
}

func New() *Adapter {
	return &Adapter{Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}}
}

func GenerateDeployment(spec DeploymentSpec) (string, error) {
	if err := validateName(spec.Namespace, "namespace"); err != nil {
		return "", err
	}
	if err := validateName(spec.Name, "deployment name"); err != nil {
		return "", err
	}
	if spec.Image == "" || strings.ContainsAny(spec.Image, "\n\r") {
		return "", fmt.Errorf("invalid image")
	}
	if spec.ContainerPort < 1 || spec.ContainerPort > 65535 {
		return "", fmt.Errorf("invalid container port")
	}
	if spec.HealthPath == "" || !strings.HasPrefix(spec.HealthPath, "/") {
		return "", fmt.Errorf("health path must start with /")
	}
	return fmt.Sprintf(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: %s
  namespace: %s
  labels:
    app.kubernetes.io/name: %s
    io.pushpad/project-id: %s
    io.pushpad/deployment-id: %s
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: %s
  template:
    metadata:
      labels:
        app.kubernetes.io/name: %s
        io.pushpad/project-id: %s
        io.pushpad/deployment-id: %s
    spec:
      securityContext:
        runAsNonRoot: true
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: app
          image: %s
          ports:
            - name: http
              containerPort: %d
          resources:
            requests:
              cpu: %s
              memory: %s
            limits:
              cpu: %s
              memory: %s
          readinessProbe:
            httpGet:
              path: %s
              port: http
            initialDelaySeconds: 2
            periodSeconds: 5
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
---
apiVersion: v1
kind: Service
metadata:
  name: %s
  namespace: %s
  labels:
    io.pushpad/project-id: %s
    io.pushpad/deployment-id: %s
spec:
  selector:
    app.kubernetes.io/name: %s
  ports:
    - name: http
      port: %d
      targetPort: http
`, spec.Name, spec.Namespace, spec.Name, spec.ProjectID, spec.DeploymentID, spec.Name, spec.Name, spec.ProjectID, spec.DeploymentID, spec.Image, spec.ContainerPort, spec.CPURequest, spec.MemoryRequest, spec.CPULimit, spec.MemoryLimit, spec.HealthPath, spec.Name, spec.Namespace, spec.ProjectID, spec.DeploymentID, spec.Name, spec.ContainerPort), nil
}

func (a *Adapter) Apply(ctx context.Context, manifest string) error {
	if a.ApplyExec != nil {
		_, err := a.ApplyExec(ctx, manifest)
		return err
	}
	command := exec.CommandContext(ctx, "kubectl", "apply", "-f", "-")
	command.Stdin = strings.NewReader(manifest)
	_, err := command.CombinedOutput()
	return err
}

func (a *Adapter) DeleteDeployment(ctx context.Context, namespace, name string) error {
	if err := validateName(namespace, "namespace"); err != nil {
		return err
	}
	if err := validateName(name, "deployment name"); err != nil {
		return err
	}
	_, err := a.Exec(ctx, "kubectl", "delete", "deployment", name, "-n", namespace, "--ignore-not-found=true")
	return err
}

func validateName(value, field string) error {
	if len(value) < 1 || len(value) > 63 || !namePattern.MatchString(value) {
		return fmt.Errorf("invalid %s", field)
	}
	return nil
}
