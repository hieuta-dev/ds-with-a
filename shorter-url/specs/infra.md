# Infrastructure spec

## Goal
Run the service on AWS safely: repeatable environments, HTTPS, releases that can be undone, alarms, and protection against abuse. Start with one small dev environment; production later uses the same modules.

## Owned paths
All of `infra`:

```
infra/
  bootstrap/            run once per AWS account: state bucket and release bucket
  modules/database/     DynamoDB tables
  modules/compute/      network, load balancer (ALB), instances, permissions, logs
  modules/edge/         certificate, DNS record, rate limiting
  modules/monitoring/   alarms and budget
  envs/dev/             connects the modules; envs/prod is added later the same way
```

## Contracts
- **Provides:** the Terraform modules and release targets in [config.md](contracts/config.md); the `429 rate_limited` response in [openapi.yaml](contracts/openapi.yaml).
- **Uses:** from the backend, the server binary and its runtime facts in [config.md](contracts/config.md); from the database team, the table keys in [database.md](database.md) and the permissions in [config.md](contracts/config.md).

## Requirements

### State and access
- `bootstrap` creates two private, encrypted, versioned S3 buckets: one for Terraform state, one for releases. After the first run, move bootstrap's own state into the state bucket.
- Lock state with `use_lockfile = true`. Do not use a DynamoDB lock table: Terraform has deprecated that method.
- One state file per environment. Commit `.terraform.lock.hcl`; never commit state or plan files.
- People deploy with short-lived AWS sign-in. Do not create IAM users or stored access keys.
- Tag everything with project and environment, and start every name with `name_prefix` (`shorturl-dev`), so environments never share resources.

### Environments
| Setting | dev | production (later) |
|---|---|---|
| Instances, minimum to maximum | 1 to 2 | 2 to 6 |
| Table deletion protection | off | on |
| Point-in-time recovery | on | on |

One dev instance means a short outage if it fails. That is acceptable only in dev.

### `modules/database`
Both tables with the keys in `database.md`, on-demand billing, encryption at rest, point-in-time recovery, and `deletion_protection` as an input.

### `modules/compute`
- VPC with public subnets in 2 availability zones and no NAT gateway. Instances have public addresses for outbound traffic, but accept inbound traffic only from the ALB.
- No SSH: use SSM Session Manager. IMDSv2 required.
- ALB: HTTPS only, with HTTP redirecting to HTTPS. Health check on `/healthz`. Deregistration delay 30 seconds, longer than the server's 20-second shutdown.
- Auto Scaling group using ALB health checks and a 50% CPU target; `t4g.small`, arm64, Amazon Linux 2023.
- Use a fixed `ami_id` input. A "latest image" lookup could replace instances during an unrelated change, and an SSM-parameter image prevents automatic rollback.
- At boot: download the release, check its hash, and run it with systemd as a non-root user with the variables in `config.md`. Never set `DYNAMODB_ENDPOINT`.
- Send server logs to CloudWatch and keep them for 30 days.
- The instance role may only read the release bucket, write its own logs, use SSM, and perform the DynamoDB actions in `config.md`.

### `modules/edge`
- Certificate validated through DNS, and an alias record to the ALB, in the existing Route 53 zone. Look the zone up; do not create or manage it.
- AWS WAF on the ALB with one rate rule: `POST /urls`, by source IP, 100 requests per 5 minutes by default. Everything else is allowed, so redirects are never limited.
- Blocked requests get status 429 with exactly the `rate_limited` JSON in `openapi.yaml`, `Content-Type: application/json` and `X-Content-Type-Options: nosniff`.
- WAF counts approximately and reacts after a short delay, so this limits abuse rather than enforcing an exact quota. Many users behind one office IP share a limit.

### `modules/monitoring`
Alarms go to an SNS topic with an email subscription. **Someone must click the confirmation email**, or no alarm arrives.

| Alarm | Starting threshold |
|---|---|
| Server errors (5xx) from the app or the ALB | 5 or more in 5 minutes |
| Unhealthy instance | Any for 5 minutes |
| Slow responses | 95th percentile above 1 second for 10 minutes |
| DynamoDB throttling, each table | Any in 5 minutes |
| Monthly budget | 80% actual and 100% forecast |

- Treat missing data as healthy, because dev is often idle. DynamoDB system errors reach users as 503s, so the first alarm covers them.
- A failed conditional write is normal (alias taken) and must not raise an alarm.
- The budget covers the whole AWS account, not only this service.

### Connecting the modules
`edge` needs the ALB from `compute`, and `compute` needs the certificate from `edge`. Terraform handles this because it orders individual resources. Do not add `depends_on` between whole modules, which would create a cycle.

## Release and rollback
1. `make release` builds the server and uploads it to `releases/<version>/server`. The version is the first 12 characters of the binary's SHA-256 hash. The upload refuses to overwrite an existing version.
2. In `infra/envs/dev`, run `terraform plan -out=tfplan -var release_version=<version>`. A person reviews and applies that saved plan.
3. New instances start before old ones stop (minimum healthy 100%, maximum 200%). Terraform does not wait for this, so `make release-wait` checks until it succeeds or fails.
4. Open the site, create a link and follow it.

**Rollback:** repeat steps 2 to 4 with the previous version. No rebuild is needed.

Automatic rollback is on for a replacement that fails its health checks. The Auto Scaling group must use a numbered launch template version, because `$Latest` and `$Default` do not support rollback. Afterwards, apply the previous version so that Terraform matches what is running.

## Runbooks

### First deployment
1. Collect the owner's values listed in `config.md` and sign in to AWS.
2. Apply `bootstrap`, then move its state to the new bucket.
3. Run `make release`, then plan and apply `envs/dev`.
4. Confirm the alarm email and run the M3 checks in [README.md](README.md).

### Restoring a table
A restore always creates a new table. Bring the new table under Terraform and point the server at it with `URLS_TABLE` or `TICKETS_TABLE`.

**After restoring `tickets`, or if it is lost:** old counters would issue codes already in use. Links are safe, because creating never overwrites, but new links fail with 503 until the counters catch up. Before reopening, set `A` to an odd number and `B` to an even number, both above the highest ID ever issued. Take that ID from the highest generated code in `urls` (`isCustom` false), and add at least 1,000,000 for IDs that servers had reserved.

## Cost
Dev environment, always on, no significant traffic. **Region us-east-1, 730 hours a month, before tax and free tier.** Prices read from AWS's public price lists on 2026-12-28.

| Item | Unit price | Monthly |
|---|---|---|
| Application Load Balancer | $0.0225 per hour | $16.43 |
| 1 `t4g.small` | $0.0168 per hour | $12.26 |
| 3 public IPv4 addresses (2 ALB, 1 instance) | $0.005 per hour each | $10.95 |
| WAF: 1 web ACL and 1 rule | $5 + $1 per month | $6.00 |
| 8 GB gp3 disk | $0.08 per GB-month | $0.64 |
| **Total** | | **about $46** |

- Each extra instance adds about $17 a month, so production starts at about $63.
- Not included: ALB usage ($0.008 per capacity unit-hour), WAF requests ($0.60 per million), DynamoDB, logs, alarms, data transfer and burst CPU. These should be small in dev and grow with traffic.
- Recalculate if another region is chosen.

Sources: AWS price list files for [ELB](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AWSELB/current/us-east-1/index.json), [WAF](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/awswaf/current/us-east-1/index.json) and [VPC](https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonVPC/current/us-east-1/index.json); [EC2 on-demand pricing](https://aws.amazon.com/ec2/pricing/on-demand/); [EBS pricing](https://aws.amazon.com/ebs/pricing/).

## Working alone
Write and check the modules without the real server or an AWS account, using `terraform validate` and `terraform test` with mocked providers. A tiny server that answers `/healthz` can stand in for the real one. Deploying it before M3 needs the owner's approval, because it costs money.

## Tests
- `make infra-check` passes for `bootstrap`, every module and `envs/dev`.
- `terraform test` confirms: instances accept traffic only from the ALB; the role has only the listed DynamoDB actions; the HTTP listener redirects; the WAF body matches `openapi.yaml`; dev and production settings give the expected sizes.
- On AWS: the M3 checks in `README.md`.

## Definition of done
- All offline tests pass, and `config.md` lists every module input and output.
- A person with no earlier knowledge can follow the first-deployment runbook.
- M3 is a separate step: `terraform apply` is run or approved by a person each time.

## Out of scope
CI/CD, multiple regions, CloudFront, shared Redis cache, login, and creating the production environment.

## References
[Terraform S3 backend](https://developer.hashicorp.com/terraform/language/backend/s3), [WAF rate-based rules](https://docs.aws.amazon.com/waf/latest/developerguide/waf-rule-statement-type-rate-based.html), [Auto Scaling rollback](https://docs.aws.amazon.com/autoscaling/ec2/userguide/instance-refresh-rollback.html)
