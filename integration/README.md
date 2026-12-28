# Integration tests

Pushpad has two integration-test layers:

- `go test ./...` runs the deterministic API-to-worker lifecycle tests. They use an in-memory repository and fake checkout/runtime boundaries, so they are suitable for every commit and CI run.
- `go test -tags=integration ./integration -run TestPostgresPersistence` starts a disposable `postgres:16-alpine` container, applies every migration, verifies persistence across a database reconnect, and removes the container.
- `go test -tags=integration ./integration -run TestDockerRunner` builds and runs `examples/demo-app` using the real Docker runner, checks its HTTP health endpoint, and cleans up the container/image.
- `go test -tags=integration ./integration -run TestDockerNginxPromotion` builds two versions, promotes both through a disposable Nginx instance, and verifies host-specific routing.
- `go test -tags=integration ./integration` runs all Docker-backed tests.

The tagged tests fail if Docker is unavailable. On macOS, start Docker Desktop, wait for `docker info` to show a Server section in Terminal, then run `make integration-test`. If a sandbox denies access, use your regular terminal or the CI workflow. No cloud credentials are needed.
