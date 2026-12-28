# Targets are defined in specs/contracts/config.md. Those marked "pending" belong
# to a workstream that has not landed yet; its team replaces the recipe.

PORT ?= 8080

# Local values only: the endpoint is always set, so nothing here can reach AWS.
LOCAL_ENV = AWS_REGION=us-east-1 URLS_TABLE=urls TICKETS_TABLE=tickets \
	DYNAMODB_ENDPOINT=http://localhost:8000

pending = @echo "make $@: not implemented yet, see specs/$(1).md" >&2; exit 1

.PHONY: up down setup run mock test test-integration build infra-check release release-wait

run: setup
	$(LOCAL_ENV) PORT=$(PORT) BASE_URL=http://localhost:$(PORT) go run ./cmd/server

test:
	go test -race ./...

build:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o bin/server ./cmd/server

up down setup test-integration:
	$(call pending,database)

mock:
	$(call pending,frontend)

infra-check release release-wait:
	$(call pending,infra)
