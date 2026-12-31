SHELL := /bin/bash

COMPOSE_FILE := deploy/compose/docker-compose.yml
CONTAINERD_COMPOSE_FILE := $(if $(wildcard /run/containerd/containerd.sock),-f deploy/compose/docker-compose.containerd.yml,)
WEBUI_DIST := backend/webui/dist
IMAGE_REPOSITORY ?= opsseek
IMAGE_TAG ?= local
WEBHOOK_PORT ?= 9090
DOCKERFILE ?= deploy/Dockerfile
# Use pipe fallback semantics so an unavailable proxy does not block the
# development workflow. A comma only falls back for 404/410 responses.
# A command-line assignment (for example, `make GOPROXY=...`) can still
# override this project default. Environment-only values are intentionally
# ignored so a stale global GOPROXY cannot disable the fallback chain.
GOPROXY = https://goproxy.cn|https://proxy.golang.org|direct
export GOPROXY
ALPINE_MIRROR ?= https://mirrors.tuna.tsinghua.edu.cn/alpine
NPM_REGISTRY ?= https://registry.npmmirror.com
CGO_ENABLED ?= 0
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
VERSION_PACKAGE := opsseek/backend/version
GO_LDFLAGS := -s -w -X $(VERSION_PACKAGE).Value=$(VERSION) -X $(VERSION_PACKAGE).Commit=$(COMMIT) -X $(VERSION_PACKAGE).BuildTime=$(BUILD_TIME)

define docker-image
	docker build \
		--build-arg "GOPROXY=$(GOPROXY)" \
		--build-arg ALPINE_MIRROR=$(ALPINE_MIRROR) \
		--build-arg NPM_REGISTRY=$(NPM_REGISTRY) \
		--build-arg VERSION=$(VERSION) \
		--build-arg COMMIT=$(COMMIT) \
		--build-arg BUILD_TIME=$(BUILD_TIME) \
		--target $(1) -t $(IMAGE_REPOSITORY)-$(1):$(IMAGE_TAG) -f $(DOCKERFILE) .
endef

define compose
@export DOCKER_SOCKET_GID="$${DOCKER_SOCKET_GID:-$$(stat -c '%g' /var/run/docker.sock 2>/dev/null || echo 0)}"; \
export CONTAINERD_SOCKET_GID="$${CONTAINERD_SOCKET_GID:-$$(stat -c '%g' /run/containerd/containerd.sock 2>/dev/null || echo 65532)}"; \
if docker compose version >/dev/null 2>&1; then \
	docker compose -f $(COMPOSE_FILE) $(CONTAINERD_COMPOSE_FILE) --env-file deploy/compose/.env $(1); \
elif command -v docker-compose >/dev/null 2>&1; then \
	docker-compose -f $(COMPOSE_FILE) $(CONTAINERD_COMPOSE_FILE) --env-file deploy/compose/.env $(1); \
else \
	echo "Docker Compose is not installed"; \
	exit 1; \
fi
endef

.DEFAULT_GOAL := help

.PHONY: \
	help deps env sample-seed sample-clean \
	run up down clean \
	db-up db-down db-clean db-logs \
	obs-up obs-down obs-clean obs-logs \
	infra-up infra-down infra-clean infra-logs \
	build server-build worker-build scheduler-build frontend-build webui-assets app-build backend-build \
	server-run worker-run scheduler-run frontend-run app-run \
	image server-image worker-image scheduler-image frontend-image app-image \
	server-up server-down server-clean server-logs \
	worker-up worker-down worker-clean worker-logs \
	scheduler-up scheduler-down scheduler-clean scheduler-logs \
	frontend-up frontend-down frontend-clean frontend-logs \
	app-up app-down app-clean app-logs \
	test backend-test frontend-test backend-embedded-test backend-integration-test \
	mcp-build docker-mcp-build host-mcp-build kubernetes-mcp-build nats-mcp-build \
	mcp-run docker-mcp-run host-mcp-run kubernetes-mcp-run nats-mcp-run \
	mcp-image docker-mcp-image host-mcp-image kubernetes-mcp-image nats-mcp-image \
	mcp-test docker-mcp-test host-mcp-test kubernetes-mcp-test nats-mcp-test \
	backend-lint frontend-lint deploy-lint helm-lint lint \
	quality format format-check llm-provider-test webhook

help: ## Show available commands.
	@awk 'BEGIN {FS = ":.*## "; printf "OpsSeek development commands:\n\n"} /^[a-zA-Z_-]+:.*## / {printf "  %-22s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

deps: ## Download backend and frontend dependencies.
	cd backend && go mod download
	cd frontend && npm_config_registry="$(NPM_REGISTRY)" npm install

env: ## Create the local root environment file when it is absent.
	@mkdir -p deploy/compose
	@test -f .env || cp .env.example .env
	@cp .env deploy/compose/.env
	@cp .env.example deploy/compose/.env.example

sample-seed: env ## Insert local sample teams, projects, users, GLM channel, Docker and Host resources, and role bindings.
	@set -a; source .env; set +a; cd backend && go run ./cmd/sampledata seed

sample-clean: env ## Remove only marked local sample teams, projects, users, GLM channel, Docker and Host resources, and bindings.
	@set -a; source .env; set +a; cd backend && go run ./cmd/sampledata clean

run: env db-up app-run ## Start PostgreSQL and run the embedded app locally.

up: env app-image ## Start PostgreSQL and the embedded app container.
	$(call compose,up -d --wait --wait-timeout 180 postgres app)

down: env ## Stop PostgreSQL and the embedded app container.
	$(call compose,stop postgres app)

clean: env ## Remove all local Compose containers, networks, and data volumes.
	$(call compose,down --volumes --remove-orphans)

db-up: env ## Start the PostgreSQL development dependency.
	$(call compose,up -d --wait --wait-timeout 60 postgres)

db-down: env ## Stop the PostgreSQL development dependency.
	$(call compose,stop postgres)

db-clean: env ## Remove the PostgreSQL container and data volume.
	$(call compose,down --volumes postgres)

db-logs: env ## Follow PostgreSQL logs.
	$(call compose,logs -f postgres)

obs-up: env ## Start Jaeger, OpenTelemetry, Prometheus, Loki, and Grafana.
	$(call compose,--profile obs up -d --wait --wait-timeout 60 jaeger otel-collector prometheus loki grafana)

obs-down: env ## Stop the local observability stack.
	$(call compose,--profile obs stop jaeger otel-collector prometheus loki grafana)

obs-clean: env ## Remove observability containers and data volumes.
	$(call compose,--profile obs down --volumes jaeger otel-collector prometheus loki grafana)

obs-logs: env ## Follow local observability stack logs.
	$(call compose,--profile obs logs -f jaeger otel-collector prometheus loki grafana)

infra-up: env db-up obs-up ## Start the database and observability containers.

infra-down: env db-down obs-down ## Stop the database and observability containers.

infra-clean: env db-clean obs-clean ## Remove the database and observability containers and data.

infra-logs: env ## Follow database and observability logs.
	$(call compose,--profile obs logs -f postgres jaeger otel-collector prometheus loki grafana)

# Service artifacts
build: server-build worker-build scheduler-build frontend-build app-build ## Build Server, Worker, Scheduler, Frontend, and App artifacts.

server-build: ## Build the Server binary.
	mkdir -p backend/bin
	cd backend && CGO_ENABLED=$(CGO_ENABLED) go build -buildvcs=false -ldflags "$(GO_LDFLAGS)" -o bin/opsseek-server ./cmd/server

worker-build: server-build ## Build the shared binary used by the Worker role.

scheduler-build: server-build ## Build the shared binary used by the Scheduler role.

frontend-build: ## Build the frontend static assets.
	cd frontend && VITE_OPSK_VERSION="$(VERSION)" VITE_OPSK_COMMIT="$(COMMIT)" VITE_OPSK_BUILD_TIME="$(BUILD_TIME)" npm run build

webui-assets: frontend-build ## Copy frontend assets for the embedded App.
	mkdir -p $(WEBUI_DIST)
	find $(WEBUI_DIST) -mindepth 1 -maxdepth 1 -exec rm -rf {} +
	cp -R frontend/dist/. $(WEBUI_DIST)/

app-build: webui-assets ## Build the embedded App binary.
	mkdir -p backend/bin
	cd backend && CGO_ENABLED=$(CGO_ENABLED) go build -buildvcs=false -ldflags "$(GO_LDFLAGS)" -tags=embed_webui -o bin/opsseek-app ./cmd/server

backend-build: server-build worker-build scheduler-build app-build ## Build all backend service binaries.

# Service processes
server-run: env ## Run the Server role directly in the development environment.
	set -a; source .env; set +a; cd backend && OPSK_SERVICE_ROLES=server go run ./cmd/server

worker-run: env ## Run the Worker directly in the development environment.
	set -a; source .env; set +a; cd backend && OPSK_SERVICE_ROLES=worker OPSK_LISTEN_PORT=8081 go run ./cmd/server

scheduler-run: env ## Run the Scheduler directly in the development environment.
	set -a; source .env; set +a; cd backend && OPSK_SERVICE_ROLES=scheduler OPSK_LISTEN_PORT=8082 go run ./cmd/server

frontend-run: env ## Run the frontend development server directly.
	set -a; source .env; set +a; cd frontend && npm run dev

app-run: env webui-assets ## Build and embed the frontend, then run the app directly.
	set -a; source .env; set +a; cd backend && go run -tags=embed_webui ./cmd/server

# Service images and containers
# Host-built image artifacts must be static Linux binaries; leave normal builds native.
ifeq ($(DOCKERFILE),deploy/Dockerfile)
server-image worker-image scheduler-image app-image docker-mcp-image host-mcp-image kubernetes-mcp-image nats-mcp-image: export GOOS := linux
server-image worker-image scheduler-image app-image docker-mcp-image host-mcp-image kubernetes-mcp-image nats-mcp-image: CGO_ENABLED := 0
server-image: server-build
worker-image: worker-build
scheduler-image: scheduler-build
frontend-image: frontend-build
app-image: app-build
docker-mcp-image: docker-mcp-build
host-mcp-image: host-mcp-build
kubernetes-mcp-image: kubernetes-mcp-build
nats-mcp-image: nats-mcp-build
endif

image: server-image worker-image scheduler-image frontend-image app-image ## Build all service images.

server-image: ## Build the Server image.
	$(call docker-image,server)

worker-image: ## Build the Worker image.
	$(call docker-image,worker)

scheduler-image: ## Build the Scheduler image.
	$(call docker-image,scheduler)

frontend-image: ## Build the standalone frontend image.
	$(call docker-image,frontend)

app-image: ## Build the embedded app image.
	$(call docker-image,app)

server-up: env server-image ## Start the Server container.
	$(call compose,--profile svc up -d --wait --wait-timeout 180 server)

server-down: env ## Stop the Server container.
	$(call compose,--profile svc stop server)

server-clean: env ## Remove the Server container without removing shared data or images.
	$(call compose,--profile svc rm -s -f server)

server-logs: env ## Follow Server logs.
	$(call compose,--profile svc logs -f server)

worker-up: env worker-image ## Start the Worker container.
	$(call compose,--profile svc up -d --wait --wait-timeout 180 worker)

worker-down: env ## Stop the Worker container.
	$(call compose,--profile svc stop worker)

worker-clean: env ## Remove the Worker container without removing shared data or images.
	$(call compose,--profile svc rm -s -f worker)

worker-logs: env ## Follow Worker logs.
	$(call compose,--profile svc logs -f worker)

scheduler-up: env scheduler-image ## Start the Scheduler container.
	$(call compose,--profile svc up -d --wait --wait-timeout 180 scheduler)

scheduler-down: env ## Stop the Scheduler container.
	$(call compose,--profile svc stop scheduler)

scheduler-clean: env ## Remove the Scheduler container without removing shared data or images.
	$(call compose,--profile svc rm -s -f scheduler)

scheduler-logs: env ## Follow Scheduler logs.
	$(call compose,--profile svc logs -f scheduler)

frontend-up: env frontend-image ## Start the standalone frontend container.
	$(call compose,--profile svc up -d --wait --wait-timeout 180 frontend)

frontend-down: env ## Stop the standalone frontend container.
	$(call compose,--profile svc stop frontend)

frontend-clean: env ## Remove the frontend container without removing shared data or images.
	$(call compose,--profile svc rm -s -f frontend)

frontend-logs: env ## Follow frontend logs.
	$(call compose,--profile svc logs -f frontend)

app-up: env app-image ## Start the embedded app container.
	$(call compose,up -d --wait --wait-timeout 180 app)

app-down: env ## Stop the embedded app container.
	$(call compose,stop app)

app-clean: env ## Remove the App container without removing shared data or images.
	$(call compose,rm -s -f app)

app-logs: env ## Follow App logs.
	$(call compose,logs -f app)

# Service tests
test: backend-test frontend-test ## Run all unit tests.

backend-test: ## Run backend unit tests.
	cd backend && go test ./...

frontend-test: ## Run frontend unit tests.
	cd frontend && npm run test

backend-embedded-test: webui-assets ## Test embedded Web UI and HTTP API.
	cd backend && go test -tags=embed_webui ./webui ./httpapi

backend-integration-test: ## Run PostgreSQL-backed integration tests.
	@if [[ -z "$$OPSK_TEST_DATABASE_URL" && -f .env ]]; then set -a; source .env; set +a; fi; \
	: "$${OPSK_TEST_DATABASE_URL:?Configure a PostgreSQL test database with pgvector}"; \
	cd backend && go test -tags=integration -count=1 ./audit ./authorization ./connector ./diagnosis \
		./engine ./expert ./identity ./inspection ./knowledge ./migrations ./observability ./organization \
		./process ./repository ./resource ./skill ./taskqueue ./tool/postgresql

# MCP artifacts
mcp-build: nginx-mcp-build tonghttpserver-mcp-build docker-mcp-build host-mcp-build kubernetes-mcp-build nats-mcp-build ## Build all MCP binaries.

.PHONY: nginx-mcp-build tonghttpserver-mcp-build
tonghttpserver-mcp-build: ## Build the TongHttpServer MCP server.
	mkdir -p backend/bin
	cd backend && CGO_ENABLED=$(CGO_ENABLED) go build -buildvcs=false -o bin/opsseek-tonghttpserver-mcp ./cmd/tonghttpserver-mcp

nginx-mcp-build: ## Build the Nginx MCP server.
	mkdir -p backend/bin
	cd backend && CGO_ENABLED=$(CGO_ENABLED) go build -buildvcs=false -o bin/opsseek-nginx-mcp ./cmd/nginx-mcp

docker-mcp-build: ## Build the standalone Docker MCP server binary.
	mkdir -p backend/bin
	cd backend && CGO_ENABLED=$(CGO_ENABLED) go build -buildvcs=false -ldflags "$(GO_LDFLAGS)" -o bin/opsseek-docker-mcp ./cmd/docker-mcp

host-mcp-build: ## Build the standalone Host MCP agent binary.
	mkdir -p backend/bin
	cd backend && CGO_ENABLED=$(CGO_ENABLED) go build -buildvcs=false -ldflags "$(GO_LDFLAGS)" -o bin/opsseek-host-mcp-agent ./cmd/host-mcp-agent

kubernetes-mcp-build: ## Build the standalone Kubernetes MCP server binary.
	mkdir -p backend/bin
	cd backend && CGO_ENABLED=$(CGO_ENABLED) go build -buildvcs=false -ldflags "$(GO_LDFLAGS)" -o bin/opsseek-kubernetes-mcp ./cmd/kubernetes-mcp

nats-mcp-build: ## Build the standalone NATS MCP server binary.
	mkdir -p backend/bin
	cd backend && CGO_ENABLED=$(CGO_ENABLED) go build -buildvcs=false -ldflags "$(GO_LDFLAGS)" -o bin/opsseek-nats-mcp ./cmd/nats-mcp

# MCP processes
mcp-run: docker-mcp-run host-mcp-run kubernetes-mcp-run nats-mcp-run ## Run the MCP services.

docker-mcp-run: ## Run the standalone Docker MCP server.
	set -a; source .env; set +a; cd backend && go run ./cmd/docker-mcp

host-mcp-run: ## Run the standalone Host MCP agent.
	set -a; source .env; set +a; cd backend && go run ./cmd/host-mcp-agent

kubernetes-mcp-run: ## Run the standalone Kubernetes MCP server.
	set -a; source .env; set +a; cd backend && go run ./cmd/kubernetes-mcp

nats-mcp-run: ## Run the standalone NATS MCP server.
	set -a; source .env; set +a; cd backend && go run ./cmd/nats-mcp

# MCP images
mcp-image: docker-mcp-image host-mcp-image kubernetes-mcp-image nats-mcp-image ## Build all MCP images.

docker-mcp-image: ## Build the Docker MCP image.
	$(call docker-image,docker-mcp)

host-mcp-image: ## Build the Host MCP image.
	$(call docker-image,host-mcp)

kubernetes-mcp-image: ## Build the Kubernetes MCP image.
	$(call docker-image,kubernetes-mcp)

nats-mcp-image: ## Build the NATS MCP image.
	$(call docker-image,nats-mcp)

# MCP tests
mcp-test: docker-mcp-test host-mcp-test kubernetes-mcp-test nats-mcp-test ## Run all MCP tests.

docker-mcp-test: ## Run docker-mcp unit and Docker Engine simulator tests.
	cd backend && go test ./mcpserver/docker/... ./cmd/docker-mcp

host-mcp-test: ## Run Host MCP unit tests.
	cd backend && go test ./tool/host ./mcpserver/host/... ./cmd/host-mcp-agent

kubernetes-mcp-test: ## Run Kubernetes MCP unit tests.
	cd backend && go test ./mcpserver/kubernetes/... ./cmd/kubernetes-mcp

nats-mcp-test: ## Run NATS MCP unit tests.
	cd backend && go test ./tool/nats ./mcpserver/nats/... ./cmd/nats-mcp

# Lint
backend-lint: ## Run backend static checks.
	cd backend && go vet ./...

frontend-lint: ## Run frontend static checks.
	cd frontend && npm run check

deploy-lint: ## Validate deployment shell scripts.
	sh -n deploy/compose/postgres/check-ready.sh
	sh -n deploy/compose/postgres/init/001-create-opsseek.sh

helm-lint: ## Validate and render the production Helm chart.
	helm lint deploy/helm/opsseek
	helm template opsseek deploy/helm/opsseek >/dev/null

lint: backend-lint frontend-lint deploy-lint helm-lint ## Run all static checks.

# Other commands
quality: format-check lint test backend-embedded-test build ## Run the complete local quality gate.

format: ## Format source files.
	cd backend && gofmt -w .
	cd frontend && npm run format

format-check: ## Check source formatting without modifying files.
	@files=$$(cd backend && gofmt -l .); test -z "$$files" || (echo "Unformatted Go files:"; echo "$$files"; exit 1)
	cd frontend && npm run format:check

llm-provider-test: ## Test the configured external LLM through the ADK Runner.
	set -a; source .env; set +a; cd backend && go test -tags=integration ./llm -run TestSiliconFlowThroughADKRunner -v

define webhook-server
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer

class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        size = int(self.headers.get("Content-Length", 0))
        body = self.rfile.read(size).decode("utf-8", "replace")
        print("=== Headers ===\n", self.headers, "=== Body ===\n", body, flush=True)
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"ok")

    def log_message(self, *args):
        pass

with HTTPServer(("0.0.0.0", int(sys.argv[1])), Handler) as server:
    print(f"Listening on http://0.0.0.0:{server.server_port}", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
endef

webhook: export WEBHOOK_SCRIPT := $(webhook-server)
webhook: ## Start a test Webhook server and print POST headers and bodies (WEBHOOK_PORT=9090).
	@python3 -c "$$WEBHOOK_SCRIPT" "$(WEBHOOK_PORT)"
