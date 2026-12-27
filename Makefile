SHELL := bash

BIN_DIR := bin
APP_NAME := analyzer-api
TEST_HELPER_PACKAGES := internal/(apitest|fixture)
GO_CONTAINER_IMAGE := golang:1.27.5
NODE_CONTAINER_IMAGE := node:26-alpine
STATICCHECK_VERSION := v0.8.2

.PHONY: help
help: SHELL := bash
help:
	@echo -e "$(subst $(newline),\n,$(usage_text))"

.PHONY: lint
lint: lint-go lint-prettier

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
	packages="$$(go list ./... | { grep -vE "^$$module/$(TEST_HELPER_PACKAGES)$$" || true; })"; \
	deps="$$(go list -deps $$packages)"; \
	test_deps="$$(grep -E "^($$module/$(TEST_HELPER_PACKAGES)|testing|github\.com/testcontainers/.*)$$" <<<"$$deps" || true)"; \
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
	  --volume "$(CURDIR):/work" \
	  --workdir /work \
	  $(GO_CONTAINER_IMAGE) \
	  sh -c 'go install honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) && make lint-go'

.PHONY: lint-prettier
lint-prettier:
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
	  $(NODE_CONTAINER_IMAGE) \
	  sh -c 'npm ci --no-audit --no-fund && npm run lint-prettier'

.PHONY: build
build:
	go build -o $(BIN_DIR)/$(APP_NAME) ./cmd/$(APP_NAME)

# Unit and integration tests (integration tests need Docker for Testcontainers)
.PHONY: test
test:
	go test -race -v ./...

# Unit tests only: integration tests skip themselves when testing.Short() is true
.PHONY: test-unit
test-unit:
	go test -race -short -v ./...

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

  help                  Show this guide

  lint                  Run all non-Docker lint targets
  lint-go               Run all non-Docker lint-go-* targets
  lint-go-fmt           Run \`gofmt -l\`
  lint-go-vet           Run \`go vet\`
  lint-go-staticcheck   Run \`staticcheck\`
  lint-go-deps          Check that the app doesn't depend on test packages
  lint-go-docker        Run lint-go target in a Docker container (slow)
  lint-prettier         Run Prettier on Markdown, JSON, and YAML files
  lint-prettier-docker  Run lint-prettier target in a Docker container (slow)

  build                 Build the app to \`$(BIN_DIR)/$(APP_NAME)\`

  test                  Run all tests
  test-unit             Run all unit tests

  docker-up             Run \`docker compose up\`
  docker-down           Run \`docker compose down\`
endef
