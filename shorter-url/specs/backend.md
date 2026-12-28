# Backend spec

## Goal
One Go server that creates short links, redirects them, and serves the web pages.

## Owned paths
`cmd/server`, `internal/base62`, `internal/idcache`, `internal/cache`, `internal/shortener`, `internal/httpapi`

## Contracts
- **Provides:** the HTTP API in [openapi.yaml](contracts/openapi.yaml); server settings and the server facts that infra relies on in [config.md](contracts/config.md).
- **Uses:** `domain`, `dynamo.Open`, `domaintest` and `web.Files` from [interfaces.md](contracts/interfaces.md).

## Requirements

### `base62`
- Alphabet `0-9A-Za-z` in that order. Encode a `uint64` and left-pad with `0` to 7 characters: 1 becomes `0000001`.
- Return an error for IDs above 62^7 - 1 (3,521,614,606,207).
- Check that a string is exactly 7 characters of the alphabet.

### `idcache`
Defines `IDSource` with `Next(ctx context.Context) (uint64, error)` and implements it on a `domain.BlockReserver`.
- Hand out each reserved ID once. Reserve `ID_BLOCK_SIZE` at a time.
- When 20% or less remains, reserve the next block in the background, with at most one reservation running at a time.
- If the cache is empty, callers wait for that one reservation. A caller whose context ends stops waiting, but the reservation carries on for the others: it uses its own 3-second timeout, not a request's context.
- A failed background reservation does not affect IDs still held; try again on the next call.

### `cache`
Defines `URLCache` with `Get(code string) (longURL string, ok bool)` and `Set(code, longURL string)`, implemented as an in-memory LRU with a TTL.
- Never store "not found": an alias created on another instance must work at once.
- This is safe only because links never change. Edit or delete features must revisit it.

### `shortener`
Business logic, with no HTTP and no AWS. It depends only on `domain.LinkStore`, `IDSource` and `URLCache`.

**Create**
1. Validate `longURL` and `customURL` by the rules in `openapi.yaml`.
2. With an alias: call `Create` directly. Do not look it up first. `ErrCodeTaken` means the alias is taken.
3. Without one: take the next ID, encode it, call `Create`. On `ErrCodeTaken`, take another ID; after 5 attempts report "unavailable".
4. On success, put the link in the URL cache.

**Resolve**
1. A malformed code is "not found" without a database call.
2. Look in the cache, then in the store, then fill the cache.
3. Concurrent misses for one code share one store read. One caller cancelling must not fail the others.

### `httpapi`
- Implement every route, status, header and error code in `openapi.yaml`, except `429`, which infra provides.
- Set `Location` directly. Go's `http.Redirect` can rewrite the URL, and it must be returned unchanged.
- Limit each request's database work to 3 seconds. Log the cause of 5xx errors, but never return it to the client.

### `cmd/server`
- Read and check settings, call `dynamo.Open`, connect the parts, and serve with read, write and idle timeouts.
- On SIGTERM, stop accepting requests and finish current ones within 20 seconds.
- Write JSON logs to standard output. Do not log full long URLs, which may hold private data.

## Working alone
Use the `domaintest` fakes instead of DynamoDB and the M0 placeholder pages in `web`. Nothing here waits for the real database or the final UI.

## Tests
- `base62`: 0, 1, 61, 62, the maximum, the maximum plus one.
- `idcache`: concurrent callers get distinct IDs with `Step` 2; 5,000 IDs need no more than 6 reservations; failure and recovery; a cancelled caller.
- `shortener`: each validation rule; alias taken; generated code taken then the next used; 5 collisions; repeated and concurrent redirects cause one store read.
- `httpapi`: every status and error code in `openapi.yaml` except `429`; a URL with a query string and fragment comes back identical; body over 8 KiB.

## Definition of done
- All tests above pass under `make test`.
- With fakes connected, every route behaves as `openapi.yaml` describes.
- `make build` produces the binary described in `config.md`.

## Out of scope
Table design, DynamoDB calls, page content, login, rate limiting and AWS infrastructure ([infra.md](infra.md)), editing or deleting links.
