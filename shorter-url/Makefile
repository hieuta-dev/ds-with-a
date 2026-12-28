# Targets are defined in specs/contracts/config.md. Each team adds its own as its code lands.
PORT ?= 8080

.PHONY: mock test

mock: ## Mock API and web pages, no database
	PORT=$(PORT) go run ./cmd/mockapi

test: ## Unit tests, no Docker
	go test -race ./...
