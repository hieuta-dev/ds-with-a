# Database spec

## Goal
Store links and issue unique IDs in DynamoDB, behind interfaces that hide DynamoDB completely.

## Owned paths
`internal/dynamo`, `internal/store`, `internal/ticket`, `internal/domain/domaintest`, `cmd/localsetup`, `docker-compose.yml`

## Contracts
- **Provides:** `domain.LinkStore`, `domain.BlockReserver`, `dynamo.Open` and `domaintest` in [interfaces.md](contracts/interfaces.md); the local setup and DynamoDB permissions in [config.md](contracts/config.md).
- **Uses:** nothing from the other teams.

## Requirements

### Tables
Both use on-demand capacity, which DynamoDB replicates across availability zones.

**`urls`**

| Attribute | Type | Notes |
|---|---|---|
| `shortCode` | S | Partition key, case-sensitive |
| `longURL` | S | Stored unchanged |
| `isCustom` | BOOL | |
| `createdAt` | S | RFC 3339 with nanoseconds, UTC |

**`tickets`**

| Attribute | Type | Notes |
|---|---|---|
| `ticketServer` | S | Partition key: `A` or `B` |
| `lastId` | N | Highest ID issued by this counter |

The key definitions above are the source for both `cmd/localsetup` and infra's Terraform. Tell infra before changing them.

Metadata can be added to `urls` later as new attributes. Ignore unknown attributes when reading.

### `store`
- `Create`: one `PutItem` with the condition `attribute_not_exists(shortCode)`. Turn a failed condition into `domain.ErrCodeTaken`. Never read first and then write.
- `Get`: `GetItem` with a strongly consistent read. No item means `domain.ErrNotFound`.

### `ticket`
Follows Flickr's ticket servers: counter `A` issues odd IDs and `B` even ones.
- Reserve `count` IDs with one atomic `UpdateItem` that returns the new value:
  `SET lastId = if_not_exists(lastId, :start) + :inc`, where `:start` is -1 for `A` and 0 for `B`, and `:inc` is `2 * count`.
- With `L` as the new value, return `First = L - 2 * (count - 1)`, `Step = 2`, `Count = count`.
- Example with `count` 1000 on new counters: `A` gives 1, 3, ... 1999; `B` gives 2, 4, ... 2000.
- Choose a counter at random. If it fails, try the other once, unless the context has ended.
- Counters are created on first use; no seed data. **Never reset or lower `lastId`:** codes would repeat.

Both counters share a table, so this spreads load and covers a problem with one item. It does not survive a full DynamoDB outage as Flickr's separate servers might.

### `dynamo`
`Open` builds the AWS client and returns the two implementations. When `Endpoint` is set, always use fixed dummy credentials.

### `domaintest`
In-memory fakes and the shared test suites. **Deliver these in M0:** the backend team depends on them from its first day.

### Local environment
- `docker-compose.yml`: the official `amazon/dynamodb-local` image, with a pinned version, on port 8000. Data may be lost when it stops.
- `cmd/localsetup`: creates missing tables and leaves existing ones alone. Exits with an error if `DYNAMODB_ENDPOINT` is empty.

## Working alone
Everything runs against DynamoDB Local. No server or UI is needed.

## Tests
Shared suites, run on the fakes (`make test`) and on DynamoDB Local (`make test-integration`):
- `RunLinkStore`: create then get returns equal fields; second create returns `ErrCodeTaken` and leaves the first unchanged; missing code returns `ErrNotFound`; codes differing only in case are different; 50 concurrent creates of one code give exactly one success.
- `RunBlockReserver`: correct `Count`, with `First` and `Step` at least 1; concurrent reservations of various sizes never overlap; `count` 0 and negative fail.

DynamoDB only:
- `A` stays odd and `B` even across different block sizes.
- If one counter fails, the other is used; if both fail, an error is returned.
- Reserving 5,000 IDs in blocks of 1,000 makes 5 writes.
- `localsetup` works twice in a row and refuses to run without an endpoint.

Each integration test creates its own tables with unique names.

## Definition of done
- All tests above pass, including both shared suites on both implementations.
- No AWS type appears in `internal/domain`.
- The code calls only the DynamoDB actions listed in `config.md` (`cmd/localsetup` is local only and exempt).

## Out of scope
ID and URL caches, base62, URL validation, HTTP, AWS infrastructure ([infra.md](infra.md)), expiry, edit and delete.
