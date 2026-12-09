MODULE    := github.com/thiagosoeiro/visa-tech-challenge
COVER_MIN := 90
PROFILE   := coverage.out
REDOCLY   := redocly/cli:1.34.5

# Go tools exit non-zero on a module without packages; this lets the gates
# run (with a notice) before the first package exists.
GO_PACKAGES = $(shell go list ./... 2>/dev/null)
on_packages = $(if $(GO_PACKAGES),$(1),echo "$@: no Go packages yet, skipped")

.DEFAULT_GOAL := help
.PHONY: help fmt fmt-check vet lint test cover-check check build up down e2e openapi-lint

help: ## List the available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

fmt: ## Format the code (gofmt and goimports)
	@$(call on_packages,golangci-lint fmt)

fmt-check: ## Fail if any Go file is not gofmt-formatted
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "not gofmt-formatted:"; echo "$$out"; exit 1; fi

vet: ## Run go vet
	@$(call on_packages,go vet ./...)

lint: ## Run golangci-lint
	@$(call on_packages,golangci-lint run)

test: ## Run the tests with a coverage profile
	@$(call on_packages,go test ./... -coverprofile=$(PROFILE) -covermode=atomic)

cover-check: ## Fail if coverage of ./internal/... is below COVER_MIN (90%)
	@$(call on_packages,sh scripts/cover-check.sh $(PROFILE) $(MODULE) $(COVER_MIN))

check: fmt-check vet lint test cover-check ## Run every quality gate

build: ## Build the binaries into bin/
	@$(call on_packages,go build -o bin/ ./...)

up: ## Build and start the stack (PostgreSQL + API) in the foreground
	@./run

down: ## Stop and remove the stack's containers
	@./run down

e2e: ## Run the end-to-end tests against a fresh stack, torn down afterwards
	@sh scripts/e2e.sh

# MSYS_NO_PATHCONV keeps Git Bash on Windows from rewriting the container paths.
openapi-lint: ## Lint api/openapi.yaml with a pinned Redocly CLI image
	@MSYS_NO_PATHCONV=1 docker run --rm -v "$(CURDIR)/api:/spec" -w /spec $(REDOCLY) lint --config redocly.yaml openapi.yaml
