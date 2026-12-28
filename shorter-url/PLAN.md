# URL shortener MVP (Go, EC2, DynamoDB, web UI)

> Backend, frontend, database and infrastructure are built in parallel. See [specs/](specs/README.md) for team specs and contracts; the contracts win if anything here disagrees.

## Context
Customers submit a long URL and get back a short URL with a 7-character base62 code. Opening it returns a 302 to the exact original. This is a new project (the folder is empty). The goal is a working local version, with Terraform ready for a later AWS deploy.

**Your decisions:** Go; DynamoDB Local + Terraform; plain sequential codes; custom aliases of exactly 7 base62 characters.

**Changed in this revision:** EC2 instead of Lambda; redirect uses `?shortUrl=`; in-memory caches for IDs and popular URLs; a web frontend in an Anthropic-inspired style.

## Architecture
```
Browser -> Load balancer (ALB) -> EC2 Auto Scaling group: 2 AZs (production: min 2 instances)
                                    one Go server per instance
                                    |- web UI + API
                                    |- ID cache  (block of unused IDs) -> tickets table
                                    |- URL cache (popular links)       -> urls table
```
Locally the same server binary runs against DynamoDB Local in Docker.

## Routes
| Request | Success | Errors |
|---|---|---|
| `GET /` | Web UI | |
| `POST /urls` with `{"longURL": "...", "customURL": "myLink1"}` (`customURL` optional) | `201 {"shortURL": "<BASE_URL>/r?shortUrl=myLink1", "longURL": "..."}` | 400 invalid input, 409 alias taken, 503 no code allocated |
| `GET /r?shortUrl=<code>` | `302`, `Location: <longURL>`, `Cache-Control: no-store` | 404 unknown or malformed code |
| `GET /healthz` | 200 | |

- `/r` keeps redirects separate from the UI at `/`.
- `longURL` must be absolute http/https with a host, at most 2048 characters, printable ASCII without spaces (anything else percent-encoded), and not on our own host (avoids redirect loops). It is stored and returned unchanged.
- The same long URL submitted twice gets two codes. Unknown JSON fields are ignored, so metadata can be added later.
- `/healthz` does not check DynamoDB; otherwise a database problem would make Auto Scaling replace every healthy instance.

## Data model (two on-demand DynamoDB tables, multi-AZ by default)
- **`urls`**, key `shortCode` (S): `longURL`, `isCustom`, `createdAt`.
- **`tickets`**, key `ticketServer` (S): `lastId` (N). Two items follow Flickr's odd/even pair: `A` issues 1, 3, 5...; `B` issues 2, 4, 6... Both share one table, so availability comes from DynamoDB rather than from two independent servers.

## Caches (in memory, one per instance, behind small interfaces)
**ID cache**, `IDSource.Next(ctx)`
- Reserves a block of 1,000 IDs in one atomic update (`lastId = lastId + 2 x blockSize`), then hands them out from memory. That is one ticket write per 1,000 generated links instead of one per link.
- Fetches the next block in the background when 20% remains. Picks counter A or B at random and tries the other on failure.
- Two instances can never hold the same ID. A restart discards unused IDs, which leaves harmless gaps. Codes are sequential within a block, not across instances.

**URL cache**, `URLCache.Get / Set`
- LRU, 50,000 entries, 1-hour TTL (both configurable). Filled on create and on a redirect miss.
- Concurrent misses for one code share a single database read.
- "Not found" is never cached, so a newly created alias works at once on every instance.
- Links cannot change yet, so entries cannot be stale. Once edit/delete exists, another instance could serve the old link for up to the TTL. The interface allows a shared Redis cache then.

## Create flow
1. Validate the input.
2. **With `customURL`:** `PutItem` with `attribute_not_exists(shortCode)`; a failed condition returns 409. This checks for an existing alias atomically, so two simultaneous requests cannot both win.
3. **Without:** take an ID from the ID cache, base62-encode it, left-pad to 7 characters, and do the same conditional put. If an alias already holds that code, take the next ID (up to 5 attempts, then 503).

Alphabet: `0-9A-Za-z`, case-sensitive; about 3.5 trillion codes, with an error beyond that. Cache misses use a strongly consistent read.

## Web UI
One page, in plain HTML/CSS/JS embedded in the Go binary (no Node build, no separate hosting):
- Long URL field, optional custom alias field with live format check, and a "Shorten" button.
- Result with copy and open buttons; clear inline messages for invalid input, alias taken and server errors.
- Style: warm ivory background, near-black text, clay accent, serif heading, generous spacing, light and dark mode. System fonts only; no Anthropic logo or name.
- Responsive, keyboard accessible, readable contrast; user input is rendered as text only, with a Content-Security-Policy.

## Files
```
cmd/server/main.go       server: wiring, config, graceful shutdown
cmd/localsetup/main.go   creates tables in DynamoDB Local; refuses to run without an endpoint
internal/base62/         encode, pad, validate
internal/domain/         shared types and interfaces; domaintest/ has fakes and shared tests
internal/dynamo/         opens the DynamoDB implementations
internal/ticket/         block reservation (odd/even)
internal/store/          urls table: conditional put, get
internal/idcache/        IDSource interface and in-memory ID cache
internal/cache/          URLCache interface and LRU implementation
internal/shortener/      validation and create/resolve logic
internal/httpapi/        routes and handlers
web/                     HTML, CSS, JS, embedded through web.Files
cmd/mockapi/main.go      mock API for frontend development
infra/                   Terraform: bootstrap, modules, envs/dev
docker-compose.yml, Makefile, README.md, .gitignore
```
Libraries: `aws-sdk-go-v2`, `hashicorp/golang-lru/v2`, `golang.org/x/sync`; otherwise the standard library. `make run` always sets the local endpoint and dummy credentials, so it cannot touch a real AWS account.

## AWS infrastructure
Defined in [specs/infra.md](specs/infra.md): an ALB and an Auto Scaling group of `t4g.small` instances across 2 availability zones, HTTPS through Route 53, rate limiting, alarms, releases and rollback. Dev comes first (1 to 2 instances); production later uses the same modules (2 to 6).

## Steps
1. Install Go (`brew install go`; it is not on this machine) and initialise the module.
2. Write `base62`, `ticket`, `store`, `cache` and `shortener` with tests.
3. Add the server, web UI, local setup, Docker Compose and Makefile.
4. Write the Terraform and README.

## Verification
- `make test` (with `-race`): base62 limits, validation, retry logic, ID block refill, LRU eviction and TTL.
- `make test-integration` against DynamoDB Local:
  - Two ID caches issuing 5,000 IDs concurrently produce no duplicates, with about one ticket write per 1,000 IDs.
  - Concurrent requests for one alias give exactly one 201; the rest get 409.
  - A generated code already taken by an alias is skipped; if one counter fails, the other is used.
  - Repeated redirects for one code cause a single database read.
- Run two servers on ports 8080 and 8081: create on one, redirect through the other, and compare `Location` with the original, including query string and fragment.
- Check the UI in a real browser: create, copy, alias conflict, invalid URL, mobile width, dark mode.
- Build for linux/arm64, then `terraform fmt -check` and `terraform validate`. **No `terraform apply`** at this stage; deploying to dev is milestone M3 in `specs/README.md`.

## Known limits and out of scope
- EC2 and the ALB cost money even when idle, unlike Lambda: about $46 a month for dev (see `specs/infra.md`).
- Sequential codes let anyone enumerate links, so customers should not shorten private URLs.
- `POST /urls` has no authentication. On AWS it is limited per IP address, which slows abuse but does not stop it. Add authentication before a public launch.
- `/r?shortUrl=` makes each link 11 characters longer than a plain `/<code>` path.
- Later: list/edit/delete links, expiry, analytics, CI/CD.
