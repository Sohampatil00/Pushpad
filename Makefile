.PHONY: test vet check integration-test compose-up compose-down

test:
	go test ./...

vet:
	go vet ./...

check: test vet
	node --check web/app.js

integration-test:
	go test -count=1 -tags=integration ./integration -v

compose-up:
	mkdir -p .local/nginx/conf.d
	test -f .env || cp .env.example .env
	docker compose up --build

compose-down:
	docker compose down

.PHONY: browser-test cluster-test tls-test
browser-test:
	go test -count=1 -tags=browser -run TestDashboardBrowser ./integration

cluster-test:
	go test -count=1 -tags=cluster -run TestClusterAdmission ./integration

tls-test:
	sh integration/tls.sh
