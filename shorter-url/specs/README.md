# Team specs

Four workstreams build the URL shortener in parallel. [PLAN.md](../PLAN.md) gives the overall design; these specs say who builds what and where the parts meet.

| Read | For |
|---|---|
| [backend.md](backend.md) | Go server, caches, business logic |
| [frontend.md](frontend.md) | Web pages and the mock API |
| [database.md](database.md) | DynamoDB access, tables, test fakes |
| [infra.md](infra.md) | AWS environments, releases, HTTPS, alarms, rate limiting, cost |
| [contracts/openapi.yaml](contracts/openapi.yaml) | HTTP: frontend and backend (and infra, for the rate limit) |
| [contracts/interfaces.md](contracts/interfaces.md) | Go: backend with database, backend with frontend |
| [contracts/config.md](contracts/config.md) | Env vars, Terraform inputs/outputs, Make targets |

**If documents disagree, contracts win**, then team specs, then `PLAN.md`.

## Ownership
Every path has one owner. Change another team's path only through a review by that team.

| Owner | Paths |
|---|---|
| Backend | `cmd/server`, `internal/base62`, `internal/idcache`, `internal/cache`, `internal/shortener`, `internal/httpapi` |
| Frontend | `web`, `cmd/mockapi` |
| Database | `internal/dynamo`, `internal/store`, `internal/ticket`, `internal/domain/domaintest`, `cmd/localsetup`, `docker-compose.yml` |
| Infra | `infra` |
| Shared, reviewed by all | `specs`, `internal/domain` (except `domaintest`), `go.mod`, `go.sum`, `Makefile`, `.gitignore`, `README.md` |

```
frontend  --HTTP (openapi.yaml)-->  backend  --Go (internal/domain)-->  database
```
Backend code imports `internal/domain`, never `internal/store` or `internal/ticket`. Only `cmd/server` calls `internal/dynamo`, to connect the parts.

## Milestones

### M0: agree the contracts (together, before parallel work)
- [ ] All four teams approve `specs/contracts`.
- [ ] Shared: `go.mod`, `internal/domain`, and a `Makefile` with every target in `config.md`.
- [ ] Database: fakes and shared test suites in `internal/domain/domaintest`.
- [ ] Frontend: `cmd/mockapi`, and `web` with placeholder pages so that `web.Files` compiles.

### M1: build separately
Each team meets the "Definition of done" in its own spec. No team needs another team's unfinished work.

### M2: integrate (backend leads)
Connect the real parts in `cmd/server`, then run every check below. The named team fixes a failure; if the contract itself is unclear, all affected teams fix the contract first.

| # | Check | First to investigate |
|---|---|---|
| 1 | `make test` and `make test-integration` pass | Owner of the failing package |
| 2 | In a browser: create a link, copy it, open it, arrive at the original URL | Backend |
| 3 | In a browser: invalid URL, taken alias and server failure each show the right message | Frontend |
| 4 | Unknown code shows the not-found page with status 404 | Backend |
| 5 | Servers on ports 8080 and 8081: create on one, redirect through the other; `Location` equals the original exactly, including query string and fragment | Backend |
| 6 | 1,000 links created concurrently across both servers have 1,000 different codes | Database |
| 7 | 50 concurrent requests for one alias, split across both servers: exactly one 201, the rest 409 | Database |
| 8 | An alias equal to an upcoming generated code is skipped, not overwritten | Backend |
| 9 | Pages work with no Content-Security-Policy errors in the console | Frontend |
| 10 | DynamoDB Local stopped: `/healthz` still returns 200, creating returns 503, cached links still redirect | Backend |
| 11 | `make build` and `make infra-check` pass | Backend, infra |

**Do not run `terraform apply` in M2.**

### M3: deploy to dev (infra leads)
Starts after M2, once the owner has supplied the values in `config.md` and accepted the cost in `infra.md`. A person runs or approves every `terraform apply`.

| # | Check | First to investigate |
|---|---|---|
| 1 | The site opens over HTTPS with a valid certificate, and HTTP redirects to it | Infra |
| 2 | Create a link and follow it; it starts with `https://` and the service hostname | Backend |
| 3 | An instance cannot be reached directly from the internet | Infra |
| 4 | Sending well over 100 creates in 5 minutes from one IP leads to 429, the page shows the right message, and redirects still work | Infra, then frontend |
| 5 | A test alarm reaches the inbox | Infra |
| 6 | Release a second version and roll back, with the site available throughout | Infra |
| 7 | No permission errors in the server logs | Database, then infra |

## Changing a contract after M0
1. Edit the contract file first and say which teams are affected.
2. Get approval from every affected team.
3. Update the matching fake, shared test suite or mock API in the same change.

Prefer additions (a new optional field, a new error code) over changing or removing something.

## Where each PLAN.md requirement lives
| Requirement | Owner |
|---|---|
| Create, redirect, validation, base62, alias retry | Backend |
| ID cache (blocks of 1,000), URL cache | Backend |
| Health check, graceful shutdown, security headers | Backend |
| Atomic "alias exists" check, strongly consistent reads | Database |
| Odd/even ticket counters, block reservation, counter failover | Database |
| Tables, local setup, DynamoDB Local | Database |
| Create page, not-found page, visual style, accessibility | Frontend |
| VPC, ALB, Auto Scaling, S3 binary, instance role, server logs | Infra |
| Table backups and deletion protection | Infra |
| HTTPS, rate limiting, alarms, releases, cost | Infra |
