SHELL := bash

BIN_DIR := bin
APP_NAME := analyzer-api

GO_STATICCHECK_VERSION := v0.8.2
GO_CONTAINER_IMAGE := golang:1.27.5
GO_TEST_HELPER_PACKAGES := internal/(apitest|fixture)

NODE_CONTAINER_IMAGE := node:26-alpine

SHFMT_OPTS := --diff
SHFMT_CONTAINER_IMAGE := mvdan/shfmt:v3.15.0-alpine

export SHELLCHECK_OPTS := -s bash -e SC1090
SHELLCHECK_CONTAINER_IMAGE := koalaman/shellcheck:v0.12.0

.PHONY: help
help:
	@echo -e "$(subst $(newline),\n,$(usage_text))"

.PHONY: clean
clean:
	rm -fr "$(BIN_DIR)"

.PHONY: clobber
clobber: clean
	rm -fr node_modules appdata/postgres

.PHONY: lint
lint: lint-go lint-prettier lint-shfmt lint-shellcheck

.PHONY: lint-go
lint-go: lint-go-fmt lint-go-vet lint-go-staticcheck lint-go-deps

.PHONY: lint-go-fmt
lint-go-fmt:
	@unformatted="$$(gofmt -l .)"; \
	if [[ -n "$$unformatted" ]]; then \
	  echo -e "Files not formatted with gofmt (run \`gofmt -w .\`):\n$$unformatted" >&2; \
	  exit 1; \
	fi

.PHONY: lint-go-vet
lint-go-vet:
	go vet ./...

.PHONY: lint-go-staticcheck
lint-go-staticcheck:
	staticcheck ./...

.PHONY: lint-go-deps
lint-go-deps:
	@set -euo pipefail; \
	module="$$(go list -m)"; \
	packages="$$(go list ./... | { grep -vE "^$$module/$(GO_TEST_HELPER_PACKAGES)$$" || true; })"; \
	deps="$$(go list -deps $$packages)"; \
	test_deps="$$(grep -E "^($$module/$(GO_TEST_HELPER_PACKAGES)|testing|github\.com/testcontainers/.*)$$" <<<"$$deps" || true)"; \
	if [[ -n "$$test_deps" ]]; then \
	  echo -e "Non-test code depends on test packages:\n$$test_deps" >&2; \
	  exit 1; \
	fi

.PHONY: lint-go-docker
lint-go-docker:
	docker run \
	  --rm \
	  --user "$$(id -u):$$(id -g)" \
	  --env GOCACHE=/tmp/.cache/go-build \
	  --env STATICCHECK_CACHE=/tmp/.cache/staticcheck \
	  --volume "$(CURDIR):/work:ro" \
	  --workdir /work \
	  "$(GO_CONTAINER_IMAGE)" \
	  sh -c 'go install honnef.co/go/tools/cmd/staticcheck@$(GO_STATICCHECK_VERSION) && make lint-go'

# `npm install` produces this file. See:
# https://docs.npmjs.com/cli/v8/configuring-npm/package-lock-json#hidden-lockfiles
node_modules/.package-lock.json: package.json package-lock.json
	npm ci --no-audit --no-fund

.PHONY: lint-prettier
lint-prettier: node_modules/.package-lock.json
	npm run lint-prettier

.PHONY: lint-prettier-docker
lint-prettier-docker:
	docker run \
	  --rm \
	  --user "$$(id -u):$$(id -g)" \
	  --env npm_config_cache=/tmp/.npm \
	  --env npm_config_update_notifier=false \
	  --volume "$(CURDIR):/work" \
	  --workdir /work \
	  "$(NODE_CONTAINER_IMAGE)" \
	  sh -c 'npm ci --no-audit --no-fund && npm run lint-prettier'

.PHONY: lint-shfmt
lint-shfmt:
	shfmt $(SHFMT_OPTS) $$(< .sh-files)

.PHONY: lint-shfmt-docker
lint-shfmt-docker:
	docker run \
	  --rm \
	  --user "$$(id -u):$$(id -g)" \
	  --volume "$(CURDIR):/work:ro" \
	  --workdir /work \
	  "$(SHFMT_CONTAINER_IMAGE)" $(SHFMT_OPTS) \
	  $$(< .sh-files)

.PHONY: lint-shellcheck
lint-shellcheck:
	shellcheck $$(< .sh-files)

.PHONY: lint-shellcheck-docker
lint-shellcheck-docker:
	docker run \
	  --rm \
	  --user "$$(id -u):$$(id -g)" \
	  --volume "$(CURDIR):/work:ro" \
	  --workdir /work \
	  -e SHELLCHECK_OPTS="$(SHELLCHECK_OPTS)" \
	  "$(SHELLCHECK_CONTAINER_IMAGE)" \
	  $$(< .sh-files)

.PHONY: build
build:
	go build -o "$(BIN_DIR)/$(APP_NAME)" "./cmd/$(APP_NAME)"

.PHONY: test
test:
	go test -race -v ./...

# Integration tests skip themselves when testing.Short() is true
.PHONY: test-unit
test-unit:
	go test -race -short -v ./...

.PHONY: test-e2e
test-e2e:
	test-e2e/run.sh

.PHONY: docker-up
docker-up:
	docker compose up --build --detach

.PHONY: docker-down
docker-down:
	docker compose down

define newline


endef

define usage_text
Targets:

  help                     Show this guide

  clean                    Delete build artifacts (the $(BIN_DIR) directory)
  clobber                  Run clean and delete node_modules and appdata/postgres

  lint                     Run all non-Docker lint targets
  lint-go                  Run all non-Docker lint-go-* targets
  lint-go-fmt              Run \`gofmt -l\`
  lint-go-vet              Run \`go vet\`
  lint-go-staticcheck      Run \`staticcheck\`
  lint-go-deps             Check that the app doesn't depend on test packages
  lint-go-docker           Run lint-go target in a Docker container (slow)
  lint-prettier            Run Prettier on Markdown, JSON, and YAML files
  lint-prettier-docker     Run lint-prettier target in a Docker container (slow)
  lint-shfmt               Run \`shfmt\`
  lint-shfmt-docker        Run \`shfmt\` in Docker container
  lint-shellcheck          Run ShellCheck
  lint-shellcheck-docker   Run ShellCheck in Docker container

  build                    Build the app to \`$(BIN_DIR)/$(APP_NAME)\`

  test                     Run unit and integration tests
  test-unit                Run unit tests
  test-e2e                 Run end-to-end tests

  docker-up                Run \`docker compose up\`
  docker-down              Run \`docker compose down\`
endef
