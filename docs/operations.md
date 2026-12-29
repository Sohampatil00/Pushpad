# Operating Pushpad

Use one worker and trusted repositories. Run `make compose-up` and open the loopback dashboard. Keep the API private. Each process applies migrations 001–008. Back up the database before upgrading.

## Projects

In Project settings, edit the display name, branch and health endpoint. The original slug and subdomain remain stable. A blank environment field keeps existing values. Supply a JSON object of string values to replace the complete environment, or `{}` to clear it. PORT belongs to the runtime. Keys use shell variable syntax. Values must be single-line. The JSON limit is 32 KiB. Redeploy after changing settings.

Configure a random ENCRYPTION_KEY of at least 32 characters on all services before saving variables. Values are encrypted in the database and omitted from API responses. Docker uses a temporary env file. Kubernetes uses a Secret per deployment. Container operators can inspect runtime variables. Avoid printing credentials. The monitor stores a recent application log snapshot for each promoted deployment every monitoring cycle, capped at 200 lines and 256 KiB before redaction. Redaction is best effort. Build logs still use SSE.

Cancel during queueing, build, startup or health checks. The worker polls for cancellation during execution. Once the candidate reaches healthy, the promotion gate closes cancellation. Manual rollback of a new Docker deployment reuses its locally retained image ID with current project settings. Missing images fail the deployment. Kubernetes and older records use commit rebuilds.

Deletion requires idle jobs. DELETE marks a project for worker removal and blocks new jobs. After route removal and runtime cleanup the database cascades deletion of project history, secrets and logs. Back up first. Remove any GitHub webhook and external registry artifacts separately. The worker runs maintenance between jobs about once a minute, reapplying active routes and cleaning recorded failed or retired Docker containers. Successful images remain available for rollback. Monitor disk usage. This cannot guarantee recovery from every external failure or find resources with no database record.

## Local CLI

Run these against the local development API without OAuth. Use the dashboard when signed in.

```sh
go run ./cmd/pushpad projects
go run ./cmd/pushpad deploy PROJECT_ID COMMIT_SHA
go run ./cmd/pushpad logs DEPLOYMENT_ID
go run ./cmd/pushpad runtime-logs DEPLOYMENT_ID
go run ./cmd/pushpad cancel DEPLOYMENT_ID
go run ./cmd/pushpad rollback DEPLOYMENT_ID
```

## Backups and keys

Start `docker compose --profile backup up -d backup` with the bundled development PostgreSQL configuration. The backup service writes one custom-format dump immediately and then daily under .local/backups. It checks the archive listing. Test restores separately and implement off-host retention. No automatic pruning occurs.

To rotate application encryption, stop writers, back up PostgreSQL and both keys, then export DATABASE_URL, PREVIOUS_ENCRYPTION_KEY and the new ENCRYPTION_KEY securely on the host. Run `go run ./cmd/rotate`. The command transactionally re-encrypts OAuth tokens and environment snapshots. Restart all services with the new key only after success. On error retain the previous configuration. This operation does not rotate GitHub credentials or webhooks.

## Optional infrastructure

For host-native Docker builds, provision a dedicated Buildx builder with CPU and memory limits, for example `docker buildx create --name pushpad-limited --driver docker-container --driver-opt memory=2g,cpu-quota=100000,cpu-period=100000`. Set BUILDX_BUILDER=pushpad-limited in the worker that has access to that builder. BuildKit reuses its local layer cache. Builder metadata must be visible to the worker. Compose uses default daemon caching unless configured separately. Configure disk quotas on the builder host. Use isolated infrastructure for untrusted builds.

The optional host Caddyfile uses public DNS names and automatic certificate management. Set DASHBOARD_DOMAIN, APPLICATION_DOMAINS (comma-separated exact project hosts), ADMIN_USER and ADMIN_HASH (Caddy password hash). Use production OAuth settings. Forward public TCP 443 to Caddy and port 80 to its HTTP listener on 8081. Keep Nginx on loopback port 80. Validate with `caddy validate --config deploy/Caddyfile` before starting. The dashboard requires an additional operator password. Webhook paths use HMAC verification. Caddy needs persistent certificate storage. Avoid wildcard names without a DNS challenge provider.

## Verification

Run `go test -race ./...`, `go vet ./...`, `node --check web/app.js`, and `make integration-test`. Check for skipped tests. Verify the live GitHub push flow, browser, TLS, rollback, restore, and Kubernetes separately before relying on them.

## Optional release controls

Use these with trusted repositories and contributors only. Restart the API after changing its environment. With Compose, recreate it to reload the env file.

### Pull request previews

Set `PREVIEW_PROJECTS` to comma-separated parent project UUIDs from the projects API. Enable the Pull requests event alongside Pushes on each existing GitHub hook. While the list is nonempty, new webhook registrations subscribe to both events. Only listed parents process previews.

A signed same-repository PR targeting the configured branch creates a separate project and route for its head commit. The author association must be OWNER, MEMBER or COLLABORATOR. The parent health path is copied at creation. Parent runtime variables are never copied. Builds still use the owner's checkout credentials and the shared worker. Use a dedicated host and keep untrusted users out. Configure DNS and certificates for generated hosts.

Close cancels eligible jobs and requests ordinary worker removal. Redeliver a failed close after promotion completes. Remove previews before deleting a parent, changing its branch or disabling previews. Use the dashboard removal button for orphaned previews. Delivery deduplication lasts for the lifetime of the preview project. Replaying an old open event after deletion can recreate it.

### Read-only sharing

Set `PROJECT_VIEWERS` to comma-separated `project_uuid:user_uuid` pairs. Use the Pushpad user ID returned by `GET /me` after OAuth login. The API refuses this option without OAuth. Viewers can read project metadata, deployment history, logs and metrics. Logs may contain sensitive output. Grants do not extend to other projects or previews. Remove a pair and restart all API processes to revoke access and close streams.

### Docker image scanning

Use `docker compose -f docker-compose.yml -f docker-compose.scan.yml up --build` to include Trivy on the worker and persist its database cache. With a native worker install Trivy on its PATH and set `IMAGE_SCAN=trivy`. The default is `off`. The worker scans the immutable local Docker image before startup, including reused rollback images. Critical findings or a failed scan block startup. Scanner database downloads need outbound connectivity. The execution timeout includes scanning. Kubernetes rejects this setting. The scan cannot protect the build host from a malicious Dockerfile.

### Custom domains

After verifying ownership and configuring DNS, create a file next to the deployed Caddyfile under `aliases/demo.caddy`. Replace both example names.

```caddyfile
www.example.com {
    import pushpad_alias demo.apps.example.com
}
```

The argument must be the generated project domain served by Nginx. Keep alias configuration operator-only. Validate and reload Caddy with the same environment as the service. Ensure public ACME challenges can reach Caddy on port 443. Remove aliases before project deletion or slug reuse to prevent routing to another project. The local CA test uses disposable certificates.
