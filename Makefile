# Ringi developer commands. Run `make help` for the list.
SHELL := /bin/bash
.DEFAULT_GOAL := help

BACKEND  := backend
FRONTEND := frontend
GOTOOL   := cd $(BACKEND) && go tool -modfile=tools/go.mod
COMPOSE  := docker compose -f deploy/docker-compose.yml --env-file deploy/.env

# OpenAPI breaking-change check compares against this git ref.
OPENAPI_BASE ?= origin/main

.PHONY: help
help: ## List targets
	@grep -hE '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

deploy/.env:
	cp deploy/.env.example deploy/.env

$(FRONTEND)/node_modules: $(FRONTEND)/pnpm-lock.yaml
	cd $(FRONTEND) && pnpm install --frozen-lockfile
	@touch $@

# Single binary: version stamped into `ringi version`; override for releases.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
WEB_EMBED := $(BACKEND)/internal/web/dist

.PHONY: build
build: $(FRONTEND)/node_modules ## Build bin/ringi: one binary with the API, the web app and the worker
	cd $(FRONTEND) && pnpm --filter @ringi/web build
	find $(WEB_EMBED) -mindepth 1 ! -name .keep -delete
	cp -R $(FRONTEND)/apps/web/dist/. $(WEB_EMBED)/
	cd $(BACKEND) && CGO_ENABLED=0 go build -trimpath \
		-ldflags="-s -w -X github.com/sourcei/ringi/backend/internal/platform/buildinfo.Version=$(VERSION)" \
		-o bin/ringi ./cmd/ringi
	@echo "Built $(BACKEND)/bin/ringi ($(VERSION)). Run it with: $(BACKEND)/bin/ringi serve --port 8080"

# Release archives: one per platform plus SHA256SUMS, written to dist/.
# The web app is built once and embedded in every binary.
PLATFORMS ?= linux/amd64 linux/arm64 windows/amd64 windows/arm64

.PHONY: dist
dist: $(FRONTEND)/node_modules ## Build release archives for Linux and Windows into dist/
	cd $(FRONTEND) && pnpm --filter @ringi/web build
	find $(WEB_EMBED) -mindepth 1 ! -name .keep -delete
	cp -R $(FRONTEND)/apps/web/dist/. $(WEB_EMBED)/
	rm -rf dist
	mkdir dist
	set -e; for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		name=ringi_$(VERSION:v%=%)_$${os}_$${arch}; \
		mkdir dist/$$name; \
		(cd $(BACKEND) && GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath \
			-ldflags="-s -w -X github.com/sourcei/ringi/backend/internal/platform/buildinfo.Version=$(VERSION)" \
			-o ../dist/$$name/ringi$$ext ./cmd/ringi); \
		cp LICENSE README.md CHANGELOG.md dist/$$name/; \
		cp deploy/.env.example dist/$$name/env.example; \
		if [ $$os = windows ]; then (cd dist && zip -qr $$name.zip $$name); \
		else tar -C dist -czf dist/$$name.tar.gz $$name; fi; \
	done
	rm -rf dist/ringi_*/
	cd dist && sha256sum *.tar.gz *.zip > SHA256SUMS
	@ls -1 dist

.PHONY: build-clean
build-clean: ## Remove the single binary, release archives and the copied web build
	rm -f $(BACKEND)/bin/ringi
	rm -rf dist
	find $(WEB_EMBED) -mindepth 1 ! -name .keep -delete

.PHONY: dev
dev: deploy/.env ## Start the full stack with Docker Compose and seed the demo tenant
	$(COMPOSE) build
	$(COMPOSE) up -d --wait postgres redis
	$(COMPOSE) run --rm seed
	$(COMPOSE) up -d --wait api worker web
	@echo ""
	@echo "  Ringi is running (host ports are set in deploy/.env):"
	@echo "    Web      http://localhost:3000   organisation: demo, admin@demo.ringi.local / ringi-demo-password"
	@echo "    API      http://localhost:8080/api/v1    Metrics http://localhost:9090/metrics"

.PHONY: dev-down
dev-down: ## Stop the stack (keeps data volumes)
	$(COMPOSE) down

.PHONY: dev-reset
dev-reset: ## Stop the stack and delete all local data
	$(COMPOSE) down -v

.PHONY: gen
gen: $(FRONTEND)/node_modules ## Run sqlc, oapi-codegen and regenerate the TypeScript API client
	$(GOTOOL) sqlc generate
	$(GOTOOL) oapi-codegen -config api/oapi-codegen.yaml api/openapi.yaml
	cd $(FRONTEND) && pnpm gen

# Migrations run in backend/, so name the settings file by its full path:
# RINGI_ENV_FILE if given, else backend/.env, else .env in this folder.
# Variables already set in the environment win over the file.
MIGRATE_ENV_FILE := $(abspath $(or $(RINGI_ENV_FILE),$(firstword $(wildcard $(BACKEND)/.env .env))))
# Without a file: the dev stack's Postgres, as the schema owner. Only then,
# because an exported default would win over the file.
ifeq ($(MIGRATE_ENV_FILE),)
RINGI_MIGRATION_DATABASE_URL ?= postgres://ringi:ringi-owner-dev@localhost:5432/ringi?sslmode=disable
export RINGI_MIGRATION_DATABASE_URL
endif
API_MIGRATE = cd $(BACKEND) && RINGI_ENV_FILE="$(MIGRATE_ENV_FILE)" go run ./cmd/api migrate

.PHONY: migrate
migrate: ## Apply migrations (RINGI_MIGRATION_DATABASE_URL from the environment or .env, schema owner)
	$(API_MIGRATE) up

.PHONY: migrate-down
migrate-down: ## Roll back the most recent migration
	$(API_MIGRATE) down

.PHONY: migrate-status
migrate-status: ## Show migration status
	$(API_MIGRATE) status

.PHONY: test
test: test-go test-web ## Go unit + integration tests (testcontainers) and frontend tests

.PHONY: test-go
test-go:
	cd $(BACKEND) && go test -race -count=1 ./...

.PHONY: test-web
test-web: $(FRONTEND)/node_modules
	cd $(FRONTEND) && pnpm test

.PHONY: e2e
e2e: $(FRONTEND)/node_modules ## Playwright end-to-end tests against the running stack (make dev)
	@port=$$(sed -n 's/^RINGI_WEB_PORT=//p' deploy/.env 2>/dev/null | tail -1); \
	cd $(FRONTEND) && E2E_BASE_URL=$${E2E_BASE_URL:-http://localhost:$${port:-3000}} pnpm e2e

.PHONY: lint
.PHONY: load
load: ## k6 load test against RINGI_BASE_URL (default http://localhost:3000); targets are placeholders
	@if command -v k6 >/dev/null; then \
		k6 run -e RINGI_BASE_URL=$${RINGI_BASE_URL:-http://localhost:3000} deploy/load/ringi.js; \
	else \
		docker run --rm -i --network host -e RINGI_BASE_URL=$${RINGI_BASE_URL:-http://localhost:3000} \
			-v $(CURDIR)/deploy/load:/scripts:ro grafana/k6:latest run /scripts/ringi.js; \
	fi

lint: lint-go lint-web lint-openapi check-gen ## golangci-lint, ESLint, TypeScript, OpenAPI breaking changes, generated code drift

.PHONY: lint-go
lint-go:
	$(GOTOOL) golangci-lint run ./...

.PHONY: lint-web
lint-web: $(FRONTEND)/node_modules
	cd $(FRONTEND) && pnpm lint && pnpm typecheck

.PHONY: lint-openapi
lint-openapi:
	@if git rev-parse --verify --quiet $(OPENAPI_BASE) >/dev/null && git cat-file -e $(OPENAPI_BASE):backend/api/openapi.yaml 2>/dev/null; then \
		mkdir -p $(BACKEND)/.cache && git show $(OPENAPI_BASE):backend/api/openapi.yaml > $(BACKEND)/.cache/openapi-base.yaml; \
		$(GOTOOL) oasdiff breaking --fail-on ERR .cache/openapi-base.yaml api/openapi.yaml; \
	else \
		echo "lint-openapi: no $(OPENAPI_BASE):backend/api/openapi.yaml to compare against; skipping"; \
	fi

.PHONY: check-gen
GENERATED = $(BACKEND)/internal/api $(BACKEND)/internal/*/store $(FRONTEND)/packages/api-client/src/schema.gen.ts
GEN_SUM = find $(GENERATED) -type f -print0 | sort -z | xargs -0 sha256sum

check-gen: ## Fail if generated code is out of date (regenerating would change it)
	@before=$$($(GEN_SUM)); \
	$(MAKE) --no-print-directory gen >/dev/null; \
	after=$$($(GEN_SUM)); \
	if [ "$$before" != "$$after" ]; then \
		echo "Generated code was stale: 'make gen' changed it. Review and commit the result."; exit 1; \
	fi
