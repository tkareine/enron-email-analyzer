SHELL := bash

BIN_DIR := bin
APP_NAME := analyzer-api
NODE_CONTAINER_IMAGE := node:26-alpine

.PHONY: help
help: SHELL := bash
help:
	@echo -e "$(subst $(newline),\n,$(usage_text))"

.PHONY: lint-go
lint-go:
	@unformatted="$$(gofmt -l .)"; \
	if [[ -n "$$unformatted" ]]; then \
	  echo -e "Files not formatted with gofmt (run \`gofmt -w .\`):\n$$unformatted" >&2; \
	  exit 1; \
	fi
	go vet ./...
	staticcheck ./...

.PHONY: lint-md
lint-md:
	npm run lint-md

.PHONY: lint-md-docker
lint-md-docker:
	docker run \
	  --rm \
	  --user "$$(id -u):$$(id -g)" \
	  --env npm_config_cache=/tmp/.npm \
	  --env npm_config_update_notifier=false \
	  --volume "$(CURDIR):/work" \
	  --workdir /work \
	  $(NODE_CONTAINER_IMAGE) \
	  sh -c 'npm ci --no-audit --no-fund && npm run lint-md'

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

  help              Show this guide

  lint-go           Run \`gofmt -l\`, \`go vet\`, and \`staticcheck\`
  lint-md           Run Prettier on Markdown files
  lint-md-docker    Run Prettier on Markdown files in a Docker container

  test              Run all tests
  test-unit         Run all unit tests

  docker-up         Run \`docker compose up\`
  docker-down       Run \`docker compose down\`
endef
