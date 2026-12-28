# Targets are specified in specs/contracts/config.md. Those for the server
# and AWS are added with the code they need.
PORT ?= 8080

# Local values. A fixed endpoint keeps these targets away from real AWS accounts.
LOCAL_ENV := AWS_REGION=us-east-1 URLS_TABLE=urls TICKETS_TABLE=tickets \
	DYNAMODB_ENDPOINT=http://localhost:8000

.PHONY: up down setup mock test test-integration

up: ## Start DynamoDB Local and wait until it answers
	docker compose up -d --wait

down: ## Stop DynamoDB Local; its data is lost
	docker compose down

setup: ## Create missing local tables
	$(LOCAL_ENV) go run ./cmd/localsetup

mock: ## Mock API and web pages, no database
	PORT=$(PORT) go run ./cmd/mockapi

test: ## Unit tests; no Docker
	go test -race ./...

test-integration: ## Tests on DynamoDB Local; needs `make up`
	$(LOCAL_ENV) go test -race -count=1 -tags integration ./...
