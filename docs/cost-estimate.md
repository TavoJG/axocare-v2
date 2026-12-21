# Monthly Hosting Cost Estimate

Estimated on 2026-12-18. Currency: USD, before tax.

Current decision: Pi-hosted dashboard and video through DDNS/direct HTTPS, with
local Pushover alerts. AWS monitoring is on standby and no Axocare VPS is required.
Current hosting has no new AWS/VPS charge; domain, Pi electricity/storage, ISP
costs and any Pushover licensing remain. The tables below retain the previous
remote-history comparison as reference, not the selected deployment estimate.
A future minimal AWS monitor without remote historical browsing has a separate
preliminary USD 1–2/month allowance, to be recalculated if resumed.

## Planning result

| Deployment | Approximate monthly cost |
| --- | --- |
| AWS managed services, light personal dashboard use | USD 3 to 5 |
| DigitalOcean 1 GiB Basic Droplet, no backup add-on | USD 6.00 |
| Selected Cloudflare DNS-only | USD 0.00 additional |

These are workload estimates, not quotes or hard spending limits. AWS is a
pay-per-use estimate; DigitalOcean's figure is the published base plan without
provider backups. Neither estimate includes a domain, taxes, a paid
independent watchdog, implementation time, or a Pushover client license.

## Retention and workload

Confirmed retention is 30 days of detailed readings and one year of minute
summaries. For sizing, interpret one year as a rolling 365-day window including
the most recent 30 days, not an additional year after raw readings expire.

The sampling and reporting frequencies below are approved; row sizes and viewing
traffic remain sizing assumptions:

| Item | Sizing assumption | Result |
| --- | --- | --- |
| Water and ambient detail | One combined record every 10 seconds | 259,200 records retained for 30 days |
| Shelly detail | One record every 5 seconds | 518,400 records retained for 30 days |
| Minute summaries | One combined record per minute | 525,600 records retained for 365 days |
| Live reports | One every 30 seconds | 86,400 reports per 30-day month |
| Silence evaluation | One per minute | 43,200 evaluations per 30-day month |
| Dashboard | Light personal viewing of the public dashboard, approximately 30 minutes per day | At most 20,000 lightweight API calls/month and about 1 GB outbound data |

Assume each historical DynamoDB item fits within one 1 KiB write unit, with compact
attributes. For a conservative storage illustration, budget 1 KiB of stored space
per item including overhead. At steady state this gives roughly 1.33 GB before
headroom, extra incident/state items, and backups. Actual sizes and DynamoDB's
storage overhead must be measured. No secondary indexes or cross-region copies
are included in this estimate.

Minute summaries should preserve count, minimum, maximum, average, and missing-data
coverage for temperature and electrical values, plus energy deltas. Do not retain
only averages, which would hide brief excursions. Validate the summary schema
against the item-size assumption before accepting this cost model.

## AWS estimate

Reference region: US East (N. Virginia), `us-east-1`. Use DynamoDB on demand,
ordinary Lambda execution, and a small static dashboard. Avoid EC2, RDS, a load
balancer, NAT Gateway, paid WAF, provisioned concurrency, and cross-region replicas
in this candidate. Adding these changes the estimate materially.

| Component | Estimated USD/month | Assumptions |
| --- | --- | --- |
| IoT Core connectivity, messaging, and rules | 0.20 to 0.30 | One <= 5 KB report and one small application acknowledgement per report; one rule and one Lambda action |
| Lambda ingestion, aggregation, evaluation, delivery, and query functions | 0.20 to 0.50 | Short executions, typically 128 to 256 MiB and 100 to 300 ms; low retries |
| DynamoDB history, state, reads/writes, and point-in-time recovery | 1.20 to 1.80 | Compact records, bounded queries, single region, no secondary indexes |
| Scheduler and API Gateway HTTP API | 0.05 to 0.20 | Minute schedule and light dashboard queries |
| S3, CloudFront, and personal dashboard authentication | 0.10 to 0.50 | Small static build, one user, low transfer; no SMS authentication |
| Logs, a small set of monitoring alarms/metrics, and one cached secret | 0.80 to 1.50 | Bounded log retention, no per-reading custom metrics, one Secrets Manager secret for Pushover credentials |

The component range totals approximately USD 2.55 to 4.80; round to **USD 3 to 5
per month** for planning. AWS free allowances and account credits may lower the
bill, but the budget does not depend on them. It does not include paid support.

Illustrative arithmetic before free allowances:

- Raw history and new minute-summary writes: 820,800 writes/month at
  USD 0.625 per million one-unit writes, approximately USD 0.51. Add device health,
  incident, idempotency, aggregation bookkeeping, and delivery state operations.
- History storage: approximately 1.33 GB at USD 0.25/GB-month, about USD 0.33.
- Point-in-time recovery at USD 0.20/GB-month, about USD 0.27 before headroom.
- One report plus one acknowledgement: 172,800 message units/month at an
  illustrative USD 1/million, about USD 0.17. Connectivity plus one rule/action
  pair per report brings the compact-report example to about USD 0.20.

At two 1 KiB write units per historical item, history write/storage/recovery
charges increase; allow roughly another USD 1 to 2/month for sizing headroom and
related operations. Large history scans, an always-open dashboard, verbose logs,
many alarms, uncached secret fetches, and repeated retries can exceed the estimate.
AWS Budgets alerts notify about spend; they are not a hard cap.

## DigitalOcean estimate

The 1 GiB Basic Regular Droplet currently includes one vCPU, 25 GiB SSD, and
1,000 GiB transfer for USD 6/month. The estimated dataset fits comfortably within
that nominal capacity, but SQL indexes, journals, logs, backups, and query resource
usage still require measurement and limits.

Do not enable or budget DigitalOcean automatic backups. The owner selected a
weekly cron job on the existing development server to back up the VPS database. No new
backup hosting charge is assumed; destination disk capacity and outbound backup
traffic still need to be budgeted. See the [backup design](backups.md).

The AWS comparison includes point-in-time recovery, whereas the selected VPS
plan will use periodic external database copies. They have different recovery
granularity and potential data-loss windows; the comparison does not imply
equivalent recovery guarantees.

No separate database, broker, or CDN is required in this VPS candidate. The
estimate assumes history is kept within the Droplet's included disk and traffic
stays within its included transfer.

This comparison assumes an anonymously readable dashboard with throttling
and an existing Cloudflare-managed domain. Domain renewal
remains an existing expense. nginx, Let's Encrypt, and ordinary Cloudflare proxying
do not require adding a paid application hosting service to this design. Verify
the existing Cloudflare plan; paid rules or add-ons are not included.

Public access does not itself change the expected-use estimate, but actual
visitors and bots can exceed the personal-viewing assumption. Per-IP throttling
does not cap aggregate monthly traffic or AWS spend. Re-estimate public traffic
before treating USD 3 to 5 as an operating budget. Cognito can be omitted for
anonymous reads; its removal has little effect at the previous one-user scale.

The specified camera payload budget is 100 GiB/month, plus protocol overhead.
External database backup traffic and all other VPS traffic must also fit the
provider allowance. Camera admission is shed first at its budget; the initial
light-dashboard 1 GB/month assumption does not describe total video-enabled use.
The host remains USD 6 base before tax when included resources are not exceeded.

The owner has a Pi 4 Tailscale subnet router and wants public dashboard access
without a VPN. Adding Tailscale to the VPS for administration does not change the
Droplet price; verify eligibility under the existing Tailscale plan separately.
The dashboard still needs public HTTPS hosting. Keep outbound public DNS and
Pushover access on the VPS independent of home DNS availability.

## Decision implication

Without provider backups, the selected 1 GiB VPS proposal is USD 6/month; AWS's
earlier USD 3 to 5 estimate is roughly USD 1 to 3 lower before camera traffic and
external backup resource costs. Host administration time is excluded. DigitalOcean
remains simpler to implement with Go and SQLite; AWS avoids host patching but
requires a larger infrastructure definition and more service-specific behavior.
The cost difference alone does not select a deployment.

The owner subsequently selected DigitalOcean. Camera viewing was then added to
scope. The original 1 GB/month dashboard transfer assumption excludes camera
traffic; revise bandwidth estimates once viewing mode, bitrate, and public
visibility are decided. Do not assume the original transfer estimate covers video.

Pushover individual receiving applications currently cost USD 4.99 once per
platform. This is common to both options, not a monthly hosting expense.

## Optional Cloudflare proxy cost

Cloudflare's standard website proxy is available on Free at USD 0/month. Pro is
USD 25/month with monthly billing or USD 20/month when billed annually, per zone.
The Free plan is sufficient to evaluate proxying this dashboard without a paid
upgrade. The proxy remains optional and unselected. Video delivery is separate;
upgrading to Pro alone does not remove ordinary-proxy video restrictions.

## Sources

- [Cloudflare plan prices](https://www.cloudflare.com/plans/).
- [DigitalOcean Droplet prices](https://www.digitalocean.com/pricing/droplets).
- [DigitalOcean backup prices](https://docs.digitalocean.com/products/backups/details/pricing/).
- [AWS IoT Core pricing](https://aws.amazon.com/iot-core/pricing/).
- [AWS Lambda pricing](https://aws.amazon.com/lambda/pricing/).
- [DynamoDB pricing](https://aws.amazon.com/dynamodb/pricing/).
- [AWS Builder Center DynamoDB pricing walkthrough](https://builder.aws.com/content/3KlSd7COLOAukLb2mPBFp3zN2dI/design-dynamodb-to-stay-in-the-always-free-tier).
- [EventBridge pricing](https://aws.amazon.com/eventbridge/pricing/).
- [API Gateway pricing](https://aws.amazon.com/api-gateway/pricing/).
- [CloudFront pricing](https://aws.amazon.com/cloudfront/pricing/).
- [Cognito pricing](https://aws.amazon.com/cognito/pricing/).
- [CloudWatch pricing](https://aws.amazon.com/cloudwatch/pricing/).
- [Secrets Manager pricing](https://aws.amazon.com/secrets-manager/pricing/).
- [Pushover pricing](https://pushover.net/pricing).
