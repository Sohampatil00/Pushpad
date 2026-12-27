.PHONY: test vet check integration-test compose-up compose-down

test:
	go test ./...

vet:
	go vet ./...

check: test vet
	node --check web/app.js

integration-test:
	go test -tags=integration ./integration

compose-up:
	mkdir -p .local/nginx/conf.d
	test -f .env || cp .env.example .env
	docker compose up --build

compose-down:
	docker compose down
