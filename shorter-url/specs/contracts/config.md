# Configuration contract

## Server environment variables
Read by `cmd/server` (backend). Set by the `Makefile` locally and by `infra/modules/compute` on AWS. The server refuses to start if a required value is missing or a value is invalid.

| Name | Required | Default | Meaning |
|---|---|---|---|
| `BASE_URL` | yes | | Public origin without a trailing slash, e.g. `http://localhost:8080` |
| `AWS_REGION` | yes | | Region of the tables |
| `URLS_TABLE` | yes | | Name of the `urls` table |
| `TICKETS_TABLE` | yes | | Name of the `tickets` table |
| `DYNAMODB_ENDPOINT` | no | empty | DynamoDB Local only. **Never set on AWS** |
| `PORT` | no | `8080` | Listening port |
| `ID_BLOCK_SIZE` | no | `1000` | IDs reserved per block, 1 to 100000 |
| `URL_CACHE_SIZE` | no | `50000` | Maximum cached links, at least 1 |
| `URL_CACHE_TTL` | no | `1h` | Go duration, greater than 0 |

`cmd/localsetup` (database) reads `AWS_REGION`, `URLS_TABLE`, `TICKETS_TABLE` and `DYNAMODB_ENDPOINT`, and requires all four. `cmd/mockapi` (frontend) reads only `PORT`.

Local values: region `us-east-1`, tables `urls` and `tickets`, endpoint `http://localhost:8000`.

## Terraform
Provider: infra. `infra/envs/<name>` configures AWS and passes values between modules. Modules never refer to each other directly.

### Values the owner must supply
| Name | Example |
|---|---|
| `region` | `us-east-1` |
| `hosted_zone_name` | `example.com` (existing Route 53 zone) |
| `service_hostname` | `s-dev.example.com` |
| `alarm_email` | |
| `monthly_budget_usd` | `60` |

`BASE_URL` is always `https://<service_hostname>`.

### `bootstrap`
| Input | Outputs |
|---|---|
| `region` | `state_bucket_name`, `release_bucket_name` |

### `modules/database`
| Input | Type | Default |
|---|---|---|
| `name_prefix` | string | |
| `deletion_protection` | bool | `true` |

| Output | Used by |
|---|---|
| `urls_table_name`, `tickets_table_name` | compute, monitoring |
| `urls_table_arn`, `tickets_table_arn` | compute |

### `modules/compute`
| Input | Type | Default |
|---|---|---|
| `name_prefix` | string | |
| `base_url` | string | |
| `certificate_arn` | string | |
| `urls_table_name`, `urls_table_arn` | string | |
| `tickets_table_name`, `tickets_table_arn` | string | |
| `release_bucket_name` | string | |
| `release_version` | string | |
| `ami_id` | string | |
| `instance_type` | string | `t4g.small` |
| `min_size`, `max_size` | number | `2`, `6` |

| Output | Used by |
|---|---|
| `alb_arn` | edge |
| `alb_dns_name`, `alb_zone_id` | edge |
| `alb_arn_suffix`, `target_group_arn_suffix` | monitoring |
| `autoscaling_group_name` | `make release-wait` |

### `modules/edge`
| Input | Type | Default |
|---|---|---|
| `name_prefix` | string | |
| `hosted_zone_name`, `service_hostname` | string | |
| `alb_arn`, `alb_dns_name`, `alb_zone_id` | string | |
| `create_rate_limit` | number | `100` per IP per 5 minutes |

| Output | Used by |
|---|---|
| `certificate_arn` (after validation) | compute |

### `modules/monitoring`
| Input | Type | Default |
|---|---|---|
| `name_prefix` | string | |
| `alb_arn_suffix`, `target_group_arn_suffix` | string | |
| `urls_table_name`, `tickets_table_name` | string | |
| `alarm_email` | string | |
| `monthly_budget_usd` | number | |

## What infra needs from the other teams
**Server facts (backend).** Changing one is a contract change.

| Fact | Value |
|---|---|
| Artifact | One static linux/arm64 binary, `bin/server`, with pages included |
| Port | `PORT`, plain HTTP; the ALB handles HTTPS |
| Health check | `GET /healthz` returns 200 |
| Shutdown | Finishes within 20 seconds of SIGTERM |
| Logs | JSON lines on standard output |
| AWS credentials | From the instance role |

**DynamoDB permissions (database).** The instance role allows exactly these. If database code needs another action, that is a contract change.

| Table | Allowed actions |
|---|---|
| `urls` | `dynamodb:GetItem`, `dynamodb:PutItem` |
| `tickets` | `dynamodb:UpdateItem` |

## Make targets
| Target | Does | Owner |
|---|---|---|
| `up`, `down` | Start or stop DynamoDB Local | Database |
| `setup` | Create missing local tables; safe to repeat | Database |
| `run` | `setup`, then the server with local values. `make run PORT=8081` also sets `BASE_URL` to match | Backend |
| `mock` | Mock API and web pages, no database | Frontend |
| `test` | Unit tests with `-race`; no Docker | All |
| `test-integration` | Tests with build tag `integration`; needs `make up` | Database |
| `build` | linux/arm64 server binary at `bin/server` | Backend |
| `infra-check` | `terraform fmt -check -recursive`, `terraform validate` and `terraform test`; no AWS account | Infra |
| `release` | `build`, then upload to the release bucket and print the version. **Writes to AWS** | Infra |
| `release-wait` | Wait until new instances have replaced the old ones, or report failure | Infra |

`run`, `setup` and `test-integration` always set `DYNAMODB_ENDPOINT`, so they cannot reach a real AWS account.
