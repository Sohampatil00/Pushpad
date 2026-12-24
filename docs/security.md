# Security Model

## 1. Threat model

The platform handles GitHub credentials and executes repository-provided build instructions. The most important threats are malicious code execution, leaked tokens, forged webhooks, cross-project access, exposed application ports, resource exhaustion, and unsafe cleanup commands.

## 2. Trust model for the MVP

The MVP assumes connected repositories are trusted by the platform owner. It must not be advertised as a secure public multi-tenant service. Public hosting requires a stronger sandbox, separate worker nodes, network policy, hardened images, and independent security review.

## 3. Required controls

- Use OAuth `state` and short-lived sessions.
- Encrypt GitHub tokens and webhook secrets at rest.

The current implementation stores only a SHA-256 hash of the session cookie in PostgreSQL. GitHub access tokens are encrypted with AES-GCM when `ENCRYPTION_KEY` is configured; use a managed secret store for that key in staging or production and plan key rotation before public deployment.

The HTTP boundary applies per-client route-group rate limits and validates a double-submit CSRF token for authenticated browser mutations. Production cookies are marked `Secure` automatically when `APP_ENV=production` or when `SECURE_COOKIES=true`. Build output passes through a redacting writer before persistence. Private GitHub checkout can use `GITHUB_SOURCE_TOKEN`; Kubernetes uses existing Secret references through `KUBERNETES_GITHUB_SECRET` and `KUBERNETES_REGISTRY_SECRET`, so token values are never placed in manifests.
- Verify webhook signatures over the raw body.
- Authorize every project and deployment query by owner or role.
- Use parameterized SQL and strict input validation.
- Run containers as non-root where possible.
- Disable privileged mode and Docker socket access inside application containers.
- Drop Linux capabilities and use read-only filesystems where compatible.
- Set CPU, memory, process, disk, timeout, and log-size limits.
- Restrict outbound network access where feasible.
- Store secrets in environment-specific secret managers, not Git.
- Redact tokens, cookies, authorization headers, and private keys from logs.
- Add rate limits to OAuth, webhooks, manual deploys, and log endpoints.
- Keep an audit trail for deploy, rollback, project changes, and authentication events.

## 4. Secrets

Never put secrets in image layers, deployment logs, URLs, GitHub repository files, or client-side JavaScript. Use a secret reference and inject values at runtime. Rotate OAuth credentials and webhook secrets when access is revoked.

## 5. Kubernetes-specific controls

Use a dedicated namespace per project or trust group, Pod Security Standards, service accounts with minimum permissions, ResourceQuota, LimitRange, NetworkPolicy, seccomp, and a non-privileged runtime. Do not let a user-supplied workload create Kubernetes resources through the control-plane credentials.

## 6. Security review checklist

Before exposing Pushpad publicly, test authorization boundaries, webhook forgery, SSRF, command injection, path traversal, image escape assumptions, denial-of-service limits, secret exposure, and rollback authorization. Run dependency and container image scanning in CI.

## 7. Attack scenarios and mitigations

| Scenario | Impact | Mitigation | Verification |
|---|---|---|---|
| Forged GitHub webhook | Unauthorized deployment | HMAC SHA-256 verification over raw body and delivery-id uniqueness | Invalid-signature test |
| Replayed valid webhook | Duplicate build and resource exhaustion | Store delivery ID per project with a unique constraint | Replay creates no second job |
| Cross-project API access | Source or logs exposed | Project ownership checks in every service method | Authorization matrix tests |
| Malicious Dockerfile | Host compromise or exhaustion | Trusted-repo MVP, no privileged mode, dropped capabilities, limits | Container hardening test |
| Docker socket abuse | Host-level control | Never mount socket into user containers; isolate worker host | Deployment inspection test |
| Secret printed by build | Credential leak | No secrets in build context, short-lived credentials, redaction | Secret-printing fixture |
| SSRF through health check | Internal service access | Connect only to assigned candidate address and port | Host validation tests |
| Host-header injection | Wrong tenant routing | Generated allowlisted hostnames | Proxy integration test |
| Path traversal | Host file read/write | Fixed workspace and canonical path checks | Traversal fixture |
| Log flooding | Disk exhaustion or browser freeze | Byte/line limits, retention, UI virtualization | Log-volume test |
| Rollback authorization bypass | Unauthorized code promotion | Require project access and successful target status | Negative API test |
| Terraform public exposure | Data leak or unexpected bill | Private defaults, least privilege, plan review, cost limits | Terraform review checklist |
