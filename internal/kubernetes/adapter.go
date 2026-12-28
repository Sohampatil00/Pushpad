package kubernetes

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"

	"github.com/Sohampatil00/Pushpad/internal/runner"
)

var namePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
var ingressDomainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$`)

type DeploymentSpec struct {
	Namespace           string
	Name                string
	Image               string
	ProjectID           string
	DeploymentID        string
	ContainerPort       int
	CPURequest          string
	CPULimit            string
	MemoryRequest       string
	MemoryLimit         string
	HealthPath          string
	ImagePullSecretName string
}

type Executor func(context.Context, string, ...string) ([]byte, error)
type ManifestExecutor func(context.Context, string) ([]byte, error)
type StreamExecutor func(context.Context, io.Writer, string, ...string) error
type IngressApplyExecutor func(context.Context, string) error

type Adapter struct {
	Exec               Executor
	ApplyExec          ManifestExecutor
	StreamExec         StreamExecutor
	Namespace          string
	GitHubSecretName   string
	RegistrySecretName string
}

func New() *Adapter {
	return &Adapter{Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}, Namespace: "default"}
}

// RequiresCheckout tells the deployment flow that the build system obtains its
// own source. Kaniko clones the pinned public GitHub repository in a build Job.
func (a *Adapter) RequiresCheckout() bool { return false }

// BuildWithLogs creates a short-lived Kaniko Job. The Job clones the exact
// commit into an emptyDir and pushes the resulting image to the configured
// registry. This keeps Docker out of the worker host when Kubernetes is used.
func (a *Adapter) BuildWithLogs(ctx context.Context, options runner.BuildOptions, logs io.Writer) error {
	if err := validateBuildOptions(options); err != nil {
		return err
	}
	namespace := a.Namespace
	if namespace == "" {
		namespace = "default"
	}
	jobName := "pushpad-build-" + options.DeploymentID
	manifest, err := GenerateBuildJob(BuildSpec{
		Namespace: namespace, Name: jobName, RepositoryFullName: options.RepositoryFullName,
		CommitSHA: options.CommitSHA, ImageRef: options.ImageRef, GitHubSecretName: a.GitHubSecretName, RegistrySecretName: a.RegistrySecretName,
	})
	if err != nil {
		return err
	}
	if err := a.Apply(ctx, manifest); err != nil {
		return fmt.Errorf("apply build job: %w", err)
	}
	stream := a.StreamExec
	if stream == nil {
		stream = func(ctx context.Context, output io.Writer, name string, args ...string) error {
			command := exec.CommandContext(ctx, name, args...)
			command.Stdout = output
			command.Stderr = output
			return command.Run()
		}
	}
	if err := stream(ctx, logs, "kubectl", "logs", "job/"+jobName, "-n", namespace, "-c", "kaniko", "--pod-running-timeout=5m", "--follow"); err != nil {
		return fmt.Errorf("stream build job logs: %w", err)
	}
	if _, err := a.Exec(ctx, "kubectl", "wait", "--for=condition=complete", "job/"+jobName, "-n", namespace, "--timeout=15m"); err != nil {
		return fmt.Errorf("wait for build job: %w", err)
	}
	return nil
}

// Start applies the application Deployment and Service and waits for the
// Deployment to become available before returning to the deployment flow.
func (a *Adapter) Start(ctx context.Context, options runner.RunOptions) (string, []byte, error) {
	if err := validateValue(options.ImageRef, "image reference"); err != nil {
		return "", nil, err
	}
	if err := validateName(options.ContainerName, "deployment name"); err != nil {
		return "", nil, err
	}
	namespace := a.Namespace
	if namespace == "" {
		namespace = "default"
	}
	manifest, err := GenerateDeployment(DeploymentSpec{
		Namespace: namespace, Name: options.ContainerName, Image: options.ImageRef,
		ProjectID: options.ProjectID, DeploymentID: options.DeploymentID,
		ContainerPort: options.ContainerPort, CPURequest: options.CPU, CPULimit: options.CPU,
		MemoryRequest: options.Memory, MemoryLimit: options.Memory, HealthPath: options.HealthPath,
		ImagePullSecretName: a.RegistrySecretName,
	})
	if err != nil {
		return "", nil, err
	}
	if len(options.Environment) > 0 {
		secret := options.ContainerName + "-env"
		payload, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": secret, "namespace": namespace, "labels": map[string]string{"io.pushpad/deployment-id": options.DeploymentID}}, "stringData": options.Environment})
		if err := a.Apply(ctx, string(payload)); err != nil {
			return "", nil, fmt.Errorf("apply environment secret failed")
		}
		manifest = strings.Replace(manifest, "        - name: app\n", "        - name: app\n          envFrom:\n            - secretRef:\n                name: "+secret+"\n", 1)
	}
	if err := a.Apply(ctx, manifest); err != nil {
		return "", nil, fmt.Errorf("apply application: %w", err)
	}
	output, err := a.Exec(ctx, "kubectl", "wait", "--for=condition=available", "deployment/"+options.ContainerName, "-n", namespace, "--timeout=2m")
	return options.ContainerName, output, err
}

func (a *Adapter) Cleanup(ctx context.Context, options runner.RunOptions, containerID string) error {
	name := containerID
	if name == "" {
		name = options.ContainerName
	}
	namespace := a.Namespace
	if namespace == "" {
		namespace = "default"
	}
	if err := validateName(name, "deployment name"); err != nil {
		return err
	}
	if name != "pushpad-"+options.DeploymentID {
		return fmt.Errorf("deployment identity mismatch")
	}
	_, err := a.Exec(ctx, "kubectl", "delete", "deployment,service,secret", "-l", "io.pushpad/deployment-id="+options.DeploymentID, "-n", namespace, "--ignore-not-found=true")
	_, jobErr := a.Exec(ctx, "kubectl", "delete", "job", "-l", "io.pushpad/deployment-id=pushpad-build-"+options.DeploymentID, "-n", namespace, "--ignore-not-found=true")
	if err == nil {
		err = jobErr
	}

	return err
}
func (r *IngressRouter) Remove(ctx context.Context, domain string) error {
	name := fmt.Sprintf("pushpad-%x", sha256.Sum256([]byte(domain)))[:48]
	return exec.CommandContext(ctx, "kubectl", "delete", "ingress", name, "-n", r.Namespace, "--ignore-not-found=true").Run()
}

type BuildSpec struct {
	Namespace          string
	Name               string
	RepositoryFullName string
	CommitSHA          string
	ImageRef           string
	GitHubSecretName   string
	RegistrySecretName string
}

func GenerateBuildJob(spec BuildSpec) (string, error) {
	if err := validateName(spec.Namespace, "namespace"); err != nil {
		return "", err
	}
	if err := validateName(spec.Name, "job name"); err != nil {
		return "", err
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`).MatchString(spec.RepositoryFullName) {
		return "", fmt.Errorf("invalid repository")
	}
	if !regexp.MustCompile(`^[0-9a-fA-F]{40}$`).MatchString(spec.CommitSHA) {
		return "", fmt.Errorf("invalid commit SHA")
	}
	if err := validateValue(spec.ImageRef, "image reference"); err != nil {
		return "", err
	}
	manifest := fmt.Sprintf(`apiVersion: batch/v1
kind: Job
metadata:
  name: %s
  namespace: %s
  labels:
    app.kubernetes.io/name: pushpad-build
    io.pushpad/deployment-id: %s
spec:
  ttlSecondsAfterFinished: 86400
  backoffLimit: 0
  template:
    metadata:
      labels:
        app.kubernetes.io/name: pushpad-build
    spec:
      restartPolicy: Never
      automountServiceAccountToken: false
      securityContext:
        seccompProfile:
          type: RuntimeDefault
      volumes:
        - name: workspace
          emptyDir:
            sizeLimit: 2Gi
      initContainers:
        - name: checkout
          image: alpine/git:2.47.2
          command: ["/bin/sh", "-c"]
          args: ["git clone --no-checkout --depth=1 https://github.com/%s.git /workspace && cd /workspace && git fetch --depth=1 origin %s && git checkout --detach %s && rm -rf /workspace/.git"]
          volumeMounts:
            - name: workspace
              mountPath: /workspace
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
          resources:
            limits:
              cpu: "1"
              memory: 512Mi
      containers:
        - name: kaniko
          image: gcr.io/kaniko-project/executor:v1.23.2
          args: ["--context=dir:///workspace", "--dockerfile=/workspace/Dockerfile", "--destination=%s", "--snapshot-mode=redo", "--use-new-run"]
          volumeMounts:
            - name: workspace
              mountPath: /workspace
          securityContext:
            allowPrivilegeEscalation: false
          resources:
            limits:
              cpu: "2"
              memory: 2Gi
`, spec.Name, spec.Namespace, spec.Name, spec.RepositoryFullName, spec.CommitSHA, spec.CommitSHA, spec.ImageRef)
	if spec.GitHubSecretName != "" {
		if err := validateName(spec.GitHubSecretName, "GitHub secret name"); err != nil {
			return "", err
		}
		manifest = strings.Replace(manifest, `git clone --no-checkout`, `git -c http.extraHeader=\"Authorization: Bearer $GITHUB_TOKEN\" clone --no-checkout`, 1)
		manifest = strings.Replace(manifest, `git fetch --depth=1`, `git -c http.extraHeader=\"Authorization: Bearer $GITHUB_TOKEN\" fetch --depth=1`, 1)
		manifest = strings.Replace(manifest, "          volumeMounts:\n            - name: workspace", "          env:\n            - name: GITHUB_TOKEN\n              valueFrom:\n                secretKeyRef:\n                  name: "+spec.GitHubSecretName+"\n                  key: token\n          volumeMounts:\n            - name: workspace", 1)
	}
	if spec.RegistrySecretName != "" {
		if err := validateName(spec.RegistrySecretName, "registry secret name"); err != nil {
			return "", err
		}
		manifest = strings.Replace(manifest, "      volumes:\n", "      volumes:\n        - name: registry-auth\n          secret:\n            secretName: "+spec.RegistrySecretName+"\n            items:\n              - key: .dockerconfigjson\n                path: config.json\n", 1)
		manifest = strings.Replace(manifest, "          volumeMounts:\n            - name: workspace\n              mountPath: /workspace\n          securityContext:\n            allowPrivilegeEscalation: false\n          resources:", "          volumeMounts:\n            - name: workspace\n              mountPath: /workspace\n            - name: registry-auth\n              mountPath: /kaniko/.docker\n              readOnly: true\n          securityContext:\n            allowPrivilegeEscalation: false\n          resources:", 1)
	}
	return manifest, nil
}

func validateBuildOptions(options runner.BuildOptions) error {
	if options.RepositoryFullName == "" || options.CommitSHA == "" {
		return fmt.Errorf("repository and commit are required for Kubernetes builds")
	}
	return nil
}

func validateValue(value, field string) error {
	if value == "" || strings.ContainsAny(value, "\r\n\t \"'") {
		return fmt.Errorf("invalid %s", field)
	}
	return nil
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
	if spec.HealthPath == "" || !strings.HasPrefix(spec.HealthPath, "/") || strings.ContainsAny(spec.HealthPath, "\n\r\t") {
		return "", fmt.Errorf("health path must start with /")
	}
	manifest := fmt.Sprintf(`apiVersion: apps/v1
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
      automountServiceAccountToken: false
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
              path: %q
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
	`, spec.Name, spec.Namespace, spec.Name, spec.ProjectID, spec.DeploymentID, spec.Name, spec.Name, spec.ProjectID, spec.DeploymentID, spec.Image, spec.ContainerPort, spec.CPURequest, spec.MemoryRequest, spec.CPULimit, spec.MemoryLimit, spec.HealthPath, spec.Name, spec.Namespace, spec.ProjectID, spec.DeploymentID, spec.Name, spec.ContainerPort)
	if spec.ImagePullSecretName != "" {
		if err := validateName(spec.ImagePullSecretName, "image pull secret name"); err != nil {
			return "", err
		}
		manifest = strings.Replace(manifest, "      containers:\n", "      imagePullSecrets:\n        - name: "+spec.ImagePullSecretName+"\n      containers:\n", 1)
	}
	return manifest, nil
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

// IngressRouter promotes a Kubernetes Service by applying an Ingress rule.
// It is intentionally separate from the Docker/Nginx router because Kubernetes
// traffic is addressed by Service DNS, not a host-published port.
type IngressRouter struct {
	Namespace string
	ClassName string
	ApplyExec IngressApplyExecutor
}

func NewIngressRouter(namespace string) *IngressRouter {
	return &IngressRouter{Namespace: namespace, ClassName: "nginx", ApplyExec: func(ctx context.Context, manifest string) error {
		command := exec.CommandContext(ctx, "kubectl", "apply", "-f", "-")
		command.Stdin = strings.NewReader(manifest)
		_, err := command.CombinedOutput()
		return err
	}}
}

func (r *IngressRouter) Promote(context.Context, string, int) error {
	return fmt.Errorf("Kubernetes ingress promotion requires a deployment ID")
}

func (r *IngressRouter) PromoteDeployment(ctx context.Context, domain, deploymentID string) error {
	namespace := r.Namespace
	if namespace == "" {
		namespace = "default"
	}
	serviceName := "pushpad-" + deploymentID
	name := fmt.Sprintf("pushpad-%x", sha256.Sum256([]byte(domain)))[:48]
	manifest, err := GenerateIngress(IngressSpec{Namespace: namespace, Name: name, Domain: domain, ServiceName: serviceName, ServicePort: 8080, ClassName: r.ClassName})
	if err != nil {
		return err
	}
	if r.ApplyExec == nil {
		return fmt.Errorf("Kubernetes ingress apply executor is not configured")
	}
	return r.ApplyExec(ctx, manifest)
}

type IngressSpec struct {
	Namespace   string
	Name        string
	Domain      string
	ServiceName string
	ServicePort int
	ClassName   string
}

func GenerateIngress(spec IngressSpec) (string, error) {
	if err := validateName(spec.Namespace, "namespace"); err != nil {
		return "", err
	}
	if err := validateName(spec.Name, "ingress name"); err != nil {
		return "", err
	}
	if err := validateName(spec.ServiceName, "service name"); err != nil {
		return "", err
	}
	if !ingressDomainPattern.MatchString(spec.Domain) || strings.Contains(spec.Domain, "..") {
		return "", fmt.Errorf("invalid ingress domain")
	}
	if spec.ServicePort < 1 || spec.ServicePort > 65535 {
		return "", fmt.Errorf("invalid service port")
	}
	className := spec.ClassName
	if className == "" {
		className = "nginx"
	}
	if err := validateName(className, "ingress class"); err != nil {
		return "", err
	}
	return fmt.Sprintf(`apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: %s
  namespace: %s
  annotations:
    nginx.ingress.kubernetes.io/proxy-read-timeout: "60"
spec:
  ingressClassName: %s
  rules:
    - host: %s
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: %s
                port:
                  number: %d
`, spec.Name, spec.Namespace, className, spec.Domain, spec.ServiceName, spec.ServicePort), nil
}

func validateName(value, field string) error {
	if len(value) < 1 || len(value) > 63 || !namePattern.MatchString(value) {
		return fmt.Errorf("invalid %s", field)
	}
	return nil
}
