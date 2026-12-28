# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Status

**Only the frontend exists so far:** `web` (pages) and `cmd/mockapi` (mock API). The backend, database and infra code is not written yet. `PLAN.md` is the approved design for a URL shortener (Go, EC2, DynamoDB, embedded web UI). `specs/` splits it into backend, frontend, database and infra specs for parallel work. Read `specs/README.md` and the relevant team spec before implementing, and start only when the user asks. Everything else below describes the planned design; update this file as the code lands.

Go is not installed on the original dev machine (`brew install go`). Terraform and Docker are.

Four workstreams own separate paths (see `specs/README.md`). They meet only at `specs/contracts/`, which wins if documents disagree. Change a contract before the code that depends on it, and update its fake or mock in the same change.

## Commands (only `make mock` and `make test` exist yet)

- `make up`: start DynamoDB Local in Docker
- `make mock`: web pages with a mock API, no database
- `make run`: run the server against DynamoDB Local with dummy credentials; it must never reach a real AWS account
- `make test`: unit tests with `-race`
- `make test-integration`: tests that need DynamoDB Local
- `make build`: linux/arm64 binary
- Single test: `go test ./internal/<package> -run '^TestName$'`
- `make infra-check`: Terraform format, validate and offline tests
- `make release`: build and upload a server version to AWS

Never run `terraform apply` or `make release` without the user's explicit approval; deployment is milestone M3.

## Architecture

One Go binary serves the UI, the API and redirects. It runs on EC2 instances behind an ALB, not Lambda: the user rejected serverless because of cold-start latency.

- **Create** (`POST /urls`): validate, take an ID from the in-memory ID cache, base62-encode and left-pad to 7 characters, then conditionally write to the `urls` table.
- **Redirect** (`GET /r?shortUrl=<code>`): in-memory URL cache, then the `urls` table, then a 302. The query parameter form is the user's choice; do not change it to a path.

Design rules that span packages:

- **Ticket IDs** follow Flickr's ticket servers: two counters in the `tickets` table, `A` odd and `B` even, each advancing by 2. Instances reserve blocks of 1,000 with one atomic update, so every increment must be a multiple of 2 to preserve parity. Gaps are expected.
- **Custom aliases share the 7-character base62 namespace with generated codes.** A generated code can therefore already be taken: retry with the next ID. A taken alias returns 409.
- **Uniqueness relies on the conditional put** (`attribute_not_exists(shortCode)`), never on a read followed by a write.
- **The URL cache is per instance** and safe only because links are immutable. Adding edit or delete requires revisiting invalidation. Never cache "not found", or new aliases would 404 on other instances.
- **`/healthz` must not check DynamoDB**, or a database outage would make Auto Scaling replace healthy instances.
- Sequential, guessable codes are a deliberate user decision.

JSON fields are `longURL`, `customURL` and `shortURL`; the redirect query parameter is `shortUrl`.
