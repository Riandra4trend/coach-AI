COMPOSE := docker compose
COMPOSE_PROD := docker compose -f compose.yaml -f compose.prod.yaml
GO := go -C services/api
WEB := npm --prefix apps/web
ENV_FILE ?= .env
APP_VERSION ?= $(shell sed -n 's/^[[:space:]]*"version":[[:space:]]*"\([^"]*\)".*/\1/p' package.json)
VERSION_SYMBOL := github.com/football-coach-ai/api/internal/version.Version
GO_LDFLAGS := -X $(VERSION_SYMBOL)=$(APP_VERSION)
WITH_ENV = if [ ! -f "$(ENV_FILE)" ]; then echo "$(ENV_FILE) is missing: copy .env.example to .env first" >&2; exit 1; fi; \
	set -a; eval "$$(tr -d '\r' < "$(ENV_FILE)")"; set +a;
REQUIRE_EMAIL = if [ -z "$(EMAIL)" ]; then echo "Set EMAIL, for example: make $@ EMAIL=you@example.com" >&2; exit 1; fi

export APP_VERSION

.PHONY: help version install install-api install-web hooks up services stop down logs seed \
	knowledge-import migrate api worker web fmt-check vet test typecheck lint build build-api \
	build-web e2e generate-api ci prod-config prod-up prod-migrate prod-logs prod-down \
	prod-knowledge-import cf-preview cf-deploy cf-secrets

help: ## List the available targets
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-22s %s\n", $$1, $$2}'

version: ## Print the root package.json version every build is stamped with
	@echo $(APP_VERSION)

install: install-api install-web ## Install the Go modules and the web dependencies

install-api: ## Download the Go modules
	$(GO) mod download

install-web: ## Install the web dependencies from the lockfile
	$(WEB) ci

hooks: ## Install the lefthook pre-push hooks
	npx --yes lefthook install

up: ## Build and start the whole stack on http://localhost:3000
	$(COMPOSE) up -d --build

services: ## Start only postgres, chroma and minio, for running the api and web on the host
	$(COMPOSE) up -d postgres chroma minio

stop: ## Stop the stack, keeping its data
	$(COMPOSE) stop

down: ## Remove the stack containers, keeping the volumes
	$(COMPOSE) down

logs: ## Follow the api and worker logs
	$(COMPOSE) logs -f api worker

seed: ## Load the sample academy (EMAIL=you@example.com, optional ARGS)
	@$(REQUIRE_EMAIL)
	$(COMPOSE) run --rm seed -email $(EMAIL) $(ARGS)

knowledge-import: ## Import the global coaching library (EMAIL=you@example.com, ARGS=-dry-run)
	@$(REQUIRE_EMAIL)
	$(COMPOSE) run --rm knowledge-import -actor-email $(EMAIL) $(ARGS)

migrate: ## Apply the migrations from the host, reading .env
	@$(WITH_ENV) $(GO) run ./cmd/migrate

api: ## Run the api on :8080 from the host, reading .env
	@$(WITH_ENV) $(GO) run -ldflags "$(GO_LDFLAGS)" ./cmd/api

worker: ## Run the worker from the host, reading .env
	@$(WITH_ENV) $(GO) run -ldflags "$(GO_LDFLAGS)" ./cmd/worker

web: ## Run the web dev server on :3000
	$(WEB) run dev

fmt-check: ## Fail when gofmt would change a Go file
	@unformatted="$$(gofmt -l services/api)" || exit 1; if [ -n "$$unformatted" ]; then \
		echo "gofmt would change these files (run: gofmt -w services/api):" >&2; echo "$$unformatted" >&2; exit 1; fi

vet: ## go vet across the API module
	$(GO) vet ./...

test: ## Go unit tests (integration tests skip unless TEST_DATABASE_URL, CHROMA_URL or S3_* are set)
	$(GO) test ./...

typecheck: ## TypeScript, no emit
	$(WEB) run typecheck

lint: ## Lint the web app
	$(WEB) run lint

build: build-api build-web ## Compile the Go commands and build the web for production

build-api: ## Compile every Go package and command
	$(GO) build -ldflags "$(GO_LDFLAGS)" ./...

build-web: ## Production Next.js build
	$(WEB) run build

e2e: ## Playwright against a running stack (BASE_URL, and DEV_AUTH=true on the api)
	$(WEB) run test:e2e

generate-api: ## Regenerate the web's OpenAPI types from packages/contracts
	$(WEB) run generate:api

ci: fmt-check vet test typecheck build-web ## Everything CI runs

prod-config: ## Render the production compose configuration, failing on a missing variable
	$(COMPOSE_PROD) config --quiet

prod-up: ## Build and start the production stack and its tunnel
	$(COMPOSE_PROD) up -d --build

prod-migrate: ## Apply the migrations against the production database
	$(COMPOSE_PROD) run --rm migrate

prod-logs: ## Follow the production api, worker and tunnel logs
	$(COMPOSE_PROD) logs -f api worker cloudflared

prod-down: ## Stop and remove the production containers, keeping the volumes
	$(COMPOSE_PROD) down

prod-knowledge-import: ## Import the global library on the production host (EMAIL=you@example.com, ARGS=-fetch)
	@$(REQUIRE_EMAIL)
	$(COMPOSE_PROD) run --rm --user "$$(id -u):$$(id -g)" knowledge-import -actor-email $(EMAIL) $(ARGS)

cf-preview: ## Build the web with OpenNext and preview the Worker locally (Linux, WSL or CI)
	$(WEB) run preview

cf-deploy: ## Build the web with OpenNext and deploy it to coach.weaveward.com (Linux, WSL or CI)
	$(WEB) run deploy

cf-secrets: ## Store the Access service token as Worker secrets, prompting for each value
	$(WEB) exec -- wrangler secret put CF_ACCESS_CLIENT_ID --config apps/web/wrangler.jsonc
	$(WEB) exec -- wrangler secret put CF_ACCESS_CLIENT_SECRET --config apps/web/wrangler.jsonc
