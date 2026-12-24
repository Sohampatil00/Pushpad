# Deployment Guide

## 1. Local development

Prerequisites: Go, Docker, PostgreSQL, Git, and a GitHub OAuth application for callback testing.

Recommended local services:

- API on `localhost:8080`.
- Worker in a separate process.
- PostgreSQL on `localhost:5432`.
- Nginx on `localhost:80`.
- Wildcard local DNS through `/etc/hosts`, a local DNS resolver, or a tunnel.

Use environment variables such as:

```text
PUSHPAD_DATABASE_URL
PUSHPAD_SESSION_SECRET
PUSHPAD_GITHUB_CLIENT_ID
PUSHPAD_GITHUB_CLIENT_SECRET
PUSHPAD_GITHUB_CALLBACK_URL
PUSHPAD_BASE_DOMAIN
PUSHPAD_DOCKER_SOCKET
```

Do not commit real values. A future repository should include `.env.example`, not `.env`.

### `.env.example` reference

```dotenv
APP_ENV=development
HTTP_ADDR=:8080
BASE_DOMAIN=pushpad.local
DATABASE_URL=postgres://pushpad:pushpad@localhost:5432/pushpad?sslmode=disable
STORAGE_MODE=memory
POSTGRES_DRIVER=pgx
SESSION_SECRET=replace-with-at-least-32-random-bytes
ENCRYPTION_KEY=replace-with-32-byte-key
GITHUB_CLIENT_ID=replace-me
GITHUB_CLIENT_SECRET=replace-me
GITHUB_CALLBACK_URL=http://localhost:8080/auth/github/callback
GITHUB_WEBHOOK_BASE_URL=http://localhost:8080/webhooks/github
DOCKER_HOST=unix:///var/run/docker.sock
BUILD_TIMEOUT_SECONDS=900
HEALTH_TIMEOUT_SECONDS=60
MAX_CPU=1
MAX_MEMORY_MB=512
LOG_RETENTION_DAYS=14
NGINX_CONFIG_DIR=./.local/nginx/conf.d
```

The application must fail fast when required production values are missing. Development defaults must never be reused automatically in staging or production.

## 2. Docker Compose staging

Compose should run the API, worker, PostgreSQL, Nginx, and an optional Redis service on one host. Mount only the directories required for build workspaces and logs. If the worker requires access to Docker, document that the Docker socket is highly privileged and should not be used for an untrusted public installation.

Run the runtime monitor as a third process:

```bash
go run ./cmd/monitor
```

It records samples for promoted containers and writes a system log when a health check fails. Automatic rollback is disabled by default.

Automatic rollback can be enabled after validating the health signal:

```dotenv
AUTO_ROLLBACK_ENABLED=true
UNHEALTHY_THRESHOLD=3
```

The monitor queues a rollback only after the configured number of consecutive unhealthy samples and only when a prior successful deployment exists.

Worker reliability settings:

```dotenv
MAX_DEPLOYMENT_ATTEMPTS=3
```

Transient runtime failures are retried with a five-second, twenty-second, then forty-five-second bounded backoff. Deterministic checkout and build failures are marked failed immediately. Expired leases are eligible for recovery, and a project lock prevents two deployments for the same project from running concurrently within one worker.

Reference development Compose structure:

```yaml
services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_DB: pushpad
      POSTGRES_USER: pushpad
      POSTGRES_PASSWORD: pushpad
    ports: ["5432:5432"]
    volumes: [pushpad-db:/var/lib/postgresql/data]
  api:
    build: .
    command: ["/app/api"]
    env_file: .env
    ports: ["8080:8080"]
    depends_on: [postgres]
  worker:
    build: .
    command: ["/app/worker"]
    env_file: .env
    volumes: [/var/run/docker.sock:/var/run/docker.sock]
    depends_on: [postgres]
  nginx:
    image: nginx:1.27-alpine
    ports: ["80:80"]
    volumes:
      - ./deploy/nginx/nginx.conf:/etc/nginx/nginx.conf:ro
      - ./.local/nginx/conf.d:/etc/nginx/conf.d
volumes:
  pushpad-db:
```

This is for trusted local development only because the worker receives Docker socket access.

### Full local stack

The repository now includes Compose services for PostgreSQL, API, worker, monitor, and Nginx:

```bash
mkdir -p .local/nginx/conf.d
cp .env.example .env
docker compose up --build
```

For Docker Desktop, the worker and monitor use `host.docker.internal` to reach candidate containers published by the Docker Engine. Add generated project hosts to `/etc/hosts` for browser testing, for example:

```text
127.0.0.1 demo-app.pushpad.local
```

The worker has Docker socket access by design in this trusted development setup. Do not expose this Compose configuration as a public multi-tenant service.

## 3. AWS target architecture

For a student-sized staging environment:

- VPC with public and private subnets.
- Application Load Balancer or Nginx ingress.
- ECS on EC2 or a small Kubernetes cluster for compute.
- ECR for images.
- RDS PostgreSQL or a documented single-node PostgreSQL instance.
- S3 for retained build artifacts and logs when needed.
- Route 53 for DNS.
- ACM for TLS certificates.
- CloudWatch for platform logs and alarms.

Choose one compute path first. ECS is easier to operate; Kubernetes is more educational but adds substantial operational complexity.

### Terraform single-host staging

The repository includes a low-cost EC2 staging configuration under `infra/terraform`. It provisions a VPC, public subnet, security group, encrypted EC2 volume, IAM instance profile, and Elastic IP. The instance installs Docker and starts the Compose stack.

```bash
cd infra/terraform
cp terraform.tfvars.example terraform.tfvars
# edit terraform.tfvars: key pair, administrator CIDR, region, and domain
terraform init
terraform fmt -recursive
terraform validate
terraform plan
terraform apply
```

Do not commit `terraform.tfvars` or Terraform state. Restrict `admin_cidr` to your own IP, review the plan, and destroy the learning environment when finished:

```bash
terraform destroy
```

This is a single-host educational staging deployment, not a production multi-tenant architecture. Secrets such as GitHub OAuth credentials must be configured after provisioning through a protected environment or secret manager.

The Terraform stack now also provisions an immutable, scan-on-push ECR repository. The EC2 role can authenticate to ECR and pull images. RDS is opt-in because it creates ongoing cost:

```hcl
enable_rds        = true
db_instance_class = "db.t4g.micro"
```

When enabled, Terraform creates a private PostgreSQL RDS instance with an AWS-managed master-user secret, a two-subnet DB subnet group, and a security group that permits port 5432 only from the Pushpad EC2 security group. The instance is single-AZ for cost control and is not production HA. The EC2 boot script reads the RDS secret and Pushpad encryption key from Secrets Manager with its instance role; credentials are not placed in Terraform user data. Terraform state still contains infrastructure metadata, so use an encrypted remote backend with restricted access.

Pushpad's runtime secret contains the encryption key. Set `enable_secret_rotation=true` and provide `rotation_lambda_arn` to enable a 30-day Secrets Manager rotation schedule. The Lambda must implement the Secrets Manager rotation contract and update the application secret safely. Because Pushpad supports `PREVIOUS_ENCRYPTION_KEY`, deploy the new key as the current key and retain the old key as the previous key during a rotation window before re-encrypting existing data.

After provisioning:

```bash
terraform output ecr_repository_url
terraform output rds_endpoint
ssh ec2-user@$(terraform output -raw public_ip)
```

The user-data script starts the Compose stack and logs in to ECR. Review the generated user data and rotate any learning credentials after testing. Destroy the stack when finished:

```bash
terraform destroy
```

For the complete AWS provisioning, DNS, TLS, and GitHub smoke-test procedure, see [`aws-runbook.md`](aws-runbook.md).

## 3.2 Kubernetes adapter status

The worker now selects the Kubernetes runtime with `RUNTIME=kubernetes`. It creates a Kaniko Job that clones a public GitHub repository at the exact commit, pushes the image to `KUBERNETES_REGISTRY`, then applies an application Deployment and Service. Build output is collected through `kubectl logs --follow`; the worker waits for both the build Job and application Deployment before promotion.

Example worker configuration:

```dotenv
RUNTIME=kubernetes
KUBERNETES_NAMESPACE=pushpad
KUBERNETES_REGISTRY=ghcr.io/your-user
KUBERNETES_GITHUB_SECRET=pushpad-github-source
KUBERNETES_REGISTRY_SECRET=pushpad-registry-pull
STORAGE_MODE=postgres
```

The worker process needs Kubernetes credentials through the normal kubeconfig or in-cluster service-account mechanism and must have permission to create, get, list, watch, delete, and read logs for Jobs, Deployments, Services, and Ingresses. Create the referenced Kubernetes Secrets before deploying: `KUBERNETES_GITHUB_SECRET` must contain a `token` key, and `KUBERNETES_REGISTRY_SECRET` is used as an image pull secret. Secret values are never rendered into manifests. Before public or multi-tenant use, add namespace-per-tenant isolation, quotas, network policies, Pod Security Admission, and cleanup controllers.

Kubernetes promotion applies an Nginx Ingress rule from the project domain to the deployment Service. An Nginx Ingress Controller must already be installed in the cluster. The Docker/Nginx host-port router remains separate; enabling `NGINX_ENABLED` with `RUNTIME=kubernetes` produces a warning and uses the Kubernetes Ingress adapter instead.

### Terraform module/resource design

```text
infra/terraform/
  modules/network/       VPC, subnets, routes, security groups
  modules/database/      RDS PostgreSQL, subnet group, backups
  modules/registry/      ECR repositories and lifecycle policy
  modules/compute/       ECS or Kubernetes resources and IAM
  modules/observability/ CloudWatch log groups and alarms
  envs/dev/              dev variables and composition
  envs/staging/          staging variables and composition
```

Minimum staging resources are a VPC, private/public subnets, RDS PostgreSQL, ECR, compute resources, CloudWatch logs/alarms, Route 53 records, and ACM TLS. Secrets belong in Secrets Manager or SSM Parameter Store, not Terraform variables or plaintext state.

## 4. Terraform rules

- Keep state in a protected remote backend.
- Separate `dev`, `staging`, and `prod` variables and state.
- Never hardcode credentials.
- Make teardown explicit and documented.
- Use least-privilege IAM.
- Tag resources with project, environment, owner, and cost center.
- Add a cost estimate before creating managed services.

## 5. Release process

1. Run formatting, unit tests, integration tests, and image scanning.
2. Build immutable API and worker images.
3. Apply database migrations as a controlled release step.
4. Deploy control plane and worker.
5. Run health checks and a canary deployment.
6. Verify webhook, routing, logs, and rollback.
7. Record the release commit and rollback procedure.

## 6. Operations checklist

- Back up PostgreSQL and test restoration.
- Monitor worker queue depth and failed deployment rate.
- Monitor disk usage from images, workspaces, and logs.
- Rotate OAuth credentials and encryption keys.
- Test orphan cleanup.
- Keep a documented emergency action to disable new deployments.
- Destroy AWS resources when the learning environment is not in use.

## 7. Nginx configuration

Stable server configuration:

```nginx
events {}
http {
  include /etc/nginx/mime.types;
  sendfile on;
  include /etc/nginx/conf.d/*.conf;
}
```

Generated project configuration:

```nginx
upstream pushpad_demo_app { server 127.0.0.1:49152; }
server {
  listen 80;
  server_name demo-app.pushpad.local;
  location / {
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_pass http://pushpad_demo_app;
  }
}
```

The worker writes a temporary candidate config, runs `nginx -t`, atomically replaces the generated file, and reloads Nginx only after validation. Hostnames must be generated from an allowlist, never inserted as raw user input.

Enable routing in the worker with:

```dotenv
NGINX_ENABLED=true
NGINX_CONFIG_DIR=./.local/nginx/conf.d
NGINX_MAIN_CONFIG=/etc/nginx/nginx.conf
```

In Compose or a server installation, mount `NGINX_CONFIG_DIR` into the Nginx container at `/etc/nginx/conf.d` and ensure the worker can invoke the intended Nginx validation/reload command in its deployment environment.
