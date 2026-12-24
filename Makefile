.PHONY: test vet check compose-up compose-down terraform-fmt terraform-validate

test:
	go test ./...

vet:
	go vet ./...

check: test vet
	node --check web/app.js

compose-up:
	mkdir -p .local/nginx/conf.d
	test -f .env || cp .env.example .env
	docker compose up --build

compose-down:
	docker compose down

terraform-fmt:
	terraform -chdir=infra/terraform fmt -recursive

terraform-validate:
	terraform -chdir=infra/terraform init -backend=false
	terraform -chdir=infra/terraform validate
