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
