SHELL := bash

BIN_DIR := bin
APP_NAME := analyzer-api

.PHONY: help
help: SHELL := bash
help:
	@echo -e "$(subst $(newline),\n,$(usage_text))"

.PHONY: lint
lint:
	go vet ./...
	go tool staticcheck ./...

.PHONY: build
build:
	go build -o $(BIN_DIR)/$(APP_NAME) ./cmd/$(APP_NAME)

# Unit and integration tests (integration tests need Docker for Testcontainers)
.PHONY: test
test:
	go test ./...

# Unit tests only: integration tests skip themselves when testing.Short() is true
.PHONY: test-unit
test-unit:
	go test -short ./...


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

  lint              Run \`go vet\` and \`go tool staticcheck\`

  test              Run all tests
  test-unit         Run all unit tests

  docker-up         Run `docker compose up`
  docker-down       Run `docker compose down`
endef
