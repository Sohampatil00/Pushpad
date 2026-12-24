# AWS Staging Runbook

This runbook deploys the educational single-host Pushpad stack to AWS. It creates an EC2 host and ECR by default. RDS is optional and creates additional cost.

## Prerequisites

Install and authenticate:

```bash
brew install terraform awscli
aws configure
aws sts get-caller-identity
terraform version
```

Use an AWS account dedicated to learning. The IAM identity needs permission to create VPC, EC2, EIP, IAM, ECR, and optionally RDS resources.

## Configure Terraform

```bash
cd infra/terraform
cp terraform.tfvars.example terraform.tfvars
```

Set:

```hcl
aws_region            = "ap-south-1"
ssh_key_name          = "your-existing-key-pair"
admin_cidr            = "YOUR.PUBLIC.IP/32"
project_repository_url = "https://github.com/Sohampatil00/Pushpad.git"
enable_rds            = false
```

The EC2 instance retrieves its runtime encryption key and, when RDS is enabled, the AWS-managed RDS credentials from Secrets Manager. Do not add a database password to `terraform.tfvars`.

Keep `admin_cidr` restricted to your own IP. Do not commit `terraform.tfvars` or Terraform state.

## Validate and plan

```bash
terraform init
terraform fmt -recursive
terraform validate
terraform plan
```

Review the plan for public networking, EC2 size, ECR creation, and optional RDS cost before continuing.

## Provision staging

```bash
terraform apply
terraform output public_ip
terraform output ecr_repository_url
```

The EC2 user-data script installs Docker, retrieves Secrets Manager values using the EC2 instance role, clones Pushpad, logs in to ECR, and starts the Compose stack. First boot can take several minutes. Inspect progress with:

```bash
ssh ec2-user@$(terraform output -raw public_ip)
sudo cloud-init status --wait
cd /opt/pushpad
docker compose ps
docker compose logs --tail=200 api worker monitor
```

## DNS and HTTPS

Create an A record for the platform domain pointing to the Terraform `public_ip`. Create a wildcard A record for project subdomains pointing to the same address, for example:

```text
pushpad.example.com       A       <public-ip>
*.pushpad.example.com     A       <public-ip>
```

After DNS resolves, configure TLS on the EC2 Nginx instance with a DNS-validated certificate or Certbot. Do not expose the platform publicly before HTTPS and production secrets are configured. Set:

```dotenv
BASE_DOMAIN=pushpad.example.com
SECURE_COOKIES=true
ENCRYPTION_KEY=<secret-manager-value>
```

Restart the Compose stack after changing `.env`:

```bash
docker compose up -d --build
```

## GitHub smoke test

1. Configure the GitHub OAuth callback to `https://pushpad.example.com/auth/github/callback`.
2. Set `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`, and `GITHUB_WEBHOOK_BASE_URL`.
3. Log in through the dashboard.
4. Connect a repository containing a Dockerfile and an HTTP server listening on `$PORT`.
5. Create a project on `main`.
6. Push a commit.
7. Verify the webhook creates exactly one deployment.
8. Verify build logs, health checks, subdomain routing, rollback, and metrics.

Useful checks:

```bash
curl -i https://pushpad.example.com/healthz
curl -i https://pushpad.example.com/readyz
curl -N https://pushpad.example.com/api/v1/deployments/<id>/logs/stream
```

## Teardown

```bash
terraform destroy
```

Confirm that the EIP, ECR repository, EC2 instance, and optional RDS instance are removed. Keep backups only if they are intentionally required.

## Known staging limitations

- The current Terraform stack is single-host and single-AZ for compute.
- RDS is optional, single-AZ, and not production highly available.
- Secrets must be moved from Terraform/user-data into AWS Secrets Manager or SSM before public use.
- DNS and TLS are intentionally documented as an operator step because domain ownership and certificate choices are user-specific.
